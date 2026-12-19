package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamCacheEvictionRemovesSidecars(t *testing.T) {
	for _, reason := range []string{"ttl", "capacity"} {
		t.Run(reason, func(t *testing.T) {
			dir := t.TempDir()
			streamFileCache.Lock()
			previous := streamFileCache.m
			streamFileCache.m = map[string]cachedStreamFile{}
			defer func() { streamFileCache.m = previous; streamFileCache.Unlock() }()
			count := 1
			if reason == "capacity" {
				count = 65
			}
			for i := 0; i < count; i++ {
				path := filepath.Join(dir, fmt.Sprint(i))
				if err := os.WriteFile(path, []byte("music"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(contentTypeSidecar(path), []byte("audio/mpeg"), 0600); err != nil {
					t.Fatal(err)
				}
				at := time.Now().Add(time.Duration(i-count) * time.Second)
				if reason == "ttl" {
					at = at.Add(-streamFileTTL)
				}
				streamFileCache.m[path] = cachedStreamFile{path: path, at: at}
			}
			(&localAssetHandler{}).pruneStreamFileCacheLocked()
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2*len(streamFileCache.m) {
				t.Fatalf("eviction leaked files: disk=%d retained=%d", len(entries), len(streamFileCache.m))
			}
		})
	}
}

func TestStreamCacheBoundsFilesLeftByPreviousProcess(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := streamDownloadDir()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 65; i++ {
		path := filepath.Join(dir, fmt.Sprintf("%024x", i))
		if err := os.WriteFile(path, []byte("old audio"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(contentTypeSidecar(path), []byte("audio/mpeg"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sentinel := filepath.Join(dir, "user-file-not-a-cache-key")
	if err := os.WriteFile(sentinel, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("new music"))
	}))
	defer upstream.Close()
	const service, id = "youtube", "cold-cache-disk-limit"
	key := service + "\x00" + id
	streamURLCache.Lock()
	streamURLCache.m[key] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	t.Cleanup(func() { invalidateStreamURL(service, id); cleanupStreamFile(service, id) })
	f, _, err := (&localAssetHandler{}).ensureStreamFile(context.Background(), service, id)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 64*2+1 {
		t.Fatalf("cache grew across restart: %d files, maximum 129 including sentinel", len(entries))
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "preserve" {
		t.Fatal("unrecognized file modified")
	}
}

func TestDiskCacheCleanupProtectsActiveDownloadsAndUnknownFiles(t *testing.T) {
	dir := t.TempDir()
	streamFileCache.Lock()
	defer streamFileCache.Unlock()
	key := "youtube\x00active-cleanup-test"
	sum := sha256.Sum256([]byte(key))
	active := hex.EncodeToString(sum[:])[:24]
	streamFileCache.infl[key] = &streamFileCall{}
	defer delete(streamFileCache.infl, key)
	stale := time.Now().Add(-streamFileTTL - time.Minute)
	keep := []string{active + ".part", active + ".type", strings.Repeat("d", 24) + ".part", "notes.txt", strings.Repeat("f", 24) + ".type.part"}
	remove := []string{strings.Repeat("a", 24), strings.Repeat("a", 24) + ".type", strings.Repeat("b", 24) + ".part", strings.Repeat("c", 24) + ".type"}
	for _, name := range append(append([]string{}, keep...), remove...) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if name != strings.Repeat("d", 24)+".part" {
			if err := os.Chtimes(path, stale, stale); err != nil {
				t.Fatal(err)
			}
		}
	}
	pruneStreamDiskCacheLocked(dir)
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("removed protected file %s: %v", name, err)
		}
	}
	for _, name := range remove {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("left stale file %s: %v", name, err)
		}
	}
}

func TestStreamProxyRefetchesRemovedCacheFile(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("audio"))
	}))
	defer upstream.Close()
	const service, id = "youtube", "removed-cache-file"
	key := service + "\x00" + id
	streamURLCache.Lock()
	streamURLCache.m[key] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	t.Cleanup(func() { invalidateStreamURL(service, id); cleanupStreamFile(service, id) })
	h := &localAssetHandler{}
	first, _, err := h.ensureStreamFile(context.Background(), service, id)
	if err != nil {
		t.Fatal(err)
	}
	path := first.Name()
	first.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	var requests sync.WaitGroup
	for i := 0; i < 8; i++ {
		requests.Add(1)
		go func() {
			defer requests.Done()
			second, _, err := h.ensureStreamFile(context.Background(), service, id)
			if err != nil {
				t.Error(err)
				return
			}
			second.Close()
		}()
	}
	requests.Wait()
	if calls.Load() != 2 {
		t.Fatalf("removed cache was not refetched: calls=%d", calls.Load())
	}
}

func TestStreamDownloadRejectsWrongResumeOffset(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("ABCD"))
		case 2:
			if r.Header.Get("Range") != "bytes=4-" {
				t.Errorf("resume request: %q", r.Header.Get("Range"))
			}
			// A broken upstream returns the entire file as 206, despite the offset.
			w.Header().Set("Content-Range", "bytes 0-9/10")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("ABCDEFGHIJ"))
		default:
			_, _ = w.Write([]byte("ABCDEFGHIJ"))
		}
	}))
	defer upstream.Close()
	const service, id = "youtube", "wrong-resume-offset"
	key := service + "\x00" + id
	streamURLCache.Lock()
	streamURLCache.m[key] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	t.Cleanup(func() { invalidateStreamURL(service, id); cleanupStreamFile(service, id) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, _, err := (&localAssetHandler{}).downloadStreamToFile(ctx, service, id, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path); os.Remove(contentTypeSidecar(path)) })
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "ABCDEFGHIJ" {
		t.Fatalf("cached corrupt audio: %q, err=%v", got, err)
	}
}

