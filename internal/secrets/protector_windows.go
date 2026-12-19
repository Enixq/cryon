package secrets

import (
	"encoding/base64"
	"golang.org/x/sys/windows"
	"unsafe"
)

type dpapi struct{}

func platformProtector() Protector { return dpapi{} }
func blob(b []byte) *windows.DataBlob {
	v := &windows.DataBlob{Size: uint32(len(b))}
	if len(b) > 0 {
		v.Data = &b[0]
	}
	return v
}
func transform(scope string, in []byte, seal bool) ([]byte, error) {
	var out windows.DataBlob
	var err error
	entropy := blob([]byte(scope))
	if seal {
		err = windows.CryptProtectData(blob(in), nil, entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(blob(in), nil, entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func (dpapi) Seal(scope, plain string) (string, error) {
	v, err := transform(scope, []byte(plain), true)
	return base64.StdEncoding.EncodeToString(v), err
}
func (dpapi) Open(scope, sealed string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	v, err := transform(scope, b, false)
	return string(v), err
}
