//go:build ignore

package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func renderSquareLogo(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	size := float64(min(w, h))
	cx, cy := float64(w)/2.0, float64(h)/2.0
	box := size * 0.72
	half := box / 2.0
	rad := box * 0.22
	rOuter := box * 0.27
	stroke := math.Max(4.0, box*0.085)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			// Deep slate studio backdrop
			bgT := fy / float64(h)
			bgR := uint8(7 + 6*bgT)
			bgG := uint8(10 + 9*bgT)
			bgB := uint8(19 + 17*bgT)
			img.SetNRGBA(x, y, color.NRGBA{R: bgR, G: bgG, B: bgB, A: 255})

			dx := math.Abs(fx-cx) - (half - rad)
			dy := math.Abs(fy-cy) - (half - rad)
			distBox := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad
			if distBox > 0.5 {
				continue
			}

			t := math.Max(0, math.Min(1, ((fx-(cx-half))+(fy-(cy-half)))/(2*box)))
			r := uint8(79 + (6-79)*t)
			g := uint8(70 + (182-70)*t)
			b := uint8(229 + (212-229)*t)

			rx, ry := fx-cx, fy-cy
			distRing := math.Abs(math.Hypot(rx, ry) - rOuter)
			angle := math.Atan2(ry, rx)
			inGap := (angle > -0.35 && angle < 0.35) || (angle > math.Pi-0.35 || angle < -math.Pi+0.35)
			if distRing <= stroke/2 && !inGap {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	return img
}

func resizeBilinear(src image.Image, dstW, dstH int) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(dstH) - 0.5
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		fy := sy - float64(y0)
		if y0 < 0 {
			y0 = 0
		}
		if y1 >= sh {
			y1 = sh - 1
		}
		for x := 0; x < dstW; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dstW) - 0.5
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			fx := sx - float64(x0)
			if x0 < 0 {
				x0 = 0
			}
			if x1 >= sw {
				x1 = sw - 1
			}
			c00 := color.NRGBAModel.Convert(src.At(sb.Min.X+x0, sb.Min.Y+y0)).(color.NRGBA)
			c10 := color.NRGBAModel.Convert(src.At(sb.Min.X+x1, sb.Min.Y+y0)).(color.NRGBA)
			c01 := color.NRGBAModel.Convert(src.At(sb.Min.X+x0, sb.Min.Y+y1)).(color.NRGBA)
			c11 := color.NRGBAModel.Convert(src.At(sb.Min.X+x1, sb.Min.Y+y1)).(color.NRGBA)

			lerp := func(a, b, c, d uint8) uint8 {
				top := float64(a)*(1-fx) + float64(b)*fx
				bot := float64(c)*(1-fx) + float64(d)*fx
				return uint8(math.Round(top*(1-fy) + bot*fy))
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: lerp(c00.R, c10.R, c01.R, c11.R),
				G: lerp(c00.G, c10.G, c01.G, c11.G),
				B: lerp(c00.B, c10.B, c01.B, c11.B),
				A: 255,
			})
		}
	}
	return dst
}

func savePNG(path string, img image.Image) {
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
	b := img.Bounds()
	fmt.Printf("generated %s (%dx%d)\n", path, b.Dx(), b.Dy())
}

func convertTo1080p(srcPath, dstPath string) {
	f, err := os.Open(srcPath)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		panic(err)
	}
	savePNG(dstPath, resizeBilinear(src, 1920, 1080))
}

func main() {
	outDir := filepath.Join("dist", "store-assets")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}

	savePNG(filepath.Join(outDir, "Logo-300x300.png"), renderSquareLogo(300, 300))
	savePNG(filepath.Join(outDir, "BoxArt-1080x1080.png"), renderSquareLogo(1080, 1080))
	savePNG(filepath.Join(outDir, "PosterArt-720x1080.png"), renderSquareLogo(720, 1080))
	convertTo1080p(filepath.Join("docs", "assets", "hero-showcase.jpg"), filepath.Join(outDir, "Screenshot-1-Interface-1920x1080.png"))
	convertTo1080p(filepath.Join("docs", "assets", "sync-architecture.jpg"), filepath.Join(outDir, "Screenshot-2-SyncSafety-1920x1080.png"))
}
