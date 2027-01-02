package ocr

// Phần WebView2 tối thiểu: một trang không có cửa sổ, mọi file lấy từ trong exe, nói chuyện bằng chuỗi. Gọi thẳng COM nên không
// cần thêm thư viện hay WebView2Loader.dll; cách tìm và gọi DLL của WebView2 theo go-webview2 (giấy phép ISC).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"snip/internal/com"
	"snip/internal/lang"
)

const origin = "http://snip.localhost" // tên tuỳ ý; mọi yêu cầu đều bị chặn lại ở đây nên không có gì ra tới mạng

type page struct {
	file      func(path string) (body []byte, mime string) // nội dung ở một đường dẫn, nil nếu không có
	message   func(string)                                 // trang gửi tới
	failed    func(error)                                  // không mở được, hoặc đã sập
	env, view uintptr
}

// listener là đối tượng COM nhận lời gọi lại. Mọi giao diện nhận sự kiện của WebView2 đều có đúng một hàm riêng với hai tham số,
// nên một kiểu này dùng được cho tất cả.
type listener struct {
	vtbl *[4]uintptr
	do   func(a, b uintptr)
}

var (
	listeners []*listener // giữ cho bộ dọn rác của Go không thu hồi

	// Những giao diện mà listener đóng vai: IUnknown, tạo xong môi trường, tạo xong trang, tin nhắn, yêu cầu file, trang sập.
	roles = []string{"{00000000-0000-0000-C000-000000000046}", "{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}", "{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}",
		"{57213F19-00E6-49FA-8E07-898EA01ECBD2}", "{AB00B74C-15F1-4646-80E8-E76341D25D71}", "{79E0AEA4-990B-42D9-AA1D-0FCC2E5BC7F1}"}

	listenerVtbl = [4]uintptr{
		windows.NewCallback(func(this uintptr, id *windows.GUID, out *uintptr) uintptr {
			for _, r := range roles {
				if strings.EqualFold(id.String(), r) {
					*out = this
					return 0
				}
			}
			*out = 0
			return 0x80004002 // E_NOINTERFACE
		}),
		windows.NewCallback(func(uintptr) uintptr { return 1 }), // sống tới khi tiến trình thoát nên không cần đếm
		windows.NewCallback(func(uintptr) uintptr { return 1 }),
		windows.NewCallback(func(l *listener, a, b uintptr) uintptr { l.do(a, b); return 0 }),
	}
)

func listen(do func(a, b uintptr)) *listener {
	l := &listener{&listenerVtbl, do}
	listeners = append(listeners, l)
	return l
}

// done là listener cho việc chạy nền: tham số đầu là mã lỗi, tham số sau là đối tượng vừa tạo.
func (p *page) done(next func(obj uintptr) error) *listener {
	return listen(func(hr, obj uintptr) {
		err := com.Check(hr)
		if err == nil {
			err = next(obj)
		}
		if err != nil {
			p.failed(fmt.Errorf("WebView2: %w", err))
		}
	})
}

// open mở trang /index.html. Phải gọi trên luồng đã khởi tạo COM kiểu STA và có vòng lặp thông điệp.
func (p *page) open(dataDir string) error {
	path, err := runtimeDLL()
	if err != nil {
		return err
	}
	dll, err := windows.LoadDLL(path)
	if err != nil {
		return err
	}
	create, err := dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err != nil {
		return err
	}
	hr, _, _ := create.Call(1, 0, uintptr(unsafe.Pointer(com.Text(dataDir))), 0, uintptr(unsafe.Pointer(p.done(func(env uintptr) error {
		p.env = env
		com.Call(env, 1)
		return com.Call(env, 3 /*CreateCoreWebView2Controller*/, ^uintptr(2) /*HWND_MESSAGE*/, uintptr(unsafe.Pointer(p.done(p.start))))
	}))))
	if err := com.Check(hr); err != nil {
		return fmt.Errorf("WebView2: %w", err)
	}
	return nil
}

