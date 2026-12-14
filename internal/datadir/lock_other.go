//go:build !windows

package datadir

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"eucli-ctx/internal/exitcode"
)

const lockTimeout = 5 * time.Second

func (r Resolved) lockFilePath() string {
	return filepath.Join(r.Path, ".ectx.lock")
}

// WithWriteLock serializes read-modify-write operations across processes using flock.
func (r Resolved) WithWriteLock(fn func() error) error {
	if err := r.EnsureDir(); err != nil {
		return err
	}
	f, err := os.OpenFile(r.lockFilePath(), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法打开数据目录锁文件：%v", err), err)
	}
	defer func() { _ = f.Close() }()

	deadline := time.Now().Add(lockTimeout)
	backoff := 5 * time.Millisecond
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return exitcode.ConflictErr("LOCK_TIMEOUT", fmt.Sprintf("获取数据目录写锁超时：%v", err))
		}
		timer := time.NewTimer(backoff)
		<-timer.C
		if backoff < 40*time.Millisecond {
			backoff *= 2
		}
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	return fn()
}
