package capture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"reel/pkg/take"
)

// ParseViewport parses "WxH" (e.g. "1440x900") into width and height.
func ParseViewport(s string) (int, int, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("capture: invalid viewport %q (expected WxH, e.g. 1440x900)", s)
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w < 100 || h < 100 {
		return 0, 0, fmt.Errorf("capture: invalid viewport dimensions %q", s)
	}
	return w, h, nil
}

// FindBrowserBinary locates a local Chrome / Chromium / Edge executable.
func FindBrowserBinary() (string, error) {
	candidates := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("capture: no Chrome/Chromium browser found on this machine")
}

type WebCapturer struct{}

func NewWebCapturer() Capturer {
	return &WebCapturer{}
}

func (w *WebCapturer) ListWindows(_ context.Context) ([]WindowInfo, error) {
	return []WindowInfo{}, nil
}

type cdpClient struct {
	ws      *cdpConn
	nextID  atomic.Int64
	mu      sync.Mutex
	pending map[int64]chan json.RawMessage
	closed  chan struct{}
}

func newCDPClient(wsURL string) (*cdpClient, error) {
	ws, err := dialCDPWebSocket(wsURL, 10*time.Second)
	if err != nil {
		return nil, err
	}
	c := &cdpClient{
		ws:      ws,
		pending: make(map[int64]chan json.RawMessage),
		closed:  make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpClient) readLoop() {
	defer close(c.closed)
	for {
		raw, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		var env struct {
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || env.ID == 0 {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[env.ID]
		if ok {
			delete(c.pending, env.ID)
		}
		c.mu.Unlock()
		if ok {
			if env.Error != nil {
				ch <- json.RawMessage(fmt.Sprintf(`{"__cdp_error":%q}`, env.Error.Message))
			} else {
				ch <- env.Result
			}
		}
	}
}

func (c *cdpClient) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan json.RawMessage, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()

	reqBytes, err := json.Marshal(map[string]any{
		"id":     id,
		"method": method,
		"params": params,
	})
	if err != nil {
		return nil, err
	}
	if err := c.ws.WriteText(reqBytes); err != nil {
		return nil, err
	}

	select {
	case res := <-ch:
		var errCheck struct {
			Err string `json:"__cdp_error"`
		}
		if json.Unmarshal(res, &errCheck) == nil && errCheck.Err != "" {
			return nil, fmt.Errorf("cdp %s: %s", method, errCheck.Err)
		}
		return res, nil
	case <-c.closed:
		return nil, fmt.Errorf("cdp %s: connection closed", method)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *cdpClient) Close() error {
	return c.ws.Close()
}

type capturedFrame struct {
	t   time.Duration
	img *image.RGBA
}

type webSession struct {
	id         string
	cfg        RecordConfig
	bounds     Region
	videoPath  string
	cdp        *cdpClient
	chromeCmd  *exec.Cmd
	profileDir string
	telemetry  *TelemetryRecorder
	uiBounds   []take.UIElement
	uiMu       sync.Mutex
	stopCh     chan struct{}
	doneCh     chan struct{}
	scriptDone chan struct{}
	scriptErr  error
	curX       float64
	curY       float64
	frames     []capturedFrame
	frameMu    sync.Mutex
	opMu       sync.Mutex
	mu         sync.Mutex
	stopped    bool
	startedAt  time.Time
}

func (w *WebCapturer) Start(ctx context.Context, cfg RecordConfig) (CaptureSession, error) {
	if strings.TrimSpace(cfg.Target.URL) == "" && strings.TrimSpace(cfg.Target.CDPWS) == "" {
		return nil, fmt.Errorf("capture: web capture requires target.url or target.cdp_ws")
	}

	vpW := cfg.Target.ViewportW
	vpH := cfg.Target.ViewportH
	if vpW <= 0 {
		vpW = 1440
	}
	if vpH <= 0 {
		vpH = 900
	}

	wsURL := strings.TrimSpace(cfg.Target.CDPWS)
	var chromeCmd *exec.Cmd
	var profileDir string

	if wsURL == "" {
		bin, err := FindBrowserBinary()
		if err != nil {
			return nil, err
		}
		port, err := pickFreePort()
		if err != nil {
			return nil, err
		}
		profileDir, err = os.MkdirTemp("", "reel-chrome-*")
		if err != nil {
			return nil, err
		}

		chromeCmd = exec.Command(bin,
			"--headless=new",
			"--disable-gpu",
			"--hide-scrollbars",
			"--no-first-run",
			"--no-default-browser-check",
			fmt.Sprintf("--remote-debugging-port=%d", port),
			fmt.Sprintf("--user-data-dir=%s", profileDir),
			fmt.Sprintf("--window-size=%d,%d", vpW, vpH),
			"about:blank",
		)
		if err := chromeCmd.Start(); err != nil {
			_ = os.RemoveAll(profileDir)
			return nil, fmt.Errorf("capture: launch headless browser: %w", err)
		}

		var errDiscover error
		wsURL, errDiscover = waitForCDPTarget(ctx, port)
		if errDiscover != nil {
			_ = chromeCmd.Process.Kill()
			_ = chromeCmd.Wait()
			_ = os.RemoveAll(profileDir)
			return nil, errDiscover
		}
	}

	client, err := newCDPClient(wsURL)
	if err != nil {
		cleanupChrome(chromeCmd, profileDir)
		return nil, err
	}

	setupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	_, _ = client.Call(setupCtx, "Page.enable", map[string]any{})
	_, _ = client.Call(setupCtx, "Runtime.enable", map[string]any{})
	if _, err := client.Call(setupCtx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             vpW,
		"height":            vpH,
		"deviceScaleFactor": 2,
		"mobile":            false,
	}); err != nil {
		_ = client.Close()
		cleanupChrome(chromeCmd, profileDir)
		return nil, fmt.Errorf("capture: set viewport: %w", err)
	}

	if cfg.Target.URL != "" {
		if _, err := client.Call(setupCtx, "Page.navigate", map[string]any{"url": cfg.Target.URL}); err != nil {
			_ = client.Close()
			cleanupChrome(chromeCmd, profileDir)
			return nil, fmt.Errorf("capture: navigate %s: %w", cfg.Target.URL, err)
		}
		waitForPageReady(setupCtx, client)
	}

	uiBounds := extractDOMBounds(setupCtx, client, cfg.Target.Selectors)

	absOut, err := filepath.Abs(cfg.OutDir)
	if err != nil {
		_ = client.Close()
		cleanupChrome(chromeCmd, profileDir)
		return nil, err
	}
	mediaDir := filepath.Join(absOut, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		_ = client.Close()
		cleanupChrome(chromeCmd, profileDir)
		return nil, err
	}
	videoPath := filepath.Join(mediaDir, "video.mov")

	started := time.Now()
	bounds := Region{X: 0, Y: 0, W: float64(vpW), H: float64(vpH)}
	sess := &webSession{
		id:         fmt.Sprintf("web-%d", started.UnixNano()),
		cfg:        cfg,
		bounds:     bounds,
		videoPath:  videoPath,
		cdp:        client,
		chromeCmd:  chromeCmd,
		profileDir: profileDir,
		telemetry:  NewTelemetryRecorder(bounds, started),
		uiBounds:   uiBounds,
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
		scriptDone: make(chan struct{}),
		curX:       float64(vpW) * 0.5,
		curY:       float64(vpH) * 0.5,
		startedAt:  started,
	}

	go sess.captureLoop()
	if len(cfg.Actions) > 0 {
		go sess.runActionScript(cfg.Actions)
	} else {
		close(sess.scriptDone)
	}
	return sess, nil
}

func (s *webSession) WaitScript(done <-chan struct{}) error {
	select {
	case <-s.scriptDone:
		return s.scriptErr
	case <-done:
		return context.Canceled
	}
}

func (s *webSession) sleepOrStop(d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-s.stopCh:
		return false
	case <-t.C:
		return true
	}
}

func (s *webSession) resolveActionTarget(ctx context.Context, st ActionStep) (px, py float64, uiRect *take.NormalizedRect, err error) {
	vpW := s.bounds.W
	vpH := s.bounds.H
	if strings.TrimSpace(st.Selector) != "" {
		selJSON, _ := json.Marshal(st.Selector)
		expr := fmt.Sprintf(`(() => {
			const el = document.querySelector(%s);
			if (!el) return null;
			el.scrollIntoView({block: 'nearest', inline: 'nearest'});
			const r = el.getBoundingClientRect();
			return {x: r.left, y: r.top, w: r.width, h: r.height};
		})()`, string(selJSON))
		raw, callErr := s.cdp.Call(ctx, "Runtime.evaluate", map[string]any{
			"expression":    expr,
			"returnByValue": true,
		})
		if callErr != nil {
			return 0, 0, nil, callErr
		}
		var env struct {
			Result struct {
				Value *struct {
					X float64 `json:"x"`
					Y float64 `json:"y"`
					W float64 `json:"w"`
					H float64 `json:"h"`
				} `json:"value"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Result.Value != nil && env.Result.Value.W > 0 && env.Result.Value.H > 0 {
			v := env.Result.Value
			nr := take.NormalizedRect{
				X: v.X / vpW,
				Y: v.Y / vpH,
				W: v.W / vpW,
				H: v.H / vpH,
			}.Clamp()
			if nr.Valid() {
				uiRect = &nr
			}
			return v.X + v.W*0.5, v.Y + v.H*0.5, uiRect, nil
		}
		if st.X == nil || st.Y == nil {
			return 0, 0, nil, fmt.Errorf("capture: selector %q not found", st.Selector)
		}
	}
	if st.X != nil && st.Y != nil {
		return clamp01(*st.X) * vpW, clamp01(*st.Y) * vpH, nil, nil
	}
	return s.curX, s.curY, nil, nil
}

func (s *webSession) smoothMoveTo(ctx context.Context, dstX, dstY float64, dur time.Duration) bool {
	startX, startY := s.curX, s.curY
	dist := math.Hypot(dstX-startX, dstY-startY)
	vpDiag := math.Hypot(s.bounds.W, s.bounds.H)
	if vpDiag <= 0 {
		vpDiag = 1600
	}
	normDist := dist / vpDiag
	// Adaptive minimum duration so long glides stay silky-smooth at ~60Hz with small per-step deltas.
	minDur := time.Duration(140+normDist*360) * time.Millisecond
	if dur <= 0 {
		dur = minDur
	} else if dur < minDur {
		dur = minDur
	}
	steps := max(int(math.Ceil(float64(dur)/float64(16*time.Millisecond))), 10)
	stepDur := dur / time.Duration(steps)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		// Quintic smootherstep ease-in-out for organic 60fps pointer glide.
		ease := t * t * t * (t*(t*6-15) + 10)
		nx := startX + (dstX-startX)*ease
		ny := startY + (dstY-startY)*ease
		_, _ = s.cdp.Call(ctx, "Input.dispatchMouseEvent", map[string]any{
			"type": "mouseMoved",
			"x":    nx,
			"y":    ny,
		})
		s.telemetry.RecordEventAt(time.Now(), nx, ny, take.EventMove, "", "", nil)
		s.curX, s.curY = nx, ny
		if !s.sleepOrStop(stepDur) {
			return false
		}
	}
	return true
}

func (s *webSession) runActionScript(steps []ActionStep) {
	defer close(s.scriptDone)
	// Brief settle so initial frame is captured cleanly before first action.
	if !s.sleepOrStop(180 * time.Millisecond) {
		return
	}

	for _, st := range steps {
		callCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		switch st.Action {
		case ActionWait:
			ms := st.Ms
			if ms <= 0 {
				ms = st.DurationMs
			}
			cancel()
			if !s.sleepOrStop(time.Duration(ms) * time.Millisecond) {
				return
			}
			continue

		case ActionHover:
			px, py, _, err := s.resolveActionTarget(callCtx, st)
			if err == nil {
				dur := time.Duration(st.DurationMs) * time.Millisecond
				if dur <= 0 {
					dur = 260 * time.Millisecond
				}
				if !s.smoothMoveTo(callCtx, px, py, dur) {
					cancel()
					return
				}
			} else {
				s.scriptErr = err
			}

		case ActionClick:
			px, py, uiRect, err := s.resolveActionTarget(callCtx, st)
			if err == nil {
				dur := time.Duration(st.DurationMs) * time.Millisecond
				if dur <= 0 {
					dur = 220 * time.Millisecond
				}
				if !s.smoothMoveTo(callCtx, px, py, dur) {
					cancel()
					return
				}
				s.opMu.Lock()
				_, _ = s.cdp.Call(callCtx, "Input.dispatchMouseEvent", map[string]any{
					"type":       "mousePressed",
					"x":          px,
					"y":          py,
					"button":     "left",
					"buttons":    1,
					"clickCount": 1,
				})
				s.telemetry.RecordEventAt(time.Now(), px, py, take.EventClick, "left", "", uiRect)
				if !s.sleepOrStop(50 * time.Millisecond) {
					s.opMu.Unlock()
					cancel()
					return
				}
				_, _ = s.cdp.Call(callCtx, "Input.dispatchMouseEvent", map[string]any{
					"type":       "mouseReleased",
					"x":          px,
					"y":          py,
					"button":     "left",
					"buttons":    0,
					"clickCount": 1,
				})
				s.opMu.Unlock()
				if !s.sleepOrStop(140 * time.Millisecond) {
					cancel()
					return
				}
				s.captureNow()
			} else {
				s.scriptErr = err
			}

		case ActionType:
			if strings.TrimSpace(st.Selector) != "" {
				if px, py, uiRect, err := s.resolveActionTarget(callCtx, st); err == nil {
					if !s.smoothMoveTo(callCtx, px, py, 160*time.Millisecond) {
						cancel()
						return
					}
					s.opMu.Lock()
					_, _ = s.cdp.Call(callCtx, "Input.dispatchMouseEvent", map[string]any{
						"type": "mousePressed", "x": px, "y": py, "button": "left", "buttons": 1, "clickCount": 1,
					})
					_, _ = s.cdp.Call(callCtx, "Input.dispatchMouseEvent", map[string]any{
						"type": "mouseReleased", "x": px, "y": py, "button": "left", "buttons": 0, "clickCount": 1,
					})
					s.opMu.Unlock()
					s.telemetry.RecordEventAt(time.Now(), px, py, take.EventClick, "left", "", uiRect)
				}
			}
			for _, r := range st.Text {
				ch := string(r)
				s.opMu.Lock()
				_, _ = s.cdp.Call(callCtx, "Input.dispatchKeyEvent", map[string]any{
					"type": "keyDown", "text": ch, "key": ch,
				})
				_, _ = s.cdp.Call(callCtx, "Input.dispatchKeyEvent", map[string]any{
					"type": "keyUp", "key": ch,
				})
				s.opMu.Unlock()
				s.telemetry.RecordEventAt(time.Now(), s.curX, s.curY, take.EventKey, "", ch, nil)
				if !s.sleepOrStop(55 * time.Millisecond) {
					cancel()
					return
				}
			}
			s.captureNow()

		case ActionScroll:
			dur := time.Duration(st.DurationMs) * time.Millisecond
			if dur <= 0 {
				dur = 350 * time.Millisecond
			}
			nSteps := max(int(dur/(24*time.Millisecond)), 10)
			stepDY := st.DY / float64(nSteps)
			stepDur := dur / time.Duration(nSteps)
			for i := 0; i < nSteps; i++ {
				_, _ = s.cdp.Call(callCtx, "Input.dispatchMouseEvent", map[string]any{
					"type":   "mouseWheel",
					"x":      s.curX,
					"y":      s.curY,
					"deltaX": 0,
					"deltaY": stepDY,
				})
				s.telemetry.RecordEventAt(time.Now(), s.curX, s.curY, take.EventScroll, "", "", nil)
				if !s.sleepOrStop(stepDur) {
					cancel()
					return
				}
			}
			s.captureNow()

		case ActionMark:
			s.telemetry.MarkAt(time.Now(), st.Label, MarkMeta{Note: st.Note})
			// Refresh DOM ui_bounds snapshot at each semantic mark!
			if freshUI := extractDOMBounds(callCtx, s.cdp, s.cfg.Target.Selectors); len(freshUI) > 0 {
				s.uiMu.Lock()
				s.uiBounds = MergeUIElements(s.uiBounds, freshUI)
				s.uiMu.Unlock()
			}
			s.captureNow()
		}
		cancel()
	}
	// Small tail hold so the final UI state settles cleanly in video.
	_ = s.sleepOrStop(260 * time.Millisecond)
	s.captureNow()
}

func (s *webSession) ID() string     { return s.id }
func (s *webSession) Bounds() Region { return s.bounds }

func (s *webSession) Mark(label string, meta MarkMeta) (take.Marker, error) {
	return s.telemetry.MarkAt(time.Now(), label, meta), nil
}

func (s *webSession) captureNow() {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	captureT := time.Since(s.startedAt)
	raw, err := s.cdp.Call(callCtx, "Page.captureScreenshot", map[string]any{
		"format":  "jpeg",
		"quality": 90,
	})
	if err != nil {
		return
	}
	var resp struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(raw, &resp) != nil || resp.Data == "" {
		return
	}
	imgBytes, err := base64.StdEncoding.DecodeString(resp.Data)
	if err != nil {
		return
	}
	decoded, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return
	}
	b := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, b.Min, draw.Src)

	s.frameMu.Lock()
	s.frames = append(s.frames, capturedFrame{t: captureT, img: rgba})
	s.frameMu.Unlock()
}

func (s *webSession) captureLoop() {
	defer close(s.doneCh)
	interval := 120 * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	s.captureNow()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.captureNow()
		}
	}
}

func (s *webSession) Stop(ctx context.Context) (*take.Bundle, error) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, fmt.Errorf("capture: web session %s already stopped", s.id)
	}
	s.stopped = true
	s.mu.Unlock()

	close(s.stopCh)
	<-s.doneCh

	elapsed := time.Since(s.startedAt)
	_ = s.cdp.Close()
	cleanupChrome(s.chromeCmd, s.profileDir)

	s.frameMu.Lock()
	frames := s.frames
	s.frameMu.Unlock()
	if len(frames) == 0 {
		return nil, fmt.Errorf("capture: web capture produced 0 frames")
	}

	targetDur := elapsed
	if s.cfg.Duration > 0 && targetDur < s.cfg.Duration {
		targetDur = s.cfg.Duration
	}
	if targetDur < 500*time.Millisecond {
		targetDur = 500 * time.Millisecond
	}

	if err := encodeFramesToMOV(ctx, frames, targetDur, s.videoPath); err != nil {
		return nil, err
	}

	s.uiMu.Lock()
	uiSnap := append([]take.UIElement(nil), s.uiBounds...)
	s.uiMu.Unlock()

	events, markers := s.telemetry.Snapshot()
	return FinalizeTakeBundleWithUI(ctx, s.cfg, s.videoPath, events, markers, uiSnap)
}

func encodeFramesToMOV(ctx context.Context, frames []capturedFrame, dur time.Duration, outPath string) error {
	w := frames[0].img.Bounds().Dx()
	h := frames[0].img.Bounds().Dy()
	// H.264 requires even dimensions
	if w%2 != 0 {
		w--
	}
	if h%2 != 0 {
		h--
	}
	const fps = 30
	totalOut := max(int(dur.Seconds()*fps), 15)

	codec := "libx264"
	if runtime.GOOS == "darwin" {
		codec = "h264_videotoolbox"
	}
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-v", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-r", fmt.Sprintf("%d", fps),
		"-i", "pipe:0",
		"-c:v", codec,
		"-b:v", "12M",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		outPath,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	rowBytes := w * 4
	srcIdx := 0
	for i := 0; i < totalOut; i++ {
		outT := time.Duration(float64(i) / float64(fps) * float64(time.Second))
		for srcIdx+1 < len(frames) && frames[srcIdx+1].t <= outT {
			srcIdx++
		}
		img := frames[srcIdx].img
		if img.Stride == rowBytes && img.Bounds().Dy() == h {
			if _, err := stdin.Write(img.Pix); err != nil {
				break
			}
		} else {
			for y := 0; y < h; y++ {
				off := y * img.Stride
				if _, err := stdin.Write(img.Pix[off : off+rowBytes]); err != nil {
					break
				}
			}
		}
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("capture: encode web video: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func extractDOMBounds(ctx context.Context, client *cdpClient, extraSelectors []string) []take.UIElement {
	sel := "[data-reel-id], button, a, input, nav, [role], section, article"
	if len(extraSelectors) > 0 {
		sel = strings.Join(extraSelectors, ", ") + ", " + sel
	}
	expr := fmt.Sprintf(`(() => {
		const vw = Math.max(window.innerWidth || 1, 1);
		const vh = Math.max(window.innerHeight || 1, 1);
		const nodes = Array.from(document.querySelectorAll(%q));
		const seen = new Set();
		const out = [];
		let idx = 0;
		for (const el of nodes) {
			const r = el.getBoundingClientRect();
			if (r.width < 8 || r.height < 8) continue;
			if (r.right <= 0 || r.bottom <= 0 || r.left >= vw || r.top >= vh) continue;
			const st = window.getComputedStyle(el);
			if (st.display === 'none' || st.visibility === 'hidden' || parseFloat(st.opacity) === 0) continue;
			const x0 = Math.max(0, Math.min(1, r.left / vw));
			const y0 = Math.max(0, Math.min(1, r.top / vh));
			const x1 = Math.max(0, Math.min(1, r.right / vw));
			const y1 = Math.max(0, Math.min(1, r.bottom / vh));
			const w = x1 - x0, h = y1 - y0;
			if (w <= 0.005 || h <= 0.005) continue;
			const reelId = el.getAttribute('data-reel-id') || el.id || '';
			const text = (el.innerText || el.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 60);
			let id = reelId;
			if (!id) {
				idx++;
				id = el.tagName.toLowerCase() + '-' + idx;
			}
			if (seen.has(id)) continue;
			seen.add(id);
			out.push({
				id,
				role: el.getAttribute('role') || el.tagName.toLowerCase(),
				tag: el.tagName.toLowerCase(),
				text,
				selector: reelId ? ('[data-reel-id="' + reelId + '"]') : el.tagName.toLowerCase(),
				bounds: {
					x: Math.round(x0 * 10000) / 10000,
					y: Math.round(y0 * 10000) / 10000,
					w: Math.round(w * 10000) / 10000,
					h: Math.round(h * 10000) / 10000
				}
			});
			if (out.length >= 64) break;
		}
		return JSON.stringify(out);
	})()`, sel)

	raw, err := client.Call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	})
	if err != nil {
		return nil
	}
	var evalResp struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &evalResp) != nil || evalResp.Result.Value == "" {
		return nil
	}
	var elems []take.UIElement
	_ = json.Unmarshal([]byte(evalResp.Result.Value), &elems)
	return elems
}

func waitForPageReady(ctx context.Context, client *cdpClient) {
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := client.Call(ctx, "Runtime.evaluate", map[string]any{
			"expression":    "document.readyState",
			"returnByValue": true,
		})
		if err == nil && strings.Contains(string(raw), "complete") {
			time.Sleep(250 * time.Millisecond)
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
}

func pickFreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func waitForCDPTarget(ctx context.Context, port int) (string, error) {
	listURL := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	client := &http.Client{Timeout: 1 * time.Second}
	deadline := time.Now().Add(10 * time.Second)

	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		resp, err := client.Get(listURL)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			if json.Unmarshal(body, &targets) == nil {
				for _, t := range targets {
					if t.Type == "page" && t.WebSocketDebuggerURL != "" {
						return t.WebSocketDebuggerURL, nil
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", fmt.Errorf("capture: timed out waiting for Chrome DevTools target on port %d", port)
}

func cleanupChrome(cmd *exec.Cmd, profileDir string) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	if profileDir != "" {
		_ = os.RemoveAll(profileDir)
	}
}
