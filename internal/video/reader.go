package video

import (
	"errors"
	"io"
	"time"
	"unsafe"

	"snip/internal/com"
	"snip/internal/draw"
)

// Reader đọc lần lượt các khung hình của một file video.
type Reader struct {
	W, H   int
	Length time.Duration
	source uintptr
	stride int
}

// Số hiệu luồng đặc biệt của IMFSourceReader.
const everyStream, firstVideo = 0xFFFFFFFE, 0xFFFFFFFC

func Open(path string) (*Reader, error) {
	if missing != nil {
		return nil, missing
	}
	how, err := newAttributes()
	if err != nil {
		return nil, err
	}
	defer com.Free(uintptr(how))
	r := &Reader{}
	want, err := newType(formatRGB)
	defer func() { com.Free(uintptr(want)) }()
	if err = errors.Join(err, how.number(keyProcessing, 1)); err != nil {
		return nil, err
	}
	hr, _, _ := mfreadwrite.NewProc("MFCreateSourceReaderFromURL").Call(uintptr(unsafe.Pointer(com.Text(path))), uintptr(how), uintptr(unsafe.Pointer(&r.source)))
	if err := com.Check(hr); err != nil {
		return nil, err
	}
	var got attributes
	err = errors.Join(
		com.Call(r.source, 4 /*SetStreamSelection*/, everyStream, 0),
		com.Call(r.source, 4, firstVideo, 1),
		com.Call(r.source, 7 /*SetCurrentMediaType*/, firstVideo, 0, uintptr(want)))
	if err == nil {
		err = com.Call(r.source, 6 /*GetCurrentMediaType*/, firstVideo, uintptr(unsafe.Pointer(&got)))
	}
	if err != nil {
		r.Close()
		return nil, err
	}
	defer com.Free(uintptr(got))
	var size uint64
	var stride int32
	com.Call(uintptr(got), 8 /*GetUINT64*/, uintptr(unsafe.Pointer(keyFrameSize)), uintptr(unsafe.Pointer(&size)))
	com.Call(uintptr(got), 7 /*GetUINT32*/, uintptr(unsafe.Pointer(keyStride)), uintptr(unsafe.Pointer(&stride)))
	r.W, r.H, r.stride = int(size>>32), int(uint32(size)), int(stride)
	if r.stride == 0 {
		r.stride = r.W * 4
	}
	var length struct {
		kind uint16
		_    [6]byte
		v, _ uint64
	}
	if com.Call(r.source, 12 /*GetPresentationAttribute*/, 0xFFFFFFFF, uintptr(unsafe.Pointer(keyDuration)), uintptr(unsafe.Pointer(&length))) == nil {
		r.Length = time.Duration(length.v) * 100
	}
	return r, nil
}

// Next trả khung hình tiếp theo và lúc nó bắt đầu hiện; hết thì trả io.EOF.
func (r *Reader) Next() (*draw.Image, time.Duration, error) {
	for {
		var index, flags uint32
		var when int64
		var sample, buffer, data uintptr
		if err := com.Call(r.source, 9 /*ReadSample*/, firstVideo, 0, uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&when)), uintptr(unsafe.Pointer(&sample))); err != nil {
			return nil, 0, err
		}
		if flags&2 != 0 {
			return nil, 0, io.EOF
		}
		if sample == 0 {
			continue
		}
		defer com.Free(sample)
		if err := com.Call(sample, 41 /*ConvertToContiguousBuffer*/, uintptr(unsafe.Pointer(&buffer))); err != nil {
			return nil, 0, err
		}
		defer com.Free(buffer)
		if err := com.Call(buffer, 3 /*Lock*/, uintptr(unsafe.Pointer(&data)), 0, 0); err != nil {
			return nil, 0, err
		}
		defer com.Call(buffer, 4 /*Unlock*/)
		m := draw.New(r.W, r.H)
		wide := max(r.stride, -r.stride) / 4
		src := unsafe.Slice((*uint32)(com.Ptr(data)), wide*r.H)
		for y := range r.H {
			from := y
			if r.stride < 0 { // hàng dưới cùng nằm trước
				from = r.H - 1 - y
			}
			copy(m.Pix[y*r.W:][:r.W], src[from*wide:])
		}
		return m, time.Duration(when) * 100, nil
	}
}

func (r *Reader) Close() {
	com.Free(r.source)
	r.source = 0
}
