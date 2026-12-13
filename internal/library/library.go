package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"reel/pkg/authoring"
)

const (
	envReelHome = "REEL_HOME"
	maxRecents  = 40
)

// ExportItem describes a rendered media artifact inside ExportsDir.
type ExportItem struct {
	Path      string    `json:"path"`
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	Ext       string    `json:"ext"`
	SizeBytes int64     `json:"size_bytes"`
	ModTime   time.Time `json:"mod_time"`
}

// ProjectItem describes an editable .reel.json project tracked in recent.json or ProjectsDir.
type ProjectItem struct {
	Path    string    `json:"path"`
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Aspect  string    `json:"aspect"`
	Theme   string    `json:"theme"`
	ModTime time.Time `json:"mod_time"`
}

type recentFile struct {
	Projects []string `json:"projects"`
}

// RootDir returns the canonical Reel library root (default ~/Movies/Reel,
// overridable via REEL_HOME for isolated tests).
func RootDir() string {
	if env := strings.TrimSpace(os.Getenv(envReelHome)); env != "" {
		if abs, err := filepath.Abs(env); err == nil {
			return abs
		}
		return filepath.Clean(env)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Clean("Movies/Reel")
	}
	return filepath.Join(home, "Movies", "Reel")
}

// ExportsDir returns the canonical finished-exports folder (~/Movies/Reel/Exports).
func ExportsDir() string {
	return filepath.Join(RootDir(), "Exports")
}

// ProjectsDir returns the canonical projects folder (~/Movies/Reel/Projects).
func ProjectsDir() string {
	return filepath.Join(RootDir(), "Projects")
}

// RecentPath returns the JSON index tracking recently opened/drafted projects.
func RecentPath() string {
	return filepath.Join(RootDir(), "recent.json")
}

// EnsureDirs creates RootDir, ExportsDir, and ProjectsDir if missing.
func EnsureDirs() error {
	for _, dir := range []string{RootDir(), ExportsDir(), ProjectsDir()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("library: mkdir %s: %w", dir, err)
		}
	}
	return nil
}

// DefaultExportPath builds a canonical timestamped export path inside ExportsDir:
// ~/Movies/Reel/Exports/<project-id>-<YYYYMMDD-HHMMSS>.<ext>
func DefaultExportPath(projectID, ext string) string {
	return DefaultExportPathAt(projectID, ext, time.Now())
}

// DefaultExportPathAt builds a canonical export path using an explicit timestamp.
func DefaultExportPathAt(projectID, ext string, now time.Time) string {
	slug := sanitizeSlug(projectID)
	if slug == "" {
		slug = "reel-export"
	}
	cleanExt := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	if cleanExt == "" {
		cleanExt = "mp4"
	}
	stamp := now.Format("20060102-150405")
	return filepath.Join(ExportsDir(), fmt.Sprintf("%s-%s.%s", slug, stamp, cleanExt))
}

// RecordRecentProject prepends a project path into recent.json (deduplicated, order-preserved).
func RecordRecentProject(projectPath string) error {
	trimmed := strings.TrimSpace(projectPath)
	if trimmed == "" {
		return nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		abs = filepath.Clean(trimmed)
	}
	if err := EnsureDirs(); err != nil {
		return err
	}

	existing := loadRecentPaths()
	out := make([]string, 0, min(len(existing)+1, maxRecents))
	out = append(out, abs)
	for _, p := range existing {
		if filepath.Clean(p) == abs {
			continue
		}
		out = append(out, p)
		if len(out) >= maxRecents {
			break
		}
	}

	raw, err := json.MarshalIndent(recentFile{Projects: out}, "", "  ")
	if err != nil {
		return fmt.Errorf("library: marshal recent.json: %w", err)
	}
	raw = append(raw, '\n')
	return os.WriteFile(RecentPath(), raw, 0o644)
}

