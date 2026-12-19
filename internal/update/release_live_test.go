package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// Opt-in check of the actual published files, without installing anything.
func TestPublishedReleaseAssets(t *testing.T) {
	expected := os.Getenv("CRYON_VERIFY_RELEASE")
	if expected == "" {
		t.Skip("set CRYON_VERIFY_RELEASE to the expected stable tag")
	}
	previous := Version
	Version = "v0.0.0"
	t.Cleanup(func() { Version = previous })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Cryon-release-smoke")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("latest release: HTTP %d", resp.StatusCode)
	}
	var source githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&source); err != nil {
		t.Fatal(err)
	}
	if source.TagName != expected {
		t.Fatalf("stable channel points to %q, want %q", source.TagName, expected)
	}
	for _, target := range []string{"windows-amd64", "android-arm64"} {
		t.Run(target, func(t *testing.T) {
			release, err := selectRelease(source, target)
			if err != nil || !release.Available {
				t.Fatalf("updater selection failed: %+v, %v", release, err)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, release.assetURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("asset download: HTTP %d", resp.StatusCode)
			}
			hash := sha256.New()
			size, err := io.Copy(hash, io.LimitReader(resp.Body, maxDownloadSize+1))
			if err != nil || size != release.Size || hex.EncodeToString(hash.Sum(nil)) != release.digest {
				t.Fatalf("asset integrity failed: bytes=%d want=%d, err=%v", size, release.Size, err)
			}
			t.Logf("%s: %d bytes, SHA-256 verified", release.assetURL, size)
		})
	}
}
