// Package video ghi và đọc video H.264 bằng Media Foundation có sẵn trong Windows, gọi thẳng COM.
package video

import (
	"errors"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/com"
	"snip/internal/lang"
)

var (
	mfplat      = windows.NewLazySystemDLL("mfplat.dll")
	mfreadwrite = windows.NewLazySystemDLL("mfreadwrite.dll")

	startup sync.Once
	missing error
)

// Session chạy f trên một luồng đã sẵn sàng cho Media Foundation. Mọi thứ trong gói này phải được gọi bên trong nó.
func Session(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED) == nil {
		defer windows.CoUninitialize()
	}
	startup.Do(func() {
		if errors.Join(mfplat.Load(), mfreadwrite.Load()) != nil {
			missing = lang.Err("Windows trên máy này thiếu Media Foundation", "Media Foundation is missing on this PC")
			return
		}
		missing = plat("MFStartup", 0x20070, 0)
	})
	f()
}

//go:uintptrescapes
func plat(name string, a ...uintptr) error {
	hr, _, _ := mfplat.NewProc(name).Call(a...)
	return com.Check(hr)
}

// media là GUID của một loại dữ liệu, ghép từ mã bốn chữ hoặc số.
func media(code uint32) *windows.GUID {
	return &windows.GUID{Data1: code, Data3: 0x10, Data4: [8]byte{0x80, 0, 0, 0xAA, 0, 0x38, 0x9B, 0x71}}
}

// Mã bốn chữ của các loại dữ liệu.
const (
	typeVideo  = 0x73646976 // vids
	formatH264 = 0x34363248
	formatRGB  = 22 // mỗi điểm 0x00RRGGBB, đúng kiểu của draw.Image
)

var (
	keyMajor      = com.ID("{48EBA18E-F8C9-4687-BF11-0A74C9F96A8F}")
	keySubtype    = com.ID("{F7E34C9A-42E8-4714-B74B-CB29D72C35E5}")
	keyBitrate    = com.ID("{20332624-FB0D-4D9E-BD0D-CBF6786C102E}")
	keyInterlace  = com.ID("{E2724BB8-E676-4806-B4B2-A8D6EFB44CCD}")
	keyFrameSize  = com.ID("{1652C33D-D6B2-4012-B834-72030849A37D}")
	keyFrameRate  = com.ID("{C459A2E8-3D2C-4E44-B132-FEE5156C7BB0}")
	keyAspect     = com.ID("{C6376A1E-8D0A-4027-BE45-6D9A0AD39BB6}")
	keyStride     = com.ID("{644B4E48-1E02-4516-B0EB-C01CA9D49AC6}")
	keyProfile    = com.ID("{AD76A80B-2D5C-4E0B-B375-64E520137036}")
	keyContainer  = com.ID("{150FF23F-4ABC-478B-AC4F-E1916FBA1CCA}")
	keyHardware   = com.ID("{A634A91C-822B-41B9-A494-4DE4643612B0}")
	keyProcessing = com.ID("{FB394F3D-CCF1-42EE-BBB3-F9B845D5681D}")
	keyDuration   = com.ID("{6C990D33-BB8E-477A-8598-0D5D96FCD88A}")

	keyMatrix    = com.ID("{3E23D450-2C75-4D25-A00E-B91670D12327}")
	keyPrimaries = com.ID("{DBFBE4D7-0740-4EE0-8192-850AB0E21935}")
	keyTransfer  = com.ID("{5FB0FCE9-BE5C-4935-A811-EC838F8EED93}")
	keyRange     = com.ID("{C21B8EE5-B956-4071-8DAF-325EDF5CAB11}")

	tuneMode     = com.ID("{1C0608E9-370C-4710-8A58-CB6181C42423}")
	tuneQuality  = com.ID("{FCBF57A3-7EA5-4B0C-9644-69B40C39C391}")
	tuneKeyEvery = com.ID("{95F31B26-95A4-41AA-9303-246A7FC6EEF1}")
	tuneBFrames  = com.ID("{8D390AAC-DC5C-4200-B57F-814D04BABAB2}")

	fragmented = com.ID("{9BA876F1-419F-4B77-A1E0-35959D9D4004}") // MP4 ghi từng khúc: đứt giữa chừng vẫn đọc được phần đã ghi
	whole      = com.ID("{DC6CD05D-B9D0-40EF-BD35-FA622C1AB28A}") // MP4 thường
)

// attributes là một bảng thuộc tính của Media Foundation.
type attributes uintptr

func (a attributes) number(key *windows.GUID, v uint32) error {
	return com.Call(uintptr(a), 21, uintptr(unsafe.Pointer(key)), uintptr(v))
}

// pair ghi hai số 32 bit vào một mục, như cỡ khung hình hay phân số.
func (a attributes) pair(key *windows.GUID, high, low int) error {
	return com.Call(uintptr(a), 22, uintptr(unsafe.Pointer(key)), uintptr(high)<<32|uintptr(uint32(low)))
}

func (a attributes) id(key, v *windows.GUID) error {
	return com.Call(uintptr(a), 24, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(v)))
}

func newAttributes() (a attributes, err error) {
	err = plat("MFCreateAttributes", uintptr(unsafe.Pointer(&a)), 4)
	return
}

func newType(format uint32) (a attributes, err error) {
	if err = plat("MFCreateMediaType", uintptr(unsafe.Pointer(&a))); err == nil {
		err = errors.Join(a.id(keyMajor, media(typeVideo)), a.id(keySubtype, media(format)))
	}
	return
}

// Media Foundation tính giờ theo đơn vị 100 nano giây.
func ticks(d time.Duration) uintptr { return uintptr(d / 100) }
