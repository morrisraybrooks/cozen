package proxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// TestNewServer tests creating a new proxy server
func TestNewServer(t *testing.T) {
	config := Config{
		Host:       "localhost",
		Port:       8080,
		MaxCaptures: 100,
	}
	
	server, err := NewServer(config)
	if err != nil {
		t.Fatalf("Failed to create server: %v", err)
	}
	
	if server == nil {
		t.Fatal("NewServer returned nil")
	}
	
	if server.config.Host != "localhost" {
		t.Errorf("Expected Host localhost, got %s", server.config.Host)
	}
	
	if server.config.Port != 8080 {
		t.Errorf("Expected Port 8080, got %d", server.config.Port)
	}
	
	if server.config.MaxCaptures != 100 {
		t.Errorf("Expected MaxCaptures 100, got %d", server.config.MaxCaptures)
	}
}

// TestNewServerWithDefaults tests creating a server with default config
func TestNewServerWithDefaults(t *testing.T) {
	server, err := NewServer(Config{})
	if err != nil {
		t.Fatalf("Failed to create server: %v", err)
	}
	
	if server.config.Host != "0.0.0.0" {
		t.Errorf("Expected default Host 0.0.0.0, got %s", server.config.Host)
	}
	
	if server.config.Port != 8080 {
		t.Errorf("Expected default Port 8080, got %d", server.config.Port)
	}
	
	if server.config.MaxCaptureSize != 10*1024*1024 {
		t.Errorf("Expected default MaxCaptureSize 10485760, got %d", server.config.MaxCaptureSize)
	}
}

// TestSanitizeHeaders tests header sanitization
func TestSanitizeHeaders(t *testing.T) {
	server, _ := NewServer(Config{})
	
	// Create headers with sensitive data
	headers := http.Header{
		"Authorization": []string{"Bearer token123"},
		"Cookie":        []string{"session=abc123"},
		"X-Api-Key":     []string{"secret-key"},
		"Content-Type":  []string{"application/json"},
		"User-Agent":    []string{"Test"},
	}
	
	sanitized := server.sanitizeHeaders(headers)
	
	// Check that sensitive headers are redacted
	if sanitized.Get("Authorization") != "[REDACTED]" {
		t.Errorf("Expected Authorization to be redacted, got %s", sanitized.Get("Authorization"))
	}
	
	if sanitized.Get("Cookie") != "[REDACTED]" {
		t.Errorf("Expected Cookie to be redacted, got %s", sanitized.Get("Cookie"))
	}
	
	if sanitized.Get("X-Api-Key") != "[REDACTED]" {
		t.Errorf("Expected X-Api-Key to be redacted, got %s", sanitized.Get("X-Api-Key"))
	}
	
	// Check that non-sensitive headers are preserved
	if sanitized.Get("Content-Type") != "application/json" {
		t.Errorf("Expected Content-Type to be preserved, got %s", sanitized.Get("Content-Type"))
	}
	
	if sanitized.Get("User-Agent") != "Test" {
		t.Errorf("Expected User-Agent to be preserved, got %s", sanitized.Get("User-Agent"))
	}
}

// TestExtractTags tests tag extraction
func TestExtractTags(t *testing.T) {
	server, _ := NewServer(Config{})
	
	// Create a request
	req := httptest.NewRequest("GET", "http://example.com/api/test", nil)
	req.Header.Set("Content-Type", "application/json")
	
	tags := server.extractTags(req)
	
	if len(tags) == 0 {
		t.Error("Expected at least one tag")
	}
	
	// Check for expected tags
	foundMethod := false
	foundContentType := false
	foundHost := false
	foundPath := false
	
	for _, tag := range tags {
		switch {
		case tag == "method:GET":
			foundMethod = true
		case tag == "content-type:application/json":
			foundContentType = true
		case tag == "host:example.com":
			foundHost = true
		case tag == "path:/api/test":
			foundPath = true
		}
	}
	
	if !foundMethod {
		t.Error("Expected method tag")
	}
	
	if !foundContentType {
		t.Error("Expected content-type tag")
	}
	
	if !foundHost {
		t.Error("Expected host tag")
	}
	
	if !foundPath {
		t.Error("Expected path tag")
	}
}

