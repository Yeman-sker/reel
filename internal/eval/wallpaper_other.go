//go:build !darwin

package eval

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
)

// DecodeWallpaperCover decodes standard PNG/JPEG wallpapers on non-darwin platforms
// with centered aspect-fill ("cover") cropping.
func DecodeWallpaperCover(path string, dstW, dstH int) (*image.RGBA, error) {
	if path == "" || dstW <= 0 || dstH <= 0 {
		return nil, fmt.Errorf("eval: invalid wallpaper decode args")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, fmt.Errorf("eval: empty wallpaper image")
	}

	rgba := image.NewRGBA(image.Rect(0, 0, srcW, srcH))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)

	scale := math.Max(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
	cropW := float64(dstW) / scale
	cropH := float64(dstH) / scale
	ox := (float64(srcW) - cropW) * 0.5
	oy := (float64(srcH) - cropH) * 0.5

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := int(math.Min(float64(srcH-1), math.Max(0, oy+(float64(y)+0.5)/scale)))
		for x := 0; x < dstW; x++ {
			sx := int(math.Min(float64(srcW-1), math.Max(0, ox+(float64(x)+0.5)/scale)))
			si := sy*rgba.Stride + sx*4
			di := y*dst.Stride + x*4
			copy(dst.Pix[di:di+4], rgba.Pix[si:si+4])
		}
	}
	return dst, nil
}
