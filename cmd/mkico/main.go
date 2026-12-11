package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

var glyph = []string{"#.##...#..", "##.....#..", "#....#####", "#......#..", "#......#.."}
var bg = [3]float64{55, 48, 163}

func render(n int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	N := float64(n)
	cell := 0.7 * N / 10
	x0, y0, rad := (N-10*cell)/2, (N-5*cell)/2, N*0.22
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			ins, gl := 0, 0
			for sy := 0; sy < 3; sy++ {
				for sx := 0; sx < 3; sx++ {
					px, py := float64(x)+(float64(sx)+.5)/3, float64(y)+(float64(sy)+.5)/3
					dx := math.Max(math.Max(rad-px, px-(N-rad)), 0)
					dy := math.Max(math.Max(rad-py, py-(N-rad)), 0)
					if dx*dx+dy*dy <= rad*rad {
						ins++
						cx, cy := int(math.Floor((px-x0)/cell)), int(math.Floor((py-y0)/cell))
						if cx >= 0 && cx < 10 && cy >= 0 && cy < 5 && glyph[cy][cx] == '#' {
							gl++
						}
					}
				}
			}
			if ins == 0 {
				continue
			}
			t := float64(gl) / float64(ins)
			c := func(b float64) uint8 { return uint8(math.Round(b + (255-b)*t)) }
			img.SetNRGBA(x, y, color.NRGBA{c(bg[0]), c(bg[1]), c(bg[2]), uint8(math.Round(255 * float64(ins) / 9))})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

func main() {
	path := "rplus.ico"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	sizes := []int{16, 32, 48, 64, 128, 256}
	imgs := make([][]byte, len(sizes))
	for i, s := range sizes {
		imgs[i] = render(s)
	}
	var out bytes.Buffer
	le := binary.LittleEndian
	binary.Write(&out, le, [3]uint16{0, 1, uint16(len(sizes))})
	off := 6 + 16*len(sizes)
	for i, s := range sizes {
		out.Write([]byte{byte(s % 256), byte(s % 256), 0, 0})
		binary.Write(&out, le, uint16(1))
		binary.Write(&out, le, uint16(32))
		binary.Write(&out, le, uint32(len(imgs[i])))
		binary.Write(&out, le, uint32(off))
		off += len(imgs[i])
	}
	for _, d := range imgs {
		out.Write(d)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		panic(err)
	}
}