// TestDetectSensitiveData tests sensitive data detection
func TestDetectSensitiveData(t *testing.T) {
	server, _ := NewServer(Config{})
	
	// Test with credit card number
	body := "Payment: 4111111111111111"
	fields, isSensitive := server.detectSensitiveData(body)
	
	if !isSensitive {
		t.Error("Expected credit card to be detected as sensitive")
	}
	
	if len(fields) == 0 {
		t.Error("Expected at least one field to be detected")
	}
	
	// Test with email
	body = "Contact: test@example.com"
	fields, isSensitive = server.detectSensitiveData(body)
	
	if !isSensitive {
		t.Error("Expected email to be detected as sensitive")
	}
	
	// Test with password
	body = `{"password": "secret123"}`
	fields, isSensitive = server.detectSensitiveData(body)
	
	if !isSensitive {
		t.Error("Expected password to be detected as sensitive")
	}
	
	// Test with non-sensitive data
	body = "Hello, World!"
	fields, isSensitive = server.detectSensitiveData(body)
	
	if isSensitive {
		t.Error("Expected non-sensitive data to not be marked as sensitive")
	}
}

// TestGetSessionID tests session ID extraction
func TestGetSessionID(t *testing.T) {
	server, _ := NewServer(Config{})
	
	// Test with X-Cozen-Session header
	req := httptest.NewRequest("GET", "http://example.com", nil)
	req.Header.Set("X-Cozen-Session", "session-123")
	
	sessionID := server.getSessionID(req)
	if sessionID != "session-123" {
		t.Errorf("Expected session-123, got %s", sessionID)
	}
	
	// Test with cookie
	req = httptest.NewRequest("GET", "http://example.com", nil)
	req.AddCookie(&http.Cookie{Name: "cozen_session", Value: "cookie-456"})
	
	sessionID = server.getSessionID(req)
	if sessionID != "cookie-456" {
		t.Errorf("Expected cookie-456, got %s", sessionID)
	}
	
	// Test with fallback (IP + User-Agent)
	req = httptest.NewRequest("GET", "http://example.com", nil)
	req.RemoteAddr = "192.168.1.1:12345"
	req.Header.Set("User-Agent", "TestAgent")
	
	sessionID = server.getSessionID(req)
	if sessionID != "192.168.1.1:12345-TestAgent" {
		t.Errorf("Expected 192.168.1.1:12345-TestAgent, got %s", sessionID)
	}
}

// TestIsBlocked tests host blocking
func TestIsBlocked(t *testing.T) {
	// Test with blocked hosts
	config := Config{
		BlockedHosts: []string{"evil.com", "malware.example"},
	}
	
	server, _ := NewServer(config)
	
	// Create request to blocked host
	req := httptest.NewRequest("GET", "http://evil.com", nil)
	
	if !server.isBlocked(req) {
		t.Error("Expected evil.com to be blocked")
	}
	
	// Test with allowed host
	req = httptest.NewRequest("GET", "http://example.com", nil)
	
	if server.isBlocked(req) {
		t.Error("Expected example.com to not be blocked")
	}
	
	// Test with allowed hosts filter
	config2 := Config{
		AllowedHosts: []string{"trusted.com", "safe.example"},
	}
	
	server2, _ := NewServer(config2)
	
	// Test with allowed host
	req = httptest.NewRequest("GET", "http://trusted.com", nil)
	
	if server2.isBlocked(req) {
		t.Error("Expected trusted.com to not be blocked")
	}
	
	// Test with non-allowed host
	req = httptest.NewRequest("GET", "http://example.com", nil)
	
	if !server2.isBlocked(req) {
		t.Error("Expected example.com to be blocked when not in allowed hosts")
	}
}

