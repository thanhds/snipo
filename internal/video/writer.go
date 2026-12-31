package video

import (
	"errors"
	"os"
	"slices"
	"time"
	"unsafe"

	"snip/internal/com"
)

// Writer ghi các khung hình thành video H.264 trong file MP4.
type Writer struct {
	w, h    int
	sink    uintptr
	stream  uint32
	buffer  uintptr       // dữ liệu của khung vừa nhận
	pending uintptr       // khung đó, chưa ghi vì chưa biết nó đứng bao lâu
	at      time.Duration // lúc khung đó bắt đầu
	last    []uint32      // khung trước, để chỉ đổi màu những hàng khác đi
	yuv     []byte        // khung trước, đã đổi màu
}

// keyEvery là khoảng cách giữa hai khung đầy đủ. Dày quá thì màn hình đứng yên cũng tốn dung lượng, thưa quá thì app sập giữa chừng
// mất nhiều: file được ghi theo từng khúc, mỗi khúc bắt đầu bằng một khung đầy đủ.
const keyEvery = 5 * time.Second

// Create mở file mới cho video cỡ w x h (hai số chẵn), fps khung mỗi giây.
func Create(path string, w, h, fps int) (v *Writer, err error) {
	if missing != nil {
		return nil, missing
	}
	if Hardware {
		if v, err = create(path, w, h, fps, 1); err == nil {
			return
		}
	}
	return create(path, w, h, fps, 0)
}

// Hardware cho dùng bộ mã hoá của card hình: nhẹ hơn nhiều, nhưng có cỡ video nó từ chối, lúc đó thì dùng phần mềm. Test tắt đi để
// khỏi tranh card hình với người đang dùng máy.
var Hardware = true

// Warm nạp sẵn bộ mã hoá của card hình: lần mở đầu tiên trong một tiến trình mất gần nửa giây.
func Warm() {
	if !Hardware {
		return
	}
	f, err := os.CreateTemp("", "snip-*.mp4")
	if err != nil {
		return
	}
	f.Close()
	defer os.Remove(f.Name())
	if v, err := create(f.Name(), 640, 480, 30, 1); err == nil {
		v.drop()
	}
}

func create(path string, w, h, fps int, hardware uint32) (v *Writer, err error) {
	var in, out, how, tune attributes
	for _, a := range [...]*attributes{&how, &tune} {
		if *a, err = newAttributes(); err != nil {
			return
		}
		defer com.Free(uintptr(*a))
	}
	// Tự đổi màu sang NV12 rồi mới đưa vào: để Media Foundation đổi thì tốn hơn 20 ms CPU mỗi khung 1080p, và nó tự chèn thêm khung.
	for a, format := range map[*attributes]uint32{&in: 0x3231564E /*NV12*/, &out: formatH264} {
		if *a, err = newType(format); err != nil {
			return
		}
		defer com.Free(uintptr(*a))
		err = errors.Join(a.number(keyInterlace, 2 /*không xen kẽ*/), a.pair(keyFrameSize, w, h), a.pair(keyFrameRate, fps, 1), a.pair(keyAspect, 1, 1),
			a.number(keyMatrix, 1 /*BT.709*/), a.number(keyPrimaries, 2), a.number(keyTransfer, 5), a.number(keyRange, 2 /*16-235*/))
		if err != nil {
			return
		}
	}
	err = errors.Join(how.number(keyHardware, hardware), how.id(keyContainer, fragmented),
		out.number(keyBitrate, uint32(min(max(w*h*fps/10, 1_000_000), 12_000_000))), out.number(keyProfile, 100 /*High*/),
		tune.number(tuneMode, 3 /*theo chất lượng*/), tune.number(tuneQuality, 70), tune.number(tuneKeyEvery, uint32(int(keyEvery/time.Second)*fps)),
		tune.number(tuneBFrames, 0)) // khung B làm cả phim lệch đi vài khung
	if err != nil {
		return
	}
	v = &Writer{w: w, h: h, last: make([]uint32, w*h), yuv: make([]byte, w*h*3/2)}
	hr, _, _ := mfreadwrite.NewProc("MFCreateSinkWriterFromURL").Call(uintptr(unsafe.Pointer(com.Text(path))), 0, uintptr(how), uintptr(unsafe.Pointer(&v.sink)))
	if err = com.Check(hr); err != nil {
		return nil, err
	}
	for _, step := range [...]func() error{
		func() error {
			return com.Call(v.sink, 3 /*AddStream*/, uintptr(out), uintptr(unsafe.Pointer(&v.stream)))
		},
		func() error {
			return com.Call(v.sink, 4 /*SetInputMediaType*/, uintptr(v.stream), uintptr(in), uintptr(tune))
		},
		func() error { return com.Call(v.sink, 5 /*BeginWriting*/) },
	} {
		if err = step(); err != nil {
			v.drop()
			return nil, err
		}
	}
	v.convert(v.last) // yuv phải khớp với last ngay từ đầu
	return v, nil
}

