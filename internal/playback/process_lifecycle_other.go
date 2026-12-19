//go:build !windows

package playback

import "os/exec"

type noopChildProcessGroup struct{}

func newChildProcessGroup() childProcessGroup { return noopChildProcessGroup{} }
func (noopChildProcessGroup) Attach(*exec.Cmd) error { return nil }
func (noopChildProcessGroup) Close()                 {}
