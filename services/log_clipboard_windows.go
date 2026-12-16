//go:build windows

package services

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

var (
	logKernel32     = windows.NewLazySystemDLL("kernel32.dll")
	logGlobalAlloc  = logKernel32.NewProc("GlobalAlloc")
	logGlobalLock   = logKernel32.NewProc("GlobalLock")
	logGlobalUnlock = logKernel32.NewProc("GlobalUnlock")
	logGlobalFree   = logKernel32.NewProc("GlobalFree")
	logMoveMemory   = logKernel32.NewProc("RtlMoveMemory")
)

// newFileDrop returns an unlocked, movable HGLOBAL for CF_HDROP. Build it
// before opening the clipboard so invalid paths cannot erase existing data.
func newFileDrop(paths []string) (w32.HGLOBAL, error) {
	if len(paths) == 0 {
		return 0, errors.New("没有可以复制的文件")
	}
	// DROPFILES is 20 bytes on both Win32 and Win64. pFiles is a byte
	// offset, fWide is TRUE, and the UTF-16 list ends with a second NUL.
	data := []uint16{0: 20, 8: 1, 9: 0}
	for _, path := range paths {
		name, err := windows.UTF16FromString(path)
		if err != nil || !filepath.IsAbs(path) {
			return 0, errors.New("文件路径无效")
		}
		data = append(data, name...)
	}
	data = append(data, 0)

	size := uintptr(len(data)) * unsafe.Sizeof(data[0])
	h, _, err := logGlobalAlloc.Call(w32.GMEM_MOVEABLE, size)
	if h == 0 {
		return 0, fmt.Errorf("分配剪贴板内存失败：%w", err)
	}
	dst, _, err := logGlobalLock.Call(h)
	if dst == 0 {
		logGlobalFree.Call(h)
		return 0, fmt.Errorf("锁定剪贴板内存失败：%w", err)
	}
	logMoveMemory.Call(dst, uintptr(unsafe.Pointer(&data[0])), size)
	// The final GlobalUnlock normally returns zero with ERROR_SUCCESS.
	if locked, _, err := logGlobalUnlock.Call(h); locked == 0 && err != windows.ERROR_SUCCESS {
		logGlobalFree.Call(h)
		return 0, fmt.Errorf("解锁剪贴板内存失败：%w", err)
	}
	return h, nil
}

func openFileClipboard(owner w32.HWND) error {
	for attempt := 0; attempt < 10; attempt++ {
		if attempt > 0 {
			time.Sleep(25 * time.Millisecond)
		}
		if w32.OpenClipboard(owner) {
			return nil
		}
	}
	return errors.New("无法打开剪贴板，请稍后重试")
}

func copyFilesToClipboard(paths []string) error {
	drop, err := newFileDrop(paths)
	if err != nil {
		return err
	}
	defer func() {
		if drop != 0 {
			logGlobalFree.Call(drop)
		}
	}()

	// EmptyClipboard needs a non-null owner for SetClipboardData. Use an
	// invisible message-only window and keep its lifetime on this thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	owner := w32.CreateWindowEx(0, class, nil, 0, 0, 0, 0, 0, w32.HWND_MESSAGE, 0, 0, nil)
	if owner == 0 {
		return errors.New("无法创建剪贴板窗口")
	}
	defer w32.DestroyWindow(owner)
	if err := openFileClipboard(owner); err != nil {
		return err
	}
	defer w32.CloseClipboard()
	if !w32.EmptyClipboard() || w32.SetClipboardData(w32.CF_HDROP, drop) == 0 {
		return errors.New("无法将文件写入剪贴板")
	}
	drop = 0 // Windows now owns the memory, even after we close the clipboard.
	return nil
}
