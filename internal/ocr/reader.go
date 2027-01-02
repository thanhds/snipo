package ocr

import (
	"errors"
	"image"
	"io"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/lang"
)

const (
	idleFor = 2 * time.Minute // lâu không dùng thì tắt để trả lại RAM
	tooLong = time.Minute
)

var errSlow = lang.Err("đọc quá lâu nên đã dừng", "it took too long, so it was stopped")

// Reader nhờ một tiến trình phụ đọc chữ. WebView2 và Tesseract nằm trọn bên đó, nên chúng có treo, sập hay ngốn RAM thì phần chụp
// màn hình cũng không hề hấn gì.
type Reader struct {
	Command func() *exec.Cmd // lệnh mở tiến trình phụ; nó phải gọi Serve với stdin và stdout của mình

	mu   sync.Mutex
	cmd  *exec.Cmd // nil khi chưa mở
	job  windows.Handle
	in   io.WriteCloser
	out  io.Reader
	idle *time.Timer
}

// Warm mở sẵn tiến trình phụ, để nó nạp xong trong lúc người dùng còn đang chọn vùng.
func (r *Reader) Warm() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open()
}

// Read đọc chữ trong ảnh; rỗng là không thấy chữ nào. scale là tỉ lệ phóng của màn hình nơi chụp.
func (r *Reader) Read(g *image.Gray, scale float64) (text string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for range 2 { // tiến trình phụ có thể đã chết từ trước: mở lại và thử thêm một lần
		if err = r.open(); err != nil {
			return "", err
		}
		slow := time.AfterFunc(tooLong, func() { r.cmd.Process.Kill() })
		if err = writeShot(r.in, g, scale); err == nil {
			text, err = readReply(r.out)
		}
		if !slow.Stop() {
			err = errSlow
		}
		var said replyError
		if err == nil {
			return text, nil
		}
		r.close()
		if errors.As(err, &said) || err == errSlow {
			return "", err
		}
	}
	return "", lang.Err("không mở được bộ đọc chữ", "the text reader didn't start")
}

// Close tắt tiến trình phụ và mọi thứ nó đã mở.
func (r *Reader) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.close()
}

// open mở tiến trình phụ nếu chưa có, và lùi giờ tự tắt. Gọi khi giữ mu.
func (r *Reader) open() error {
	if r.idle != nil {
		r.idle.Stop()
	}
	r.idle = time.AfterFunc(idleFor, r.Close)
	if r.cmd != nil {
		return nil
	}
	c := r.Command()
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	if r.job, err = cage(c.Process.Pid); err != nil {
		c.Process.Kill()
		c.Wait()
		return err
	}
	r.cmd, r.in, r.out = c, in, out
	return nil
}

func (r *Reader) close() {
	if r.cmd == nil {
		return
	}
	windows.CloseHandle(r.job)
	r.in.Close()
	r.cmd.Wait()
	r.cmd = nil
}

// cage nhốt một tiến trình vào job: mọi tiến trình nó mở về sau cũng nằm trong đó, và đóng job là Windows kết thúc tất cả ngay lập
// tức. Snip có chết ngang thì Windows cũng tự đóng job. Không có nó thì WebView2 còn nằm lại nhiều giây sau khi bộ đọc đã thoát.
func cage(pid int) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var limit windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit)))
	if err == nil {
		var p windows.Handle
		if p, err = windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
			err = windows.AssignProcessToJobObject(job, p)
			windows.CloseHandle(p)
		}
	}
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}
