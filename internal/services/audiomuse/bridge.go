//go:build !windows

package audiomuse

import "context"

type LocalBridgeInfo struct {
	URL      string
	Username string
	Password string
}

func LocalBridgeAvailable() bool {
	return false
}

func EnsureLocalBridge(context.Context, string) (LocalBridgeInfo, error) {
	return LocalBridgeInfo{}, nil
}
