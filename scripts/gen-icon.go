//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func main() {
	outPath := filepath.Join("build", "windows", "icon.ico")
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		panic(err)
	}

	sizes := []int{16, 32, 48, 256}
	pngImages := make([][]byte, 0, len(sizes))
	for _, sz := range sizes {
		img := renderIcon(sz)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			panic(err)
		}
		pngImages = append(pngImages, buf.Bytes())
	}

	var ico bytes.Buffer
	// ICONDIR header: reserved=0, type=1 (ICO), count=len(sizes)
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(len(sizes)))

	offset := 6 + 16*len(sizes)
	for i, sz := range sizes {
		w := uint8(sz)
		if sz >= 256 {
			w = 0
		}
		ico.WriteByte(w)                                                          // bWidth
		ico.WriteByte(w)                                                          // bHeight
		ico.WriteByte(0)                                                          // bColorCount
		ico.WriteByte(0)                                                          // bReserved
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))                    // wPlanes
		_ = binary.Write(&ico, binary.LittleEndian, uint16(32))                   // wBitCount
		_ = binary.Write(&ico, binary.LittleEndian, uint32(len(pngImages[i])))    // dwBytesInRes
		_ = binary.Write(&ico, binary.LittleEndian, uint32(offset))               // dwImageOffset
		offset += len(pngImages[i])
	}
	for _, data := range pngImages {
		ico.Write(data)
	}

	if err := os.WriteFile(outPath, ico.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("generated %s (%d bytes)\n", outPath, ico.Len())
}

func renderIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size)
	cx, cy := s/2.0, s/2.0
	radius := s * 0.22

	// Supersampled 3x3 for smooth anti-aliased rounded square + dual sync arcs.
	const ss = 3
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var rSum, gSum, bSum, aSum float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px) + (float64(sx)+0.5)/ss
					y := float64(py) + (float64(sy)+0.5)/ss
					c := samplePixel(x, y, s, cx, cy, radius)
					a := float64(c.A) / 255.0
					rSum += float64(c.R) * a
					gSum += float64(c.G) * a
					bSum += float64(c.B) * a
					aSum += a
				}
			}
			n := float64(ss * ss)
			avgA := aSum / n
			if avgA <= 0.001 {
				img.SetNRGBA(px, py, color.NRGBA{})
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Min(255, rSum/aSum)),
				G: uint8(math.Min(255, gSum/aSum)),
				B: uint8(math.Min(255, bSum/aSum)),
				A: uint8(math.Min(255, avgA*255.0)),
			})
		}
	}
	return img
}

func samplePixel(x, y, s, cx, cy, r float64) color.NRGBA {
	margin := s * 0.04
	dx := math.Abs(x-cx) - (s/2.0 - margin - r)
	dy := math.Abs(y-cy) - (s/2.0 - margin - r)
	dist := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
	if dist > 0 {
		return color.NRGBA{}
	}

	// Indigo (#4f46e5) to Cyan (#06b6d4) diagonal gradient
	t := (x + y) / (2.0 * s)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	bgR := uint8(79*(1-t) + 6*t)
	bgG := uint8(70*(1-t) + 182*t)
	bgB := uint8(229*(1-t) + 212*t)

	// Draw white dual-sync circular ring + arrowheads
	nx := (x - cx) / s
	ny := (y - cy) / s
	rad := math.Hypot(nx, ny)
	ang := math.Atan2(ny, nx) // [-pi, pi]

	inRing := rad >= 0.20 && rad <= 0.30
	// Two arcs with gaps around 0 and pi
	inArc1 := inRing && ang > -math.Pi*0.82 && ang < -math.Pi*0.12
	inArc2 := inRing && ang > math.Pi*0.18 && ang < math.Pi*0.88

	// Arrowhead 1 near top-right (-0.12*pi, radius ~0.25)
	a1x, a1y := 0.25*math.Cos(-math.Pi*0.10), 0.25*math.Sin(-math.Pi*0.10)
	inHead1 := math.Abs(nx-a1x)+math.Abs(ny-a1y) < 0.09 && ny < a1y+0.03

	// Arrowhead 2 near bottom-left (0.90*pi, radius ~0.25)
	a2x, a2y := 0.25*math.Cos(math.Pi*0.90), 0.25*math.Sin(math.Pi*0.90)
	inHead2 := math.Abs(nx-a2x)+math.Abs(ny-a2y) < 0.09 && ny > a2y-0.03

	if inArc1 || inArc2 || inHead1 || inHead2 {
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return color.NRGBA{R: bgR, G: bgG, B: bgB, A: 255}
}
