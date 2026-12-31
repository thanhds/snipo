// icon vẽ res/icon.ico bằng mã, mỗi cỡ vẽ riêng nên cỡ nhỏ vẫn nét. Chạy ở gốc repo:
//
//	go run ./tools/icon
//
// Hình: bốn góc của một vùng đang chọn, góc đang kéo có màu.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"log"
	"math"
	"os"

	"snip/internal/draw"
)

// render vẽ icon cạnh n điểm ảnh. Tới 32 thì tràn hết ô, nét dày và không có ánh màu, vì những thứ đó chỉ làm nó nhoè.
func render(n int) *draw.Image {
	m, k := draw.New(n, n), float64(n)/256
	all, small := m.Bounds(), n <= 32
	inset, line, lo, arm := 8.0, 18.0, 74.0, 31.0
	if small {
		inset, line, lo, arm = 0, 28, 60, 36
	}
	in := int(math.Round(inset * k))
	m.Fill(all.Inset(in), 56*k, 0x12171C, 1, all)
	if !small {
		glow := draw.New(n, n) // ánh màu từ hai góc trên, chỉ lấy màu, độ đục giữ theo ô nền
		for i := range glow.Pix {
			x, y, at := float64(i%n)/k, float64(i/n)/k, image.Rect(i%n, i/n, i%n+1, i/n+1)
			glow.Fill(at, 0, 0x12171C, 1, all)
			glow.Fill(at, 0, 0x1C6A55, max(0, 1-math.Hypot(x, y)/256), all)
			glow.Fill(at, 0, 0x2A5F96, max(0, 1-math.Hypot(256-x, y)/256), all)
			m.Pix[i] = m.Pix[i]&0xFF000000 | glow.Pix[i]&0xFFFFFF
		}
	}
	hi := 256 - lo
	for _, c := range []struct {
		x, y, dx, dy float64
		tint         uint32
	}{{lo, lo, arm, arm, 0xF3F5F7}, {hi, lo, -arm, arm, 0xF3F5F7}, {lo, hi, arm, -arm, 0xF3F5F7}, {hi, hi, -arm, -arm, 0x6FDCB0}} {
		m.Stroke([]draw.Pt{{X: (c.x + c.dx) * k, Y: c.y * k}, {X: c.x * k, Y: c.y * k}, {X: c.x * k, Y: (c.y + c.dy) * k}}, line*k, c.tint, 1, all)
	}
	return m
}

func encode(m *draw.Image) []byte {
	out := image.NewNRGBA(m.Bounds())
	for i, p := range m.Pix {
		copy(out.Pix[i*4:], []byte{byte(p >> 16), byte(p >> 8), byte(p), byte(p >> 24)})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

func main() {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	var head, data bytes.Buffer
	binary.Write(&head, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		b := encode(render(n))
		head.Write([]byte{byte(n), byte(n), 0, 0, 1, 0, 32, 0}) // 256 ghi là 0
		binary.Write(&head, binary.LittleEndian, []uint32{uint32(len(b)), uint32(6 + 16*len(sizes) + data.Len())})
		data.Write(b)
	}
	if err := os.WriteFile("res/icon.ico", append(head.Bytes(), data.Bytes()...), 0o644); err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 { // xem thử các cỡ
		sheet := draw.New(620, 280)
		sheet.Fill(image.Rect(0, 0, 310, 280), 0, 0x202020, 1, sheet.Bounds())
		sheet.Fill(image.Rect(310, 0, 620, 280), 0, 0xF0F0F0, 1, sheet.Bounds())
		for side := range 2 {
			x := 12 + side*310
			for _, n := range []int{16, 20, 24, 32, 48, 64} {
				paste(sheet, render(n), x, 12)
				x += n + 10
			}
			paste(sheet, render(128), 12+side*310, 100)
		}
		os.WriteFile(os.Args[1], encode(sheet), 0o644)
	}
}

func paste(dst, src *draw.Image, x, y int) {
	for i, p := range src.Pix {
		at := image.Pt(x+i%src.W, y+i/src.W)
		dst.Fill(image.Rectangle{Min: at, Max: at.Add(image.Pt(1, 1))}, 0, p&0xFFFFFF, float64(p>>24)/255, dst.Bounds())
	}
}
