package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"

	"github.com/morrisraybrooks/cozen/internal/proxy"
)

func createTestProxyServer() (*proxy.Server, error) {
	config := proxy.Config{
		Host:          "127.0.0.1",
		Port:          8081,
		EnableHTTPS:   false,
		GenerateCerts: false,
		StoragePath:   "",
		MaxCaptureSize: 1024 * 1024,
		MaxCaptures:   1000,
		Verbose:       false,
	}

	return proxy.NewServer(config)
}

func TestNewProxyHandler(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}

	handler := NewProxyHandler(proxyServer)

	if handler == nil {
		t.Fatal("Handler should not be nil")
	}

	if handler.ProxyServer != proxyServer {
		t.Error("Handler should have the correct proxy server")
	}
}

func TestProxyHandler_RegisterRoutes(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}

	handler := NewProxyHandler(proxyServer)
	router := mux.NewRouter()

	// Mirror production: api.RegisterRoutes hands the proxy handler an
	// "/api" subrouter, and the handler registers "/proxy/..." under it.
	// Registering on a bare router here asserted the old double-prefixed
	// "/api/api/proxy" behaviour.
	handler.RegisterRoutes(router.PathPrefix("/api").Subrouter())

	// Test that routes are registered
	// We can't easily test all routes, but we can test a few
	testRoutes := []struct {
		method string
		path   string
	}{
		{"GET", "/api/proxy"},
		{"GET", "/api/proxy/config"},
		{"GET", "/api/proxy/ca"},
		{"GET", "/api/proxy/captures"},
		{"GET", "/api/proxy/stats"},
		{"POST", "/api/proxy/start"},
		{"POST", "/api/proxy/stop"},
	}

	for _, route := range testRoutes {
		req, _ := http.NewRequest(route.method, route.path, nil)
		match := &mux.RouteMatch{}
		if router.Match(req, match) {
			// Route exists
			t.Logf("Route %s %s is registered", route.method, route.path)
		} else {
			t.Errorf("Route %s %s should be registered", route.method, route.path)
		}
	}
}

func TestProxyHandler_GetProxyStatus(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("GET", "/api/proxy", nil)
	rr := httptest.NewRecorder()

	handler.GetProxyStatus(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Check that response contains expected fields
	if response["status"] == nil {
		t.Error("Response should contain status field")
	}
	if response["host"] == nil {
		t.Error("Response should contain host field")
	}
	if response["port"] == nil {
		t.Error("Response should contain port field")
	}
}

func TestProxyHandler_GetProxyConfig(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("GET", "/api/proxy/config", nil)
	rr := httptest.NewRecorder()

	handler.GetProxyConfig(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Check that response contains expected fields
	if response["host"] == nil {
		t.Error("Response should contain host field")
	}
	if response["port"] == nil {
		t.Error("Response should contain port field")
	}
	if response["max_captures"] == nil {
		t.Error("Response should contain max_captures field")
	}
}

func TestProxyHandler_ListCaptures(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("GET", "/api/proxy/captures", nil)
	rr := httptest.NewRecorder()

	handler.ListCaptures(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response []map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Should be empty initially
	if len(response) != 0 {
		t.Errorf("Expected 0 captures, got %d", len(response))
	}
}

func TestProxyHandler_GetProxyStats(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("GET", "/api/proxy/stats", nil)
	rr := httptest.NewRecorder()

	handler.GetProxyStats(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Check that response contains expected fields
	if response["total_captures"] == nil {
		t.Error("Response should contain total_captures field")
	}
	if response["total_sessions"] == nil {
		t.Error("Response should contain total_sessions field")
	}
}

func TestProxyHandler_ListSessions(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("GET", "/api/proxy/sessions", nil)
	rr := httptest.NewRecorder()

	handler.ListSessions(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	// Just verify the response is valid JSON
	var response interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Response should be a map
	if _, ok := response.(map[string]interface{}); !ok {
		t.Errorf("Expected response to be a map, got %T", response)
	}
}

func TestProxyHandler_StartStopProxy(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}

	handler := NewProxyHandler(proxyServer)

	// Test start
	req, _ := http.NewRequest("POST", "/api/proxy/start", nil)
	rr := httptest.NewRecorder()

	handler.StartProxy(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	// Test stop
	req, _ = http.NewRequest("POST", "/api/proxy/stop", nil)
	rr = httptest.NewRecorder()

	handler.StopProxy(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}
}

func TestProxyHandler_ClearCaptures(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	req, _ := http.NewRequest("DELETE", "/api/proxy/captures", nil)
	rr := httptest.NewRecorder()

	handler.ClearCaptures(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response["message"] == nil {
		t.Error("Response should contain message field")
	}
}

func TestProxyHandler_NilProxyServer(t *testing.T) {
	handler := NewProxyHandler(nil)

	req, _ := http.NewRequest("GET", "/api/proxy", nil)
	rr := httptest.NewRecorder()

	handler.GetProxyStatus(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected status %d, got %d", http.StatusServiceUnavailable, rr.Code)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response["error"] == nil {
		t.Error("Response should contain error field")
	}
}

func TestProxyHandler_UpdateProxyConfig(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	// Test with empty body
	req, _ := http.NewRequest("POST", "/api/proxy/config", nil)
	rr := httptest.NewRecorder()

	handler.UpdateProxyConfig(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	// Test with JSON body
	configJSON := map[string]interface{}{
		"port": 8082,
	}
	body, _ := json.Marshal(configJSON)
	req, _ = http.NewRequest("POST", "/api/proxy/config", bytes.NewReader(body))
	rr = httptest.NewRecorder()

	handler.UpdateProxyConfig(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}
}

func TestProxyHandler_SearchCaptures(t *testing.T) {
	proxyServer, err := createTestProxyServer()
	if err != nil {
		t.Fatalf("Failed to create proxy server: %v", err)
	}
	defer proxyServer.Stop()

	handler := NewProxyHandler(proxyServer)

	// Test with various query parameters
	req, _ := http.NewRequest("GET", "/api/proxy/captures/search?method=GET&status=200", nil)
	rr := httptest.NewRecorder()

	handler.SearchCaptures(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var response []map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	// Should be empty initially
	if len(response) != 0 {
		t.Errorf("Expected 0 captures, got %d", len(response))
	}
}