func (p *page) start(controller uintptr) error {
	com.Call(controller, 1)
	var token int64
	return errors.Join(
		com.Call(controller, 25 /*get_CoreWebView2*/, uintptr(unsafe.Pointer(&p.view))),
		com.Call(p.view, 34 /*add_WebMessageReceived*/, uintptr(unsafe.Pointer(listen(func(_, args uintptr) {
			var s *uint16
			if com.Call(args, 5 /*TryGetWebMessageAsString*/, uintptr(unsafe.Pointer(&s))) == nil {
				defer windows.CoTaskMemFree(unsafe.Pointer(s))
				p.message(windows.UTF16PtrToString(s))
			}
		}))), uintptr(unsafe.Pointer(&token))),
		com.Call(p.view, 25 /*add_ProcessFailed*/, uintptr(unsafe.Pointer(listen(func(_, _ uintptr) { p.failed(lang.Err("bộ đọc chữ bị sập", "the text reader crashed")) }))), uintptr(unsafe.Pointer(&token))),
		com.Call(p.view, 57 /*AddWebResourceRequestedFilter*/, uintptr(unsafe.Pointer(com.Text("*"))), 0),
		com.Call(p.view, 55 /*add_WebResourceRequested*/, uintptr(unsafe.Pointer(listen(func(_, args uintptr) { p.answer(args) }))), uintptr(unsafe.Pointer(&token))),
		com.Call(p.view, 5 /*Navigate*/, uintptr(unsafe.Pointer(com.Text(origin+"/index.html")))),
	)
}

// answer trả file cho một yêu cầu của trang. Thứ gì không có trong exe thì trả 404, kể cả địa chỉ ngoài mạng.
func (p *page) answer(args uintptr) {
	var request, response uintptr
	var uri *uint16
	if com.Call(args, 3 /*get_Request*/, uintptr(unsafe.Pointer(&request))) != nil {
		return
	}
	defer com.Free(request)
	if com.Call(request, 3 /*get_Uri*/, uintptr(unsafe.Pointer(&uri))) != nil {
		return
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(uri))
	var body []byte
	mime, status, reason := "text/plain", uintptr(404), "Not Found"
	if path, ok := strings.CutPrefix(windows.UTF16PtrToString(uri), origin); ok {
		path, _, _ = strings.Cut(path, "?")
		if body, mime = p.file(path); body != nil {
			status, reason = 200, "OK"
		}
	}
	if len(body) == 0 {
		body = []byte{' '}
	}
	stream, _, _ := windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream").Call(uintptr(unsafe.Pointer(&body[0])), uintptr(len(body)))
	if stream == 0 {
		return
	}
	defer com.Free(stream)
	if com.Call(p.env, 4 /*CreateWebResourceResponse*/, stream, status, uintptr(unsafe.Pointer(com.Text(reason))), uintptr(unsafe.Pointer(com.Text("Content-Type: "+mime+"\r\nCache-Control: no-store"))), uintptr(unsafe.Pointer(&response))) == nil {
		com.Call(args, 5 /*put_Response*/, response)
		com.Free(response)
	}
}

func (p *page) send(s string) {
	com.Call(p.view, 33 /*PostWebMessageAsString*/, uintptr(unsafe.Pointer(com.Text(s))))
}

// runtimeDLL tìm WebView2 Runtime cài trong máy; Windows 11 có sẵn.
func runtimeDLL() (string, error) {
	for _, root := range [...]registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root, `Software\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err != nil {
			continue
		}
		dir, _, _ := k.GetStringValue("EBWebView")
		k.Close()
		path := filepath.Join(dir, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
		if _, err := os.Stat(path); dir != "" && err == nil {
			return path, nil
		}
	}
	return "", lang.Err("máy chưa có WebView2 Runtime", "WebView2 Runtime isn't installed")
}