// TestAddCapture tests adding captures
func TestAddCapture(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add a capture
	capture := Capture{
		ID:           "capture-1",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://example.com",
		CapturedAt:   time.Now(),
	}
	
	server.addCapture(capture)
	
	// Check that capture was added
	server.mu.RLock()
	defer server.mu.RUnlock()
	
	if len(server.captures) != 1 {
		t.Errorf("Expected 1 capture, got %d", len(server.captures))
	}
	
	if server.captures[0].ID != "capture-1" {
		t.Errorf("Expected capture-1, got %s", server.captures[0].ID)
	}
}

// TestGetCaptures tests getting all captures
func TestGetCaptures(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures
	for i := 0; i < 3; i++ {
		capture := Capture{
			ID:           fmt.Sprintf("capture-%d", i),
			SessionID:    "session-1",
			RequestMethod: "GET",
			RequestURL:   fmt.Sprintf("http://example.com/page%d", i),
			CapturedAt:   time.Now(),
		}
		server.addCapture(capture)
	}
	
	captures := server.GetCaptures()
	
	if len(captures) != 3 {
		t.Errorf("Expected 3 captures, got %d", len(captures))
	}
}

// TestGetCaptureByID tests getting a specific capture
func TestGetCaptureByID(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures
	capture1 := Capture{
		ID:           "capture-1",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://example.com/page1",
		CapturedAt:   time.Now(),
	}
	
	capture2 := Capture{
		ID:           "capture-2",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://example.com/page2",
		CapturedAt:   time.Now(),
	}
	
	server.addCapture(capture1)
	server.addCapture(capture2)
	
	// Get specific capture
	capture := server.GetCaptureByID("capture-1")
	
	if capture == nil {
		t.Fatal("GetCaptureByID returned nil")
	}
	
	if capture.ID != "capture-1" {
		t.Errorf("Expected capture-1, got %s", capture.ID)
	}
	
	// Get non-existent capture
	capture = server.GetCaptureByID("capture-3")
	
	if capture != nil {
		t.Error("Expected nil for non-existent capture")
	}
}

// TestSearchCaptures tests searching captures
func TestSearchCaptures(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures
	capture1 := Capture{
		ID:           "capture-1",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://example.com/api/users",
		ResponseStatus: 200,
		CapturedAt:   time.Now(),
		Tags:         []string{"method:GET", "host:example.com", "path:/api/users"},
	}
	
	capture2 := Capture{
		ID:           "capture-2",
		SessionID:    "session-2",
		RequestMethod: "POST",
		RequestURL:   "http://example.com/api/data",
		ResponseStatus: 201,
		IsSensitive:  true,
		CapturedAt:   time.Now(),
		Tags:         []string{"method:POST", "host:example.com", "path:/api/data"},
	}
	
	capture3 := Capture{
		ID:           "capture-3",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://other.com/",
		ResponseStatus: 404,
		CapturedAt:   time.Now(),
		Tags:         []string{"method:GET", "host:other.com", "path:/", "content-type:text/html"},
	}
	
	server.addCapture(capture1)
	server.addCapture(capture2)
	server.addCapture(capture3)
	
	// Search by session ID
	results := server.SearchCaptures(map[string]interface{}{
		"session_id": "session-1",
	})
	
	if len(results) != 2 {
		t.Errorf("Expected 2 results for session-1, got %d", len(results))
	}
	
	// Search by method
	results = server.SearchCaptures(map[string]interface{}{
		"method": "GET",
	})
	
	if len(results) != 2 {
		t.Errorf("Expected 2 results for GET method, got %d", len(results))
	}
	
	// Search by URL pattern
	results = server.SearchCaptures(map[string]interface{}{
		"url": "api",
	})
	
	if len(results) != 2 {
		t.Errorf("Expected 2 results for URL containing 'api', got %d", len(results))
	}
	
	// Search by status code
	results = server.SearchCaptures(map[string]interface{}{
		"status": 200,
	})
	
	if len(results) != 1 {
		t.Errorf("Expected 1 result for status 200, got %d", len(results))
	}
	
	// Search by sensitive flag
	results = server.SearchCaptures(map[string]interface{}{
		"is_sensitive": true,
	})
	
	if len(results) != 1 {
		t.Errorf("Expected 1 result for sensitive captures, got %d", len(results))
	}
	
	// Search by tag
	results = server.SearchCaptures(map[string]interface{}{
		"tag": "host:example.com",
	})
	
	if len(results) != 2 {
		t.Errorf("Expected 2 results for tag host:example.com, got %d", len(results))
	}
}

