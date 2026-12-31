package video

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"snip/internal/draw"
)

const fps = 30

// scene là khung hình thứ n: nền phẳng, một ô đỏ chạy ngang, và một ô có độ sáng cho biết n.
func scene(w, h, n int) *draw.Image {
	m := draw.New(w, h)
	all := m.Bounds()
	m.Fill(all, 0, 0x204060, 1, all)
	box := all
	box.Min.X, box.Min.Y = n*4%(w-40), h/2
	box.Max = box.Min
	box.Max.X, box.Max.Y = box.Max.X+40, box.Max.Y+40
	m.Fill(box, 0, 0xE03030, 1, all)
	g := uint32(n * 5 % 256)
	corner := all
	corner.Max.X, corner.Max.Y = 48, 48
	m.Fill(corner, 0, g<<16|g<<8|g, 1, all)
	return m
}

// film ghi n khung hình cách nhau step ra file mới.
func film(t *testing.T, w, h, n int, step time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.mp4")
	v, err := Create(path, w, h, fps)
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if err := v.Add(scene(w, h, i).Pix, time.Duration(i)*step); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := v.Close(time.Duration(n) * step); err != nil {
		t.Fatal(err)
	}
	return path
}

type shot struct {
	at time.Duration
	m  *draw.Image
}

// play đọc lại mọi khung hình.
func play(t *testing.T, path string) (r *Reader, out []shot) {
	t.Helper()
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for {
		m, at, err := r.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, shot{at, m})
	}
}

// off là độ lệch màu trung bình mỗi kênh giữa hai ảnh cùng cỡ.
func off(a, b *draw.Image) float64 {
	sum := 0
	for i, p := range a.Pix {
		for s := 0; s < 24; s += 8 {
			d := int(p>>s&255) - int(b.Pix[i]>>s&255)
			sum += max(d, -d)
		}
	}
	return float64(sum) / float64(len(a.Pix)*3)
}

func TestRoundTrip(t *testing.T) {
	Session(func() {
		for _, size := range [][2]int{{640, 360}, {1484, 908}, {64, 64}} { // cỡ nhỏ thì bộ mã hoá của card hình thường từ chối
			const n = 45
			path := film(t, size[0], size[1], n, time.Second/fps)
			r, got := play(t, path)
			if r.W != size[0] || r.H != size[1] {
				t.Errorf("%v: đọc lại ra cỡ %dx%d", size, r.W, r.H)
				continue
			}
			if len(got) != n {
				t.Errorf("%v: ghi %d khung, đọc lại được %d", size, n, len(got))
				continue
			}
			for i, s := range got {
				if d := s.at - time.Duration(i)*time.Second/fps; d < -2*time.Millisecond || d > 2*time.Millisecond {
					t.Errorf("%v: khung %d ở giây %v", size, i, s.at)
					break
				}
				if d := off(s.m, scene(size[0], size[1], i)); d > 6 {
					t.Errorf("%v: khung %d lệch màu trung bình %.1f mức", size, i, d)
					break
				}
			}
			if d := r.Length - n*time.Second/fps; d < -50*time.Millisecond || d > 50*time.Millisecond {
				t.Errorf("%v: dài %v", size, r.Length)
			}
		}
	})
}

// Màn hình đứng yên thì không ghi khung nào mới: lúc đọc lại các khung vẫn phải đúng giờ, và khung cuối đứng tới hết phim.
func TestUnevenFrames(t *testing.T) {
	Session(func() {
		path := filepath.Join(t.TempDir(), "a.mp4")
		v, err := Create(path, 320, 240, fps)
		if err != nil {
			t.Fatal(err)
		}
		times := []time.Duration{0, 40 * time.Millisecond, 2 * time.Second, 2100 * time.Millisecond}
		for i, at := range times {
			if err := v.Add(scene(320, 240, i*10).Pix, at); err != nil {
				t.Fatal(err)
			}
		}
		if err := v.Close(4 * time.Second); err != nil {
			t.Fatal(err)
		}
		r, got := play(t, path)
		if len(got) != len(times) {
			t.Fatalf("ghi %d khung, đọc lại được %d", len(times), len(got))
		}
		for i, at := range times {
			if d := got[i].at - at; d < -2*time.Millisecond || d > 2*time.Millisecond {
				t.Errorf("khung %d ở giây %v, muốn %v", i, got[i].at, at)
			}
		}
		if d := r.Length - 4*time.Second; d < -50*time.Millisecond || d > 50*time.Millisecond {
			t.Errorf("dài %v, muốn 4s", r.Length)
		}
	})
}

