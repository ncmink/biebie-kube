//go:build darwin || linux

package grant

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type instanceLock struct {
	file *os.File
}

// acquireInstanceLock acquires a non-blocking exclusive advisory lock on
// <dir>/instance.lock without following symlinks.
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

	fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return nil, false, errors.New("instance lock path is a symlink")
		}
		return nil, false, err
	}

	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, false, nil
		}
		return nil, false, err
	}

	return &instanceLock{file: os.NewFile(uintptr(fd), lockPath)}, true, nil
}

func (l *instanceLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}