// TestGetSessions tests getting all sessions
func TestGetSessions(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures with different sessions
	for i := 0; i < 5; i++ {
		capture := Capture{
			ID:           fmt.Sprintf("capture-%d", i),
			SessionID:    fmt.Sprintf("session-%d", i%2), // Alternating between 0 and 1
			RequestMethod: "GET",
			RequestURL:   fmt.Sprintf("http://example.com/page%d", i),
			CapturedAt:   time.Now(),
		}
		server.addCapture(capture)
	}
	
	sessions := server.GetSessions()
	
	if len(sessions) != 2 {
		t.Errorf("Expected 2 sessions, got %d", len(sessions))
	}
	
	// Check that session-0 and session-1 are present
	found := make(map[string]bool)
	for _, session := range sessions {
		found[session] = true
	}
	
	if !found["session-0"] {
		t.Error("Expected session-0 to be present")
	}
	
	if !found["session-1"] {
		t.Error("Expected session-1 to be present")
	}
}

// TestGetCapturesBySession tests getting captures by session
func TestGetCapturesBySession(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures with different sessions
	for i := 0; i < 4; i++ {
		capture := Capture{
			ID:           fmt.Sprintf("capture-%d", i),
			SessionID:    fmt.Sprintf("session-%d", i%2),
			RequestMethod: "GET",
			RequestURL:   fmt.Sprintf("http://example.com/page%d", i),
			CapturedAt:   time.Now(),
		}
		server.addCapture(capture)
	}
	
	// Get captures for session-0
	captures := server.GetCapturesBySession("session-0")
	
	if len(captures) != 2 {
		t.Errorf("Expected 2 captures for session-0, got %d", len(captures))
	}
	
	// Get captures for session-1
	captures = server.GetCapturesBySession("session-1")
	
	if len(captures) != 2 {
		t.Errorf("Expected 2 captures for session-1, got %d", len(captures))
	}
	
	// Get captures for non-existent session
	captures = server.GetCapturesBySession("session-2")
	
	if len(captures) != 0 {
		t.Error("Expected 0 captures for non-existent session")
	}
}

// TestClearCaptures tests clearing all captures
func TestClearCaptures(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures
	for i := 0; i < 3; i++ {
		capture := Capture{
			ID:           fmt.Sprintf("capture-%d", i),
			SessionID:    "session-1",
			RequestMethod: "GET",
			RequestURL:   fmt.Sprintf("http://example.com/page%d", i),
			CapturedAt:   time.Now(),
		}
		server.addCapture(capture)
	}
	
	// Verify captures were added
	if len(server.GetCaptures()) != 3 {
		t.Error("Expected 3 captures before clear")
	}
	
	// Clear captures
	server.ClearCaptures()
	
	// Verify captures were cleared
	if len(server.GetCaptures()) != 0 {
		t.Error("Expected 0 captures after clear")
	}
}

// TestGetStats tests getting statistics
func TestGetStats(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Add captures
	for i := 0; i < 5; i++ {
		capture := Capture{
			ID:           fmt.Sprintf("capture-%d", i),
			SessionID:    fmt.Sprintf("session-%d", i%2),
			RequestMethod: "GET",
			RequestURL:   fmt.Sprintf("http://example.com/page%d", i),
			CapturedAt:   time.Now(),
			IsSensitive:  i == 3, // One sensitive capture
		}
		server.addCapture(capture)
	}
	
	stats := server.GetStats()
	
	if stats["total_captures"].(int) != 5 {
		t.Errorf("Expected total_captures 5, got %d", stats["total_captures"])
	}
	
	if stats["total_sessions"].(int) != 2 {
		t.Errorf("Expected total_sessions 2, got %d", stats["total_sessions"])
	}
	
	if stats["sensitive_captures"].(int) != 1 {
		t.Errorf("Expected sensitive_captures 1, got %d", stats["sensitive_captures"])
	}
}