func FuzzContentRange(f *testing.F) {
	for _, seed := range []string{"bytes 0-9/10", "bytes 0-0/1", "bytes */10", "bytes 9-0/10", "bytes 0-999/10", "bytes 0-0/-1", "bytes 0-0/9223372036854775807"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, header string) {
		first, last, total, ok := parseContentRangeTotal(header)
		if !ok {
			return
		}
		if first < 0 || last < first || total <= last {
			t.Fatalf("accepted invalid byte interval: %q => %d,%d/%d", header, first, last, total)
		}
		normalized := fmt.Sprintf("bytes %d-%d/%d", first, last, total)
		start2, end2, size2, valid := parseContentRangeTotal(normalized)
		if !valid || start2 != first || end2 != last || size2 != total {
			t.Fatalf("range did not round trip: %q", header)
		}
	})
}

func TestStreamDownloadResumesInterruptedBody(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte("ABCD")) // EOF before the promised response length.
			return
		}
		if r.Header.Get("Range") != "bytes=4-" {
			t.Errorf("resume request: %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 4-9/10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("EFGHIJ"))
	}))
	defer upstream.Close()
	const service, id = "youtube", "interrupted-stream-body"
	key := service + "\x00" + id
	streamURLCache.Lock()
	streamURLCache.m[key] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	t.Cleanup(func() { invalidateStreamURL(service, id) })
	path, _, err := (&localAssetHandler{}).downloadStreamToFile(context.Background(), service, id, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path); os.Remove(contentTypeSidecar(path)) })
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "ABCDEFGHIJ" || calls.Load() != 2 {
		t.Fatalf("resume lost bytes: %q, calls=%d, err=%v", got, calls.Load(), err)
	}
}

// cleanupStreamFile убирает скачанный файл и сайдкарон из кэша после теста.
func cleanupStreamFile(service, id string) {
	key := service + "\x00" + id
	streamFileCache.Lock()
	if hit, ok := streamFileCache.m[key]; ok {
		_ = os.Remove(hit.path)
		_ = os.Remove(contentTypeSidecar(hit.path))
		delete(streamFileCache.m, key)
	}
	streamFileCache.Unlock()
}

// TestStreamProxyRetriesTemporaryFailure — transient 503 на первой попытке
// скачивания не должен убивать трек: вторая попытка той же ссылкой докачивает,
// а клиент получает корректный Range из полного локального файла.
func TestStreamProxyRetriesTemporaryFailure(t *testing.T) {
	attempts := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("audio"))
	}))
	defer upstream.Close()

	const service, id = "youtube", "retry-test"
	streamURLCache.Lock()
	streamURLCache.m[service+"\x00"+id] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	defer func() {
		invalidateStreamURL(service, id)
		cleanupStreamFile(service, id)
	}()

	req := httptest.NewRequest(http.MethodGet, "/stream/"+service+"/"+id, nil)
	req.Header.Set("Range", "bytes=0-")
	response := httptest.NewRecorder()
	(&localAssetHandler{}).serveRemoteStream(response, req)

	if response.Code != http.StatusPartialContent || response.Body.String() != "audio" {
		t.Fatalf("status=%d body=%q attempts=%d", response.Code, response.Body.String(), attempts)
	}
	if attempts < 2 {
		t.Fatalf("ретрай transient не сработал: attempts=%d", attempts)
	}
}

// TestStreamProxyServesRangeFromCache — скачанный файл отдаёт перемотку нативно
// (http.ServeContent), без повторного обращения к источнику.
func TestStreamProxyServesRangeFromCache(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ABCDEFGHIJ"))
	}))
	defer upstream.Close()

	const service, id = "youtube", "range-cache"
	streamURLCache.Lock()
	streamURLCache.m[service+"\x00"+id] = cachedStreamURL{url: upstream.URL, at: time.Now()}
	streamURLCache.Unlock()
	defer func() {
		invalidateStreamURL(service, id)
		cleanupStreamFile(service, id)
	}()

	r1 := httptest.NewRequest(http.MethodGet, "/stream/"+service+"/"+id, nil)
	r1.Header.Set("Range", "bytes=0-")
	rec1 := httptest.NewRecorder()
	(&localAssetHandler{}).serveRemoteStream(rec1, r1)
	if !strings.HasPrefix(rec1.Body.String(), "ABCDEFGHIJ") {
		t.Fatalf("полный поток не отдан: body=%q", rec1.Body.String())
	}

	r2 := httptest.NewRequest(http.MethodGet, "/stream/"+service+"/"+id, nil)
	r2.Header.Set("Range", "bytes=3-5")
	rec2 := httptest.NewRecorder()
	(&localAssetHandler{}).serveRemoteStream(rec2, r2)
	if rec2.Code != http.StatusPartialContent || rec2.Body.String() != "DEF" {
		t.Fatalf("перемотка: status=%d body=%q", rec2.Code, rec2.Body.String())
	}
	if calls != 1 {
		t.Fatalf("источник дёрнут %d раз(а), ожидался 1 (второй — из кэша)", calls)
	}
}
