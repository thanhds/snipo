package main

// Xuất bản quay thành ảnh động GIF.

import (
	"errors"
	"image"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"snip/internal/anim"
	"snip/internal/draw"
	"snip/internal/video"
)

// GIF nén kém nên phải chặn cỡ, nếu không một phút màn hình thành cả trăm MB.
const (
	gifWide    = 960 // cạnh dài nhất
	gifRate    = 12  // khung mỗi giây
	gifLongest = time.Minute
)

// toGIF đổi video ở src thành ảnh động nằm cạnh nó. progress được gọi với phần đã xong, từ 0 tới 1. Phải chạy trong video.Session.
func toGIF(src string, progress func(float64)) (path string, err error) {
	return unique(strings.TrimSuffix(src, ".mp4"), ".gif", func(dst string) (err error) {
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		defer func() {
			if err = errors.Join(err, out.Close()); err != nil {
				os.Remove(dst)
			}
		}()
		in, err := video.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		size := fit(image.Pt(in.W, in.H), image.Rect(0, 0, gifWide, gifWide)).Size()
		small := draw.New(size.X, size.Y)
		g := anim.NewWriter(out, size.X, size.Y)
		end := min(max(in.Length, time.Second/gifRate), gifLongest)
		told := 0.0
		for next := time.Duration(0); ; {
			m, at, err := in.Next()
			if err == io.EOF || err == nil && at >= end {
				return g.Close(end)
			}
			if err != nil {
				return err
			}
			if at < next {
				continue
			}
			next = (at*gifRate/time.Second + 1) * time.Second / gifRate
			small.Scale(small.Bounds(), m, m.Bounds(), small.Bounds())
			if err := g.Add(small, at); err != nil {
				return err
			}
			if part := float64(at) / float64(end); part >= told+0.02 { // từng khung một thì chỉ tổ bận
				told = part
				progress(part)
			}
		}
	})
}

// megabytes viết dung lượng theo kiểu Việt: 3,2 MB; nhỏ quá thì tính bằng KB.
func megabytes(n int64) string {
	if n < 1<<20 {
		return strconv.Itoa(int(max(n>>10, 1))) + " KB"
	}
	return strings.Replace(strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64), ".", tr(",", "."), 1) + " MB"
}
