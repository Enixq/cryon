package core

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestCallAPIUsesTheAPIHandler(t *testing.T) {
	response := (&App{}).CallAPI(http.MethodGet, "/v1/system/health", "")

	if response.Status != http.StatusOK {
		t.Fatalf("status: got %d, want %d", response.Status, http.StatusOK)
	}
	if !json.Valid([]byte(response.Body)) {
		t.Fatalf("body is not JSON: %q", response.Body)
	}
}
