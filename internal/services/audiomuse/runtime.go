//go:build !windows

package audiomuse

import "context"

func LocalRuntimeAvailable() bool {
	return false
}

func EnsureLocalRuntime(context.Context, string) (bool, error) {
	return false, nil
}
