//go:build windows

package datadir

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"eucli-ctx/internal/exitcode"
)

const (
	lockfileExclusiveLock = 0x00000002
	lockTimeout           = 5 * time.Second
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

func (r Resolved) lockFilePath() string {
	return filepath.Join(r.Path, ".ectx.lock")
}

// WithWriteLock serializes read-modify-write operations across processes using an OS file lock.
func (r Resolved) WithWriteLock(fn func() error) error {
	if err := r.EnsureDir(); err != nil {
		return err
	}
	f, err := os.OpenFile(r.lockFilePath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法打开数据目录锁文件：%v", err), err)
	}
	defer func() { _ = f.Close() }()

	if err := lockExclusive(f.Fd(), lockTimeout); err != nil {
		return exitcode.ConflictErr("LOCK_TIMEOUT", fmt.Sprintf("获取数据目录写锁超时：%v", err))
	}
	defer func() { _ = unlockFile(f.Fd()) }()

	return fn()
}

func lockExclusive(fd uintptr, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	backoff := 5 * time.Millisecond
	for {
		var ov syscall.Overlapped
		r1, _, err := procLockFileEx.Call(
			fd,
			uintptr(lockfileExclusiveLock|0x00000001), // LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&ov)),
		)
		if r1 != 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		timer := time.NewTimer(backoff)
		<-timer.C
		if backoff < 40*time.Millisecond {
			backoff *= 2
		}
	}
}

func unlockFile(fd uintptr) error {
	var ov syscall.Overlapped
	r1, _, err := procUnlockFileEx.Call(fd, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r1 == 0 {
		return err
	}
	return nil
}
