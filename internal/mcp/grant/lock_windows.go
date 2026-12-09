//go:build windows

package grant

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

type instanceLock struct {
	file *os.File
}

// acquireInstanceLock acquires a non-blocking exclusive file lock on
// <dir>/instance.lock without following reparse points / symlinks.
func acquireInstanceLock(dir string) (*instanceLock, bool, error) {
	lockPath := filepath.Join(dir, "instance.lock")
	if info, err := os.Lstat(lockPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, false, errors.New("instance lock path is a symlink")
		}
		if !info.Mode().IsRegular() {
			return nil, false, errors.New("instance lock path is not a regular file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}

	pathPtr, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, false, err
	}
	handle, err := windows.CreateFile(
		pathPtr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, false, err
	}

	var ol windows.Overlapped
	if err := windows.LockFileEx(
		handle,
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	); err != nil {
		_ = windows.CloseHandle(handle)
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}

	return &instanceLock{file: os.NewFile(uintptr(handle), lockPath)}, true, nil
}

func (l *instanceLock) release() {
	if l == nil || l.file == nil {
		return
	}
	var ol windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, &ol)
	_ = l.file.Close()
	l.file = nil
}
