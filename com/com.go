// Package com gọi đối tượng COM của Windows bằng số thứ tự hàm, không cần cgo hay thư viện ngoài.
package com

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Release là số thứ tự hàm Release của mọi đối tượng COM; 0 là QueryInterface, 1 là AddRef.
const Release = 2

// Ptr đổi uintptr do Windows trả về sang con trỏ mà go vet không kêu.
func Ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// Call gọi hàm thứ n trong bảng hàm của obj.
//
//go:uintptrescapes
func Call(obj uintptr, n uintptr, args ...uintptr) error {
	fn := *(*uintptr)(Ptr(*(*uintptr)(Ptr(obj)) + n*8))
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return Check(hr)
}

// Error là mã lỗi HRESULT.
type Error uint32

func (e Error) Error() string { return fmt.Sprintf("%v (%#x)", syscall.Errno(e), uint32(e)) }

// Unwrap để errors.Is nhận ra lỗi quen thuộc của Windows như file đã có, bị từ chối, đĩa đầy.
func (e Error) Unwrap() error {
	if e>>16 == 0x8007 {
		return syscall.Errno(e & 0xFFFF)
	}
	return nil
}

// Check đổi HRESULT thành error; mã thành công thì trả nil.
func Check(hr uintptr) error {
	if int32(hr) >= 0 {
		return nil
	}
	return Error(uint32(hr))
}

// Free trả đối tượng lại cho Windows; obj rỗng thì thôi.
func Free(obj uintptr) {
	if obj != 0 {
		Call(obj, Release)
	}
}

// Text đổi s sang chuỗi UTF-16. Chỉ đổi sang uintptr ngay trong lời gọi Windows, đổi sớm hơn thì chuỗi có thể bị dọn mất trước khi
// Windows kịp đọc. ID cũng vậy.
func Text(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

// ID đọc một GUID viết dạng "{...}".
func ID(s string) *windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return &g
}
