//go:build windows

package protocol

import (
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x00002000
	processSetQuota                        = 0x0100
	processTerminate                       = 0x0001
)

var (
	modKernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW        = modKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject = modKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJob      = modKernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject      = modKernel32.NewProc("TerminateJobObject")
)

type jobObjectBasicLimitInfo struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInfo struct {
	BasicLimitInformation jobObjectBasicLimitInfo
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

type processGuard struct {
	job syscall.Handle
	cmd *exec.Cmd
}

func prepareCmd(_ *exec.Cmd) {
	// No pre-start SysProcAttr needed when assigning to a Windows Job Object.
}

func attachProcessGuard(cmd *exec.Cmd) *processGuard {
	g := &processGuard{cmd: cmd}
	if cmd.Process == nil {
		return g
	}
	jobHandle, _, _ := procCreateJobObjectW.Call(0, 0)
	if jobHandle == 0 {
		return g
	}
	info := jobObjectExtendedLimitInfo{
		BasicLimitInformation: jobObjectBasicLimitInfo{
			LimitFlags: jobObjectLimitKillOnJobClose,
		},
	}
	ok, _, _ := procSetInformationJobObject.Call(
		jobHandle,
		uintptr(jobObjectExtendedLimitInformationClass),
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if ok == 0 {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return g
	}
	procHandle, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return g
	}
	defer func() { _ = syscall.CloseHandle(procHandle) }()

	assigned, _, _ := procAssignProcessToJob.Call(jobHandle, uintptr(procHandle))
	if assigned == 0 {
		_ = syscall.CloseHandle(syscall.Handle(jobHandle))
		return g
	}
	g.job = syscall.Handle(jobHandle)
	return g
}

func (g *processGuard) TerminateTree() {
	if g == nil {
		return
	}
	if g.job != 0 {
		_, _, _ = procTerminateJobObject.Call(uintptr(g.job), 1)
		return
	}
	if g.cmd != nil && g.cmd.Process != nil {
		_ = g.cmd.Process.Kill()
	}
}

func (g *processGuard) Close() {
	if g == nil || g.job == 0 {
		return
	}
	_ = syscall.CloseHandle(g.job)
	g.job = 0
}