// TestCaptureChannel tests the capture channel
func TestCaptureChannel(t *testing.T) {
	server, _ := NewServer(Config{MaxCaptures: 10})
	
	// Get the channel
	captureChan := server.GetCaptureChannel()
	
	// Add a capture
	capture := Capture{
		ID:           "capture-1",
		SessionID:    "session-1",
		RequestMethod: "GET",
		RequestURL:   "http://example.com",
		CapturedAt:   time.Now(),
	}
	
	server.addCapture(capture)
	
	// Read from channel
	select {
	case received := <-captureChan:
		if received.ID != "capture-1" {
			t.Errorf("Expected capture-1, got %s", received.ID)
		}
	case <-time.After(1 * time.Second):
		t.Error("Timeout waiting for capture from channel")
	}
}

// TestParsePort tests port parsing
func TestParsePort(t *testing.T) {
	server, _ := NewServer(Config{})
	
	tests := []struct {
		portStr string
		expected int
	}{
		{"80", 80},
		{"443", 443},
		{"8080", 8080},
		{"", 80},
		{"abc", 80},
		{"80abc", 80},
	}
	
	for _, test := range tests {
		result := server.parsePort(test.portStr)
		if result != test.expected {
			t.Errorf("parsePort(%s) = %d, expected %d", test.portStr, result, test.expected)
		}
	}
}

func TestServerWithHTTPS(t *testing.T) {
	// Create temp dir for certs
	tmpDir, err := os.MkdirTemp("", "cozen-https-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Test server with HTTPS enabled
	cfg := Config{
		Host:          "127.0.0.1",
		Port:          0,
		EnableHTTPS:   true,
		GenerateCerts: true,
		CertDir:       tmpDir,
	}

	s, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("Failed to create server with HTTPS: %v", err)
	}
	defer s.Stop()

	// Check that CA was initialized
	if s.certAuth == nil {
		t.Fatal("Certificate Authority should be initialized when EnableHTTPS is true")
	}

	// Check that we can get CA stats
	stats := s.GetCAStats()
	if stats == nil {
		t.Fatal("GetCAStats should return stats when CA is initialized")
	}

	if rootCA, ok := stats["root_ca"].(string); !ok || rootCA == "" {
		t.Error("CA stats should contain root_ca")
	}

	// Check that we can get root certificate
	rootCert := s.GetRootCACertificate()
	if len(rootCert) == 0 {
		t.Error("Root CA certificate should not be empty")
	}

	// Check that we can generate certificates through server
	cert, err := s.GenerateCertificate("example.com")
	if err != nil {
		t.Errorf("Failed to generate certificate: %v", err)
	}
	if cert == nil {
		t.Error("Generated certificate should not be nil")
	}
}

func TestServerWithoutHTTPS(t *testing.T) {
	// Test server with HTTPS disabled
	cfg := Config{
		Host:          "127.0.0.1",
		Port:          0,
		EnableHTTPS:   false,
		GenerateCerts: false,
	}

	s, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("Failed to create server: %v", err)
	}
	defer s.Stop()

	// Check that CA was NOT initialized
	if s.certAuth != nil {
		t.Error("Certificate Authority should not be initialized when EnableHTTPS is false")
	}

	// Check that GetCAStats returns error
	stats := s.GetCAStats()
	if stats == nil {
		t.Fatal("GetCAStats should return non-nil map")
	}
	if _, ok := stats["error"]; !ok {
		t.Error("GetCAStats should return error when CA not initialized")
	}

	// Check that GetRootCACertificate returns nil
	rootCert := s.GetRootCACertificate()
	if rootCert != nil {
		t.Error("Root CA certificate should be nil when CA not initialized")
	}

	// Check that GenerateCertificate returns error
	_, err = s.GenerateCertificate("example.com")
	if err == nil {
		t.Error("GenerateCertificate should return error when CA not initialized")
	}
}
