package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSameOriginAcceptsLocalRequest(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/close", nil)
	if !isSameOrigin(request) {
		t.Fatal("request without Origin should be accepted")
	}
	request.Header.Set("Origin", "http://127.0.0.1:8080")
	if !isSameOrigin(request) {
		t.Fatal("matching Origin should be accepted")
	}
	request.Header.Set("Origin", "https://example.com")
	if isSameOrigin(request) {
		t.Fatal("cross-origin request should be rejected")
	}
}

func TestHandlerServesAssetsAndTools(t *testing.T) {
	handler, _, err := NewHandler(Config{Mode: "lossless"}, t.TempDir(), func() {})
	if err != nil {
		t.Fatal(err)
	}

	root := httptest.NewRecorder()
	handler.ServeHTTP(root, httptest.NewRequest(http.MethodGet, "/", nil))
	if root.Code != http.StatusOK || root.Body.Len() == 0 {
		t.Fatalf("root status=%d size=%d", root.Code, root.Body.Len())
	}

	tools := httptest.NewRecorder()
	handler.ServeHTTP(tools, httptest.NewRequest(http.MethodGet, "/api/tools", nil))
	if tools.Code != http.StatusOK {
		t.Fatalf("tools status=%d", tools.Code)
	}
}

func TestCloseRejectsCrossOrigin(t *testing.T) {
	canceled := false
	handler, _, err := NewHandler(Config{}, t.TempDir(), func() { canceled = true })
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/close", nil)
	request.Header.Set("Origin", "https://example.com")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403", response.Code)
	}
	if canceled {
		t.Fatal("cross-origin close canceled the server")
	}
}
