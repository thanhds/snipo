package video

import (
	"errors"
	"image"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/com"
	"snip/internal/lang"
)

// Screen theo dõi một phần màn hình bằng Desktop Duplication: Windows chỉ đưa hình khi có gì đó đổi, và card hình tự chép lấy, nên
// nhẹ hơn hẳn chụp lại từ đầu mỗi lần. Hình không có con trỏ chuột.
type Screen struct {
	area                             image.Rectangle // so với góc của màn hình chứa nó
	output, device, context, staging uintptr
	feed                             uintptr   // IDXGIOutputDuplication; 0 là đang mất, sẽ xin lại
	retry                            time.Time // lần xin lại tiếp theo
}

var (
	dxgi  = windows.NewLazySystemDLL("dxgi.dll")
	d3d11 = windows.NewLazySystemDLL("d3d11.dll")

	idFactory = com.ID("{770AAE78-F26F-4DBA-A829-253C83D1B387}")
	idOutput1 = com.ID("{00CDDEA8-939B-4B83-A340-A685226666CC}")
	idTexture = com.ID("{6F15AAF2-D208-4E89-9AB4-489535D34F9C}")

	errOffscreen = lang.Err("vùng cần quay không nằm trọn trong một màn hình", "the area isn't within one screen")
	errTurned    = lang.Err("màn hình đang xoay", "the screen is rotated")
)

const errNoChange = com.Error(0x887A0027) // DXGI_ERROR_WAIT_TIMEOUT

// Watch bắt đầu theo dõi vùng r của màn hình. r phải nằm trọn trong một màn hình.
func Watch(r image.Rectangle) (*Screen, error) {
	if err := errors.Join(dxgi.Load(), d3d11.Load()); err != nil {
		return nil, err
	}
	var factory uintptr
	hr, _, _ := dxgi.NewProc("CreateDXGIFactory1").Call(uintptr(unsafe.Pointer(idFactory)), uintptr(unsafe.Pointer(&factory)))
	if err := com.Check(hr); err != nil {
		return nil, err
	}
	defer com.Free(factory)
	for i := uintptr(0); ; i++ { // mỗi màn hình phải được chép bằng đúng card hình đang nuôi nó
		var adapter uintptr
		if com.Call(factory, 7 /*EnumAdapters*/, i, uintptr(unsafe.Pointer(&adapter))) != nil {
			return nil, errOffscreen
		}
		for j := uintptr(0); ; j++ {
			var output uintptr
			if com.Call(adapter, 7 /*EnumOutputs*/, j, uintptr(unsafe.Pointer(&output))) != nil {
				break
			}
			var desc struct {
				name               [32]uint16
				l, t, r, b         int32
				attached, rotation int32
				monitor            uintptr
			}
			com.Call(output, 7 /*GetDesc*/, uintptr(unsafe.Pointer(&desc)))
			if full := image.Rect(int(desc.l), int(desc.t), int(desc.r), int(desc.b)); !r.In(full) || r.Empty() {
				com.Free(output)
				continue
			} else if desc.rotation > 1 {
				com.Free(output)
				com.Free(adapter)
				return nil, errTurned
			} else {
				s := &Screen{area: r.Sub(full.Min), output: output}
				err := s.open(adapter)
				com.Free(adapter)
				if err != nil {
					s.Close()
					return nil, err
				}
				return s, nil
			}
		}
		com.Free(adapter)
	}
}

func (s *Screen) open(adapter uintptr) error {
	hr, _, _ := d3d11.NewProc("D3D11CreateDevice").Call(adapter, 0, 0, 0x20 /*BGRA*/, 0, 0, 7, uintptr(unsafe.Pointer(&s.device)), 0, uintptr(unsafe.Pointer(&s.context)))
	if err := com.Check(hr); err != nil {
		return err
	}
	desc := [11]uint32{uint32(s.area.Dx()), uint32(s.area.Dy()), 1, 1, 87 /*B8G8R8A8*/, 1, 0, 3 /*để RAM đọc*/, 0, 0x20000, 0}
	if err := com.Call(s.device, 5 /*CreateTexture2D*/, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&s.staging))); err != nil {
		return err
	}
	return s.connect()
}

// connect xin Windows đưa hình. Bị từ chối khi máy đang khoá hay đang hiện hộp hỏi quyền admin.
func (s *Screen) connect() error {
	var output uintptr
	if err := com.Call(s.output, 0, uintptr(unsafe.Pointer(idOutput1)), uintptr(unsafe.Pointer(&output))); err != nil {
		return err
	}
	defer com.Free(output)
	return com.Call(output, 22 /*DuplicateOutput*/, s.device, uintptr(unsafe.Pointer(&s.feed)))
}

// Next chép hình hiện tại của vùng vào pix. Không có gì đổi so với lần trước thì trả false và không đụng tới pix.
func (s *Screen) Next(pix []uint32) (changed bool, err error) {
	if s.feed == 0 { // máy vừa khoá, đổi độ phân giải, hay hiện hộp hỏi quyền admin: chờ tới khi được đưa hình lại
		if time.Now().Before(s.retry) {
			return false, nil
		}
		if s.retry = time.Now().Add(200 * time.Millisecond); s.connect() != nil {
			return false, nil
		}
	}
	var info struct {
		presented, mouse int64
		_                [8]uint32
	}
	var resource, texture uintptr
	if err := com.Call(s.feed, 8 /*AcquireNextFrame*/, 0, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&resource))); err == errNoChange {
		return false, nil
	} else if err != nil {
		com.Free(s.feed)
		s.feed = 0
		return false, nil
	}
	defer com.Call(s.feed, 14 /*ReleaseFrame*/)
	defer com.Free(resource)
	if info.presented == 0 { // chỉ có con trỏ chuột nhúc nhích
		return false, nil
	}
	if err := com.Call(resource, 0, uintptr(unsafe.Pointer(idTexture)), uintptr(unsafe.Pointer(&texture))); err != nil {
		return false, err
	}
	defer com.Free(texture)
	box := [6]uint32{uint32(s.area.Min.X), uint32(s.area.Min.Y), 0, uint32(s.area.Max.X), uint32(s.area.Max.Y), 1}
	com.Call(s.context, 46 /*CopySubresourceRegion*/, s.staging, 0, 0, 0, 0, texture, 0, uintptr(unsafe.Pointer(&box)))
	var view struct {
		data         uintptr
		pitch, depth uint32
	}
	if err := com.Call(s.context, 14 /*Map*/, s.staging, 0, 1 /*đọc*/, 0, uintptr(unsafe.Pointer(&view))); err != nil {
		return false, err
	}
	defer com.Call(s.context, 15 /*Unmap*/, s.staging, 0)
	w, wide := s.area.Dx(), int(view.pitch)/4
	src := unsafe.Slice((*uint32)(com.Ptr(view.data)), wide*s.area.Dy())
	for y := range s.area.Dy() {
		copy(pix[y*w:][:w], src[y*wide:])
	}
	return true, nil
}

func (s *Screen) Close() {
	for _, p := range [...]*uintptr{&s.feed, &s.staging, &s.context, &s.device, &s.output} {
		com.Free(*p)
		*p = 0
	}
}
