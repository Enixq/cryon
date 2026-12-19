package cloud

import (
	"context"
	"os"
	"testing"
)

func TestLiveProductionTLS(t *testing.T) {
	if os.Getenv("CRYON_LIVE_CLOUD_TEST") != "1" {
		t.Skip("CRYON_LIVE_CLOUD_TEST not set")
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if err := (Client{BaseURL: DefaultBaseURL}).request(context.Background(), "GET", "/health/ready", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK {
		t.Fatal("Cloud not ready")
	}
}
func TestCloudAuthorityScope(t *testing.T) {
	if !IsProductionEndpoint(DefaultBaseURL) || !IsProductionEndpoint(DomainBaseURL) {
		t.Fatal("production endpoints missing")
	}
	for _, url := range []string{"https://other.example:18443", "http://144.31.243.201:18443", "https://144.31.243.201:18443.evil.example", "https://cryon.pro-autovolt.ru"} {
		if IsProductionEndpoint(url) {
			t.Fatal("CA scope too broad", url)
		}
	}
}