func (v *Writer) drop() {
	com.Free(v.pending)
	com.Free(v.buffer)
	com.Free(v.sink)
	v.pending, v.buffer, v.sink = 0, 0, 0
}

// Add thêm một khung hình bắt đầu hiện lúc at và đứng tới khung sau. pix được chép lại nên người gọi dùng tiếp được ngay; nil nghĩa
// là y như khung trước.
func (v *Writer) Add(pix []uint32, at time.Duration) error {
	if err := v.flush(at); err != nil {
		return err
	}
	if pix != nil {
		if err := v.load(pix); err != nil {
			return err
		}
	}
	if err := plat("MFCreateSample", uintptr(unsafe.Pointer(&v.pending))); err != nil {
		return err
	}
	v.at = at
	return errors.Join(com.Call(v.pending, 42 /*AddBuffer*/, v.buffer), com.Call(v.pending, 36 /*SetSampleTime*/, ticks(at)))
}

// load đổi màu pix rồi đưa vào một vùng nhớ mới của Media Foundation: vùng cũ có thể còn đang được mã hoá.
func (v *Writer) load(pix []uint32) error {
	v.convert(pix)
	com.Free(v.buffer)
	v.buffer = 0
	var data uintptr
	size := uintptr(len(v.yuv))
	if err := plat("MFCreateMemoryBuffer", size, uintptr(unsafe.Pointer(&v.buffer))); err != nil {
		return err
	}
	if err := com.Call(v.buffer, 3 /*Lock*/, uintptr(unsafe.Pointer(&data)), 0, 0); err != nil {
		return err
	}
	copy(unsafe.Slice((*byte)(com.Ptr(data)), len(v.yuv)), v.yuv)
	com.Call(v.buffer, 4 /*Unlock*/)
	return com.Call(v.buffer, 6 /*SetCurrentLength*/, size)
}

// flush ghi khung đang chờ, cho nó đứng tới lúc until.
func (v *Writer) flush(until time.Duration) error {
	if v.pending == 0 {
		return nil
	}
	defer func() { com.Free(v.pending); v.pending = 0 }()
	com.Call(v.pending, 38 /*SetSampleDuration*/, ticks(max(until-v.at, time.Millisecond)))
	return com.Call(v.sink, 6 /*WriteSample*/, uintptr(v.stream), v.pending)
}

// Close ghi nốt và đóng file; video dài tới end.
func (v *Writer) Close(end time.Duration) error {
	err := errors.Join(v.flush(end), com.Call(v.sink, 11 /*Finalize*/))
	v.drop()
	return err
}

// convert đổi pix sang NV12 theo chuẩn BT.709 dải 16-235: một mặt phẳng độ sáng, rồi một mặt phẳng màu nhỏ bằng nửa mỗi chiều. Chỉ
// đụng tới những cặp hàng khác khung trước. Cả khung 1080p mất 7 ms; chia cho bốn luồng không quay được nhanh hơn mà tốn thêm CPU.
func (v *Writer) convert(pix []uint32) {
	w, first := v.w, &pix[0] == &v.last[0]
	for y := 0; y < v.h; y += 2 {
		now, old := pix[y*w:][:2*w], v.last[y*w:][:2*w]
		if !first && slices.Equal(now, old) {
			continue
		}
		copy(old, now)
		luma, chroma := v.yuv[y*w:][:2*w], v.yuv[v.h*w+y/2*w:][:w]
		for x, p := range now {
			luma[x] = byte((47*(p>>16&255) + 157*(p>>8&255) + 16*(p&255) + 4224) >> 8)
		}
		up, down := now[:w], now[w:]
		for x := 0; x < w; x += 2 {
			a, b, c, d := up[x], up[x+1], down[x], down[x+1]
			r := int(a>>16&255 + b>>16&255 + c>>16&255 + d>>16&255)
			g := int(a>>8&255 + b>>8&255 + c>>8&255 + d>>8&255)
			l := int(a&255 + b&255 + c&255 + d&255)
			chroma[x] = byte((-26*r - 86*g + 112*l + 131584) >> 10)
			chroma[x+1] = byte((112*r - 102*g - 10*l + 131584) >> 10)
		}
	}
}
