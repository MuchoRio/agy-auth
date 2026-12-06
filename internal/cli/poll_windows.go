//go:build windows

package cli

import (
	"errors"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procPeekNamedPipe = windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")

func waitForReadable(file *os.File, timeout time.Duration) (bool, error) {
	if file == nil {
		return false, nil
	}
	h := windows.Handle(file.Fd())
	fileType, err := windows.GetFileType(h)
	if err == nil && fileType == windows.FILE_TYPE_PIPE {
		return waitForPipeReadable(h, timeout)
	}
	if err == nil && fileType != windows.FILE_TYPE_CHAR {
		return true, nil
	}
	ms := uint32(timeout.Milliseconds())
	event, err := windows.WaitForSingleObject(h, ms)
	if err != nil {
		return false, err
	}
	return event == windows.WAIT_OBJECT_0, nil
}

func waitForPipeReadable(h windows.Handle, timeout time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		var avail uint32
		r1, _, callErr := procPeekNamedPipe.Call(
			uintptr(h),
			0,
			0,
			0,
			uintptr(unsafe.Pointer(&avail)),
			0,
		)
		if r1 == 0 {
			if errors.Is(callErr, windows.ERROR_BROKEN_PIPE) || errors.Is(callErr, windows.ERROR_PIPE_NOT_CONNECTED) {
				return true, nil
			}
			return false, callErr
		}
		if avail > 0 {
			return true, nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false, nil
		}
		step := 5 * time.Millisecond
		if remaining < step {
			step = remaining
		}
		time.Sleep(step)
	}
}