func TestErrors(t *testing.T) {
	Session(func() {
		if _, err := Create(filepath.Join(t.TempDir(), "không có thư mục này", "a.mp4"), 320, 240, fps); err == nil {
			t.Error("ghi vào thư mục không có mà không báo lỗi")
		}
		junk := filepath.Join(t.TempDir(), "b.mp4")
		os.WriteFile(junk, []byte("không phải video"), 0o600)
		if _, err := Open(junk); err == nil {
			t.Error("mở file rác mà không báo lỗi")
		}
	})
}

// Bản quay xong được đóng gói lại thành MP4 thường, không mã hoá lại: đúng từng khung, đúng giờ.
func TestRepack(t *testing.T) {
	Session(func() {
		const n = 40
		src, dst := film(t, 640, 360, n, time.Second/fps), filepath.Join(t.TempDir(), "xong.mp4")
		if err := Repack(src, dst); err != nil {
			t.Fatal(err)
		}
		_, before := play(t, src)
		r, after := play(t, dst)
		if len(after) != n || len(before) != n {
			t.Fatalf("trước %d khung, sau %d khung, muốn %d", len(before), len(after), n)
		}
		for i := range after {
			if off(before[i].m, after[i].m) > 0 {
				t.Fatalf("khung %d đổi khác sau khi đóng gói lại", i)
			}
			if d := after[i].at - before[i].at; d < -time.Millisecond || d > time.Millisecond {
				t.Fatalf("khung %d lệch giờ %v", i, d)
			}
		}
		if d := r.Length - n*time.Second/fps; d < -50*time.Millisecond || d > 50*time.Millisecond {
			t.Errorf("dài %v", r.Length)
		}
		b, _ := os.ReadFile(dst)
		if bytes.Contains(b, []byte("moof")) {
			t.Error("vẫn còn là file rời khúc")
		}
		if err := Repack(src, dst); !errors.Is(err, fs.ErrExist) {
			t.Errorf("file đích đã có mà báo %v", err)
		}
		if now, _ := os.ReadFile(dst); !bytes.Equal(now, b) {
			t.Error("file đích có sẵn bị đụng tới")
		}
	})
}

// Tiến trình đang quay bị giết ngang: phần đã ghi vẫn cứu được, chỉ mất vài giây cuối.
func TestSurvivesKill(t *testing.T) {
	const n = 20 * fps
	if path := os.Getenv("VIDEO_TEST_VICTIM"); path != "" {
		Session(func() {
			v, err := Create(path, 640, 360, fps)
			if err != nil {
				t.Fatal(err)
			}
			for i := range n {
				v.Add(scene(640, 360, i).Pix, time.Duration(i)*time.Second/fps)
			}
			time.Sleep(time.Second) // cho Windows ghi xong những gì đã nhận
			p, _ := os.FindProcess(os.Getpid())
			p.Kill()
			select {}
		})
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "dở.mp4")
	cmd := exec.Command(os.Args[0], "-test.run=^TestSurvivesKill$")
	cmd.Env = append(os.Environ(), "VIDEO_TEST_VICTIM="+path)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("tiến trình phụ đáng lẽ phải chết ngang\n%s", out)
	}
	Session(func() {
		saved := filepath.Join(dir, "cứu.mp4")
		if err := Repack(path, saved); err != nil {
			t.Fatal(err)
		}
		_, got := play(t, saved)
		if least := n - int(keyEvery/time.Second+1)*fps; len(got) < least {
			t.Errorf("quay %d khung rồi chết, cứu được %d, muốn ít nhất %d", n, len(got), least)
		}
		for i, s := range got {
			if d := off(s.m, scene(640, 360, i)); d > 6 {
				t.Fatalf("khung %d cứu được lệch màu %.1f mức", i, d)
			}
		}
		t.Logf("cứu được %d trên %d khung", len(got), n)
	})
}

