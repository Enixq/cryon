package cloud

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"fmt"
	"net/http"
)

const DefaultBaseURL = "https://cryon.pro-autovolt.ru:18443"
const IPBaseURL = "https://144.31.243.201:18443"
const DomainBaseURL = "https://cryon.pro-autovolt.ru:18443"

func IsProductionEndpoint(base string) bool { return base == DefaultBaseURL || base == IPBaseURL }

//go:embed production_ca.pem
var productionCA []byte

// Trust is scoped to the built-in endpoint and never disables hostname checks.
func productionTransport() (*http.Transport, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(productionCA) {
		return nil, fmt.Errorf("invalid Cloud CA")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}

func SameInstance(a, b string) bool {
	return a == b || IsProductionEndpoint(a) && IsProductionEndpoint(b)
}
