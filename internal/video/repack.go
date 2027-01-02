package video

import (
	"errors"
	"os"
	"unsafe"

	"snip/internal/com"
	"snip/internal/lang"
)

// ErrEmpty: file không có khung hình nào đọc được.
var ErrEmpty = lang.Err("bản quay chưa có khung hình nào", "the recording has no frames")

// Repack chép video trong src sang một file MP4 thường ở dst mà không mã hoá lại. src có thể là bản quay bị đứt giữa chừng: đọc
// được tới đâu thì lấy tới đó. dst đã có sẵn thì báo lỗi fs.ErrExist chứ không ghi đè.
func Repack(src, dst string) (err error) {
	if missing != nil {
		return missing
	}
	if st, err := os.Stat(src); err != nil {
		return err
	} else if st.Size() == 0 { // bị tắt ngang trước khi kịp ghi khúc đầu tiên
		return ErrEmpty
	}
	var source, sink, kind, file uintptr
	defer func() { com.Free(kind); com.Free(sink); com.Free(file); com.Free(source) }()
	hr, _, _ := mfreadwrite.NewProc("MFCreateSourceReaderFromURL").Call(uintptr(unsafe.Pointer(com.Text(src))), 0, uintptr(unsafe.Pointer(&source)))
	if err := com.Check(hr); err != nil {
		return err
	}
	how, err := newAttributes()
	if err != nil {
		return err
	}
	defer com.Free(uintptr(how))
	err = errors.Join(how.id(keyContainer, whole),
		com.Call(source, 4 /*SetStreamSelection*/, everyStream, 0), com.Call(source, 4, firstVideo, 1),
		com.Call(source, 5 /*GetNativeMediaType*/, firstVideo, 0, uintptr(unsafe.Pointer(&kind))))
	if err != nil {
		return err
	}
	if err := plat("MFCreateFile", 2 /*để ghi*/, 1 /*có sẵn thì thôi*/, 0, uintptr(unsafe.Pointer(com.Text(dst))), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer func() {
		if err != nil { // file dở dang do chính mình vừa tạo: đóng rồi bỏ
			com.Free(sink)
			com.Free(file)
			sink, file = 0, 0
			os.Remove(dst)
		}
	}()
	hr, _, _ = mfreadwrite.NewProc("MFCreateSinkWriterFromURL").Call(0, file, uintptr(how), uintptr(unsafe.Pointer(&sink)))
	if err := com.Check(hr); err != nil {
		return err
	}
	var stream uint32
	if err := com.Call(sink, 3 /*AddStream*/, kind, uintptr(unsafe.Pointer(&stream))); err != nil {
		return err
	}
	if err := errors.Join(com.Call(sink, 4 /*SetInputMediaType*/, uintptr(stream), kind, 0), com.Call(sink, 5 /*BeginWriting*/)); err != nil {
		return err
	}
	for n := 0; ; {
		var index, flags uint32
		var when int64
		var sample uintptr
		err := com.Call(source, 9 /*ReadSample*/, firstVideo, 0, uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&when)), uintptr(unsafe.Pointer(&sample)))
		if err != nil || flags&(1|2) != 0 { // hết, hoặc tới chỗ đứt
			if n == 0 {
				return ErrEmpty
			}
			break
		}
		if sample == 0 {
			continue
		}
		err = com.Call(sink, 6 /*WriteSample*/, uintptr(stream), sample)
		com.Free(sample)
		if err != nil {
			return err
		}
		n++
	}
	return com.Call(sink, 11 /*Finalize*/)
}
