//go:build windows

package protocol

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestWindowsJobObjectStructSize(t *testing.T) {
	if runtime.GOARCH == "amd64" {
		if got := unsafe.Sizeof(jobObjectExtendedLimitInfo{}); got != 144 {
			t.Fatalf("expected JOBOBJECT_EXTENDED_LIMIT_INFORMATION size 144 on amd64, got %d", got)
		}
	}
}