// Thư mục cấm ghi (Defender chặn cũng trả đúng lỗi này): phải nhận ra là bị từ chối quyền, và bản quay còn nguyên.
func TestDenied(t *testing.T) {
	dir, src := t.TempDir(), filepath.Join(t.TempDir(), "a.mp4")
	acl := func(args ...string) {
		if out, err := exec.Command("icacls", append([]string{dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("icacls: %v %s", err, out)
		}
	}
	acl("/deny", "*S-1-1-0:(WD)")
	t.Cleanup(func() { acl("/remove:d", "*S-1-1-0") })
	Session(func() {
		v, err := Create(src, 320, 240, fps)
		if err != nil {
			t.Fatal(err)
		}
		v.Add(scene(320, 240, 1).Pix, 0)
		v.Close(time.Second)
		if err := Repack(src, filepath.Join(dir, "b.mp4")); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("lỗi trả về là %v", err)
		}
		if _, err := os.Stat(src); err != nil {
			t.Error("bị chặn mà mất luôn bản quay: ", err)
		}
	})
}

// Bị tắt ngang trước khi kịp quay khung nào: phải nhận ra là không có gì để cứu, và không để lại file.
func TestEmpty(t *testing.T) {
	Session(func() {
		dir := t.TempDir()
		blank, broken := filepath.Join(dir, "0 byte.mp4"), filepath.Join(dir, "đứt giữa khung đầu.mp4")
		os.WriteFile(blank, nil, 0o600)
		v, err := Create(broken, 320, 240, fps)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 10 {
			v.Add(scene(320, 240, i).Pix, time.Duration(i)*time.Second/fps)
		}
		v.Close(10 * time.Second / fps)
		b, _ := os.ReadFile(broken)
		if !bytes.Contains(b, []byte("moof")) {
			t.Fatal("bản quay không được ghi theo từng khúc")
		}
		os.WriteFile(broken, b[:bytes.Index(b, []byte("mdat"))+40], 0o600)
		for _, src := range []string{blank, broken} {
			dst := filepath.Join(dir, "ra.mp4")
			if err := Repack(src, dst); err != ErrEmpty {
				t.Errorf("%s: %v", filepath.Base(src), err)
			}
			if _, err := os.Stat(dst); err == nil {
				t.Errorf("%s: không có gì mà vẫn ra file", filepath.Base(src))
			}
		}
	})
}

// Không có gì đổi thì đưa nil: khung trước được lặp lại, không phải so hay chép gì.
func TestHold(t *testing.T) {
	Session(func() {
		path := filepath.Join(t.TempDir(), "a.mp4")
		v, err := Create(path, 320, 240, fps)
		if err != nil {
			t.Fatal(err)
		}
		still := scene(320, 240, 7)
		for i := range 20 {
			pix := still.Pix
			if i > 0 && i < 12 {
				pix = nil
			}
			if i >= 12 {
				pix = scene(320, 240, i*3).Pix
			}
			if i == 19 { // chỉ khác khung trước ở đúng một hàng lẻ
				pix = scene(320, 240, 18*3).Pix
				for x := range 320 {
					pix[201*320+x] ^= 0xFFFFFF
				}
			}
			if err := v.Add(pix, time.Duration(i)*time.Second/fps); err != nil {
				t.Fatal(i, err)
			}
		}
		if err := v.Close(20 * time.Second / fps); err != nil {
			t.Fatal(err)
		}
		_, got := play(t, path)
		if len(got) != 20 {
			t.Fatalf("%d khung", len(got))
		}
		for i, s := range got {
			want := still
			if i >= 12 {
				want = scene(320, 240, min(i, 18)*3)
			}
			if i == 19 {
				if d := int(s.m.Pix[201*320+160]>>8&255) - int(want.Pix[201*320+160]>>8&255); d < 60 && d > -60 {
					t.Error("một hàng lẻ đổi màu mà video không đổi")
				}
			}
			if d := off(s.m, want); d > 6 {
				t.Errorf("khung %d lệch màu %.1f mức", i, d)
			}
		}
	})
}
