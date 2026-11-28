// Package secrets seals profile credentials with the operating system's key store.
package secrets

import (
	"fmt"
	"strings"
	"sync"
)

type Protector interface {
	Seal(scope, plain string) (string, error)
	Open(scope, sealed string) (string, error)
}

var mu sync.RWMutex
var provider Protector = platformProtector()

// Configure is called by the native host before starting the Go application.
func Configure(p Protector) { mu.Lock(); defer mu.Unlock(); provider = p }

const prefix = "sealed:v1:"

func Seal(scope, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	mu.RLock()
	defer mu.RUnlock()
	if provider == nil {
		return "", fmt.Errorf("OS credential protection unavailable")
	}
	v, err := provider.Seal(scope, plain)
	if err != nil {
		return "", err
	}
	return prefix + v, nil
}
func Open(scope, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, prefix) {
		return "", fmt.Errorf("unprotected credential requires migration")
	}
	mu.RLock()
	defer mu.RUnlock()
	if provider == nil {
		return "", fmt.Errorf("OS credential protection unavailable")
	}
	return provider.Open(scope, strings.TrimPrefix(value, prefix))
}
func Protected(v string) bool { return v == "" || strings.HasPrefix(v, prefix) }
