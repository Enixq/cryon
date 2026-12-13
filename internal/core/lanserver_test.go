package core

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestShutdownReleasesLANListenersForBackendRestart(t *testing.T) {
	a := &App{}
	if err := a.startLANServerAt("127.0.0.1:0", false); err != nil {
		t.Fatal(err)
	}
	srv := a.lan.server
	t.Cleanup(func() { _ = srv.Close() })
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udp.Close() })
	a.lan.discovery = udp
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get("http://" + srv.Addr + "/v1/system/health")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("initial backend health: %d", response.StatusCode)
	}
	a.Shutdown(context.Background())
	a.Shutdown(context.Background())
	if _, err := udp.WriteToUDP([]byte("closed"), udp.LocalAddr().(*net.UDPAddr)); err == nil {
		t.Error("discovery socket survived backend shutdown")
	}
	b := &App{}
	if err := b.startLANServerAt(srv.Addr, false); err != nil {
		t.Fatalf("LAN address was not released for the replacement backend: %v", err)
	}
	t.Cleanup(func() { _ = b.lan.server.Close() })
	replacement, err := client.Get("http://" + srv.Addr + "/v1/system/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = replacement.Body.Close()
	if replacement.StatusCode != http.StatusOK {
		t.Fatalf("replacement backend health: %d", replacement.StatusCode)
	}
}
