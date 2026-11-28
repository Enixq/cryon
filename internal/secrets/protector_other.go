//go:build !windows

package secrets

// Android installs its Keystore-backed provider before startup. Fail closed otherwise.
func platformProtector() Protector { return nil }
