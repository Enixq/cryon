package playback

import "os/exec"

type childProcessGroup interface {
	Attach(*exec.Cmd) error
	Close()
}