// ListRecentProjects returns existing deduplicated project paths from recent.json.
func ListRecentProjects() []string {
	paths := loadRecentPaths()
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		if info, err := os.Stat(clean); err == nil && !info.IsDir() {
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out
}

func loadRecentPaths() []string {
	raw, err := os.ReadFile(RecentPath())
	if err != nil {
		return nil
	}
	var rf recentFile
	if err := json.Unmarshal(raw, &rf); err != nil {
		return nil
	}
	return rf.Projects
}

// ListExports scans ExportsDir for finished video files (.mp4, .mov) sorted newest-first.
func ListExports() ([]ExportItem, error) {
	dir := ExportsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("library: read exports dir: %w", err)
	}
	items := make([]ExportItem, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".mp4" && ext != ".mov" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(dir, e.Name())
		items = append(items, ExportItem{
			Path:      full,
			Name:      e.Name(),
			Title:     humanizeExportName(e.Name()),
			Ext:       ext,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime(),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].ModTime.Equal(items[j].ModTime) {
			return items[i].ModTime.After(items[j].ModTime)
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

// ListProjects returns deduplicated projects from recent.json and ProjectsDir,
// preserving recent order first and appending discovered ProjectsDir files newest-first.
func ListProjects() ([]ProjectItem, error) {
	seen := make(map[string]bool)
	var orderedPaths []string

	for _, p := range ListRecentProjects() {
		if !seen[p] {
			seen[p] = true
			orderedPaths = append(orderedPaths, p)
		}
	}

	if entries, err := os.ReadDir(ProjectsDir()); err == nil {
		type diskProj struct {
			path string
			mod  time.Time
		}
		var disk []diskProj
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".reel.json") {
				continue
			}
			full := filepath.Clean(filepath.Join(ProjectsDir(), e.Name()))
			if seen[full] {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			disk = append(disk, diskProj{path: full, mod: info.ModTime()})
		}
		sort.Slice(disk, func(i, j int) bool {
			return disk[i].mod.After(disk[j].mod)
		})
		for _, d := range disk {
			seen[d.path] = true
			orderedPaths = append(orderedPaths, d.path)
		}
	}

	items := make([]ProjectItem, 0, len(orderedPaths))
	for _, p := range orderedPaths {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		item := ProjectItem{
			Path:    p,
			Title:   strings.TrimSuffix(filepath.Base(p), ".reel.json"),
			Aspect:  "16:9",
			Theme:   "kyoto-paper",
			ModTime: info.ModTime(),
		}
		if raw, err := os.ReadFile(p); err == nil {
			var proj authoring.Project
			if err := json.Unmarshal(raw, &proj); err == nil {
				item.ID = proj.ID
				if strings.TrimSpace(proj.Title) != "" {
					item.Title = strings.TrimSpace(proj.Title)
				}
				if proj.Output.Aspect != "" {
					item.Aspect = string(authoring.NormalizeAspect(string(proj.Output.Aspect)))
				}
				if strings.TrimSpace(proj.Theme) != "" {
					item.Theme = strings.TrimSpace(proj.Theme)
				}
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// DeleteExport safely deletes a file only if it resides directly inside ExportsDir.
func DeleteExport(targetPath string) error {
	if strings.TrimSpace(targetPath) == "" {
		return errors.New("library: empty export path")
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return fmt.Errorf("library: resolve path: %w", err)
	}
	absExports, err := filepath.Abs(ExportsDir())
	if err != nil {
		return fmt.Errorf("library: resolve exports dir: %w", err)
	}
	rel, err := filepath.Rel(absExports, absTarget)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("library: refusing to delete file outside Exports directory: %s", absTarget)
	}
	if err := os.Remove(absTarget); err != nil {
		return fmt.Errorf("library: delete export %s: %w", absTarget, err)
	}
	return nil
}

// FormatBytes formats a byte count into a concise human-readable string (e.g. "25.8 MB").
func FormatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	f := float64(n)
	switch {
	case f >= gb:
		return fmt.Sprintf("%.2f GB", f/gb)
	case f >= mb:
		return fmt.Sprintf("%.1f MB", f/mb)
	case f >= kb:
		return fmt.Sprintf("%.0f KB", f/kb)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func humanizeExportName(filename string) string {
	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	// Strip trailing -YYYYMMDD-HHMMSS timestamp if present
	parts := strings.Split(base, "-")
	if len(parts) >= 3 {
		last := parts[len(parts)-1]
		prev := parts[len(parts)-2]
		if len(last) == 6 && len(prev) == 8 && allDigits(last) && allDigits(prev) {
			base = strings.Join(parts[:len(parts)-2], "-")
		}
	}
	words := strings.FieldsFunc(base, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	if len(words) == 0 {
		return filename
	}
	return strings.Join(words, " ")
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}
