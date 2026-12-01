//go:build ignore

package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func renderIcon(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	size := float64(min(w, h))
	cx, cy := float64(w)/2.0, float64(h)/2.0
	box := size * 0.86
	half := box / 2.0
	rad := box * 0.22

	rOuter := box * 0.27
	stroke := math.Max(2.0, box*0.085)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			// Rounded square background centered in canvas
			dx := math.Abs(fx-cx) - (half - rad)
			dy := math.Abs(fy-cy) - (half - rad)
			distBox := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad

			if distBox > 0.5 {
				// Transparent outside rounded tile on square icons, dark bg on wide tile
				if w != h {
					img.SetNRGBA(x, y, color.NRGBA{R: 11, G: 15, B: 25, A: 255})
				}
				continue
			}

			t := math.Max(0, math.Min(1, ((fx-(cx-half))+(fy-(cy-half)))/(2*box)))
			r := uint8(79 + (6-79)*t)
			g := uint8(70 + (182-70)*t)
			b := uint8(229 + (212-229)*t)

			// Draw clean white ring with two opposite gaps (sync arrows silhouette)
			rx, ry := fx-cx, fy-cy
			distRing := math.Abs(math.Hypot(rx, ry) - rOuter)
			angle := math.Atan2(ry, rx) // -pi..pi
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

func main() {
	outDir := "packaging/msix/Assets"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}

	specs := []struct {
		name string
		w, h int
	}{
		{"StoreLogo.png", 50, 50},
		{"Square44x44Logo.png", 44, 44},
		{"Square150x150Logo.png", 150, 150},
		{"Wide310x150Logo.png", 310, 150},
	}

	for _, s := range specs {
		p := filepath.Join(outDir, s.name)
		f, err := os.Create(p)
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, renderIcon(s.w, s.h)); err != nil {
			_ = f.Close()
			panic(err)
		}
		_ = f.Close()
		fmt.Printf("generated %s (%dx%d)\n", p, s.w, s.h)
	}
}
