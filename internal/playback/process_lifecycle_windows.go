//go:build windows

package playback

import (
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsChildProcessGroup struct {
	handle windows.Handle
}

func newChildProcessGroup() childProcessGroup {
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		handle,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(handle)
		return nil
	}
	return &windowsChildProcessGroup{handle: handle}
}

func (g *windowsChildProcessGroup) Attach(cmd *exec.Cmd) error {
	if g == nil || g.handle == 0 || cmd == nil || cmd.Process == nil {
		return nil
	}
	process, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	return windows.AssignProcessToJobObject(g.handle, process)
}

func (g *windowsChildProcessGroup) Close() {
	if g == nil || g.handle == 0 {
		return
	}
	_ = windows.CloseHandle(g.handle)
	g.handle = 0
}
