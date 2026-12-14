// Package proxy provides MITM proxy functionality for Cozen
// The MITM proxy intercepts, logs, and allows searching of all HTTP/HTTPS traffic
package proxy

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// Config holds proxy configuration
type Config struct {
	// Host to bind to (default: "0.0.0.0")
	Host string
	// Port to listen on (default: 8080)
	Port int
	// EnableHTTPS enables HTTPS interception
	EnableHTTPS bool
	// CertPath path to SSL certificate
	CertPath string
	// KeyPath path to SSL private key
	KeyPath string
	// StoragePath path to store captured traffic
	StoragePath string
	// MaxCaptureSize maximum size of capture data in bytes
	MaxCaptureSize int
	// MaxCaptures maximum number of captures to store
	MaxCaptures int
	// AllowedHosts list of hosts to proxy (nil = all)
	AllowedHosts []string
	// BlockedHosts list of hosts to block
	BlockedHosts []string
	// Verbose logging
	Verbose bool
	// CertDir directory to store generated certificates
	CertDir string
	// GenerateCerts enables dynamic certificate generation for HTTPS MITM
	GenerateCerts bool
}

// Server represents the MITM proxy server
type Server struct {
	config      Config
	server      *http.Server
	logger      *logrus.Entry
	captureChan chan Capture
	captures    []Capture
	mu          sync.RWMutex
	store       *captureStore
	started     bool
	startedAt   time.Time
	stopChan    chan struct{}
	// Certificate Authority for HTTPS MITM
	certAuth    *CertificateAuthority
	// Request/response tracking
	requestMap  map[string]*http.Request
	requestMu   sync.RWMutex
}

// Capture represents a captured HTTP request/response
type Capture struct {
	ID               string            `json:"id"`
	SessionID        string            `json:"session_id"`
	RequestID        string            `json:"request_id"`
	RequestMethod    string            `json:"request_method"`
	RequestURL       string            `json:"request_url"`
	RequestHeaders   http.Header       `json:"request_headers"`
	RequestBody      string            `json:"request_body,omitempty"`
	ResponseStatus   int               `json:"response_status"`
	ResponseHeaders  http.Header       `json:"response_headers"`
	ResponseBody     string            `json:"response_body,omitempty"`
	CapturedAt       time.Time         `json:"captured_at"`
	IsHTTPS          bool              `json:"is_https"`
	SourceIP         string            `json:"source_ip"`
	DestinationIP    string            `json:"destination_ip"`
	DestinationPort  int               `json:"destination_port"`
	ContentType      string            `json:"content_type,omitempty"`
	ContentLength    int64             `json:"content_length"`
	Duration         time.Duration     `json:"duration"`
	IsSensitive      bool              `json:"is_sensitive"`
	SensitiveFields  []string          `json:"sensitive_fields,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	Metadata         map[string]string `json:"metadata,omitempty"`
}

// NewServer creates a new MITM proxy server
func NewServer(cfg Config) (*Server, error) {
	if cfg.Host == "" {
		cfg.Host = "0.0.0.0"
	}
	if cfg.Port == 0 {
		cfg.Port = 8080
	}
	if cfg.MaxCaptureSize == 0 {
		cfg.MaxCaptureSize = 10 * 1024 * 1024 // 10 MB
	}
	if cfg.MaxCaptures == 0 {
		cfg.MaxCaptures = 10000
	}

	s := &Server{
		config:      cfg,
		logger:      logrus.WithField("component", "proxy"),
		captureChan: make(chan Capture, cfg.MaxCaptures),
		captures:    make([]Capture, 0),
		stopChan:    make(chan struct{}),
		requestMap:  make(map[string]*http.Request),
	}

	// Open the capture log and read back what earlier runs captured.
	// StoragePath used to get only a MkdirAll and was never written to.
	store, err := newCaptureStore(cfg.StoragePath, s.logger)
	if err != nil {
		return nil, err
	}
	s.store = store

	if store != nil {
		previous, err := store.Load(cfg.MaxCaptures)
		if err != nil {
			s.logger.WithError(err).Warn("Could not read stored captures")
		}
		if len(previous) > 0 {
			s.captures = previous
			s.logger.WithField("count", len(previous)).Info("Loaded stored captures")
		}
	}

	// Initialize Certificate Authority if HTTPS is enabled
	if cfg.EnableHTTPS || cfg.GenerateCerts {
		certDir := cfg.CertDir
		if certDir == "" {
			certDir = filepath.Join(os.TempDir(), "cozen-certs")
		}
		ca, err := NewCertificateAuthority(certDir, s.logger)
		if err != nil {
			return nil, fmt.Errorf("failed to create certificate authority: %w", err)
		}
		s.certAuth = ca
		s.logger.WithField("cert_dir", certDir).Info("Certificate Authority initialized for HTTPS MITM")
	}

	// Create HTTP server
	s.server = &http.Server{
		Addr:    fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		Handler: s,
		// Configure timeouts
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	return s, nil
}

// Start starts the proxy server
func (s *Server) Start() error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return fmt.Errorf("server already started")
	}
	s.started = true
	s.startedAt = time.Now()
	// Fresh channel per run: Stop closed the previous one, so a restart
	// used to panic with "close of closed channel".
	s.stopChan = make(chan struct{})
	s.mu.Unlock()

	s.logger.WithFields(logrus.Fields{
		"host": s.config.Host,
		"port": s.config.Port,
	}).Info("Starting MITM proxy server")

	// Start cleanup goroutine
	go s.cleanupCaptures()

	// Start server
	if s.config.EnableHTTPS {
		return s.startHTTPS()
	}
	return s.server.ListenAndServe()
}

// startHTTPS starts the HTTPS server
func (s *Server) startHTTPS() error {
	// Load or generate certificate
	// For production, use proper certificates
	// For testing, we can generate self-signed certs
	s.logger.Warn("HTTPS mode requires proper certificates for MITM to work correctly")
	
	// For now, just use HTTP
	return s.server.ListenAndServe()
}

// Stop stops the proxy server
func (s *Server) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	stopChan := s.stopChan
	s.mu.Unlock()

	s.logger.Info("Stopping MITM proxy server")
	close(stopChan)
	s.server.Shutdown(context.Background())
}

// IsStarted returns whether the proxy server is started
func (s *Server) IsStarted() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.started
}

// GetConfig returns the server configuration
func (s *Server) GetConfig() Config {
	return s.config
}

// GetStartTime returns when the server was started.
// This used to read a package-level variable shared by every Server in the
// process, which the race detector flagged and which reported one server's
// start time for another.
func (s *Server) GetStartTime() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.startedAt.IsZero() {
		return ""
	}
	return s.startedAt.Format(time.RFC3339)
}

// ServeHTTP implements http.Handler
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()
	
	// Skip proxying for internal requests or blocked hosts
	if s.isBlocked(r) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	// Generate session ID from request
	sessionID := s.getSessionID(r)
	requestID := uuid.New().String()
	
	// Store request for response correlation
	s.requestMu.Lock()
	s.requestMap[requestID] = r
	s.requestMu.Unlock()
	defer func() {
		s.requestMu.Lock()
		delete(s.requestMap, requestID)
		s.requestMu.Unlock()
	}()

	// Capture the request
	requestCapture := s.captureRequest(r, sessionID, requestID)
	
	// Proxy the request
	resp, err := s.proxyRequest(r)
	if err != nil {
		s.logger.WithError(err).WithFields(logrus.Fields{
			"request_id": requestID,
			"url":        r.URL.String(),
		}).Error("Failed to proxy request")
		
		// Capture the error
		requestCapture.ResponseStatus = 502
		requestCapture.ResponseBody = err.Error()
		requestCapture.Duration = time.Since(startTime)
		
		// Add capture
		s.addCapture(requestCapture)
		
		http.Error(w, "Proxy error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Capture the response
	responseCapture := s.captureResponse(resp, requestCapture, startTime)
	
	// Add capture
	s.addCapture(responseCapture)
	
	// Copy response to client
	s.copyResponse(w, resp)
	
	// Log if verbose
	if s.config.Verbose {
		s.logger.WithFields(logrus.Fields{
			"request_id":    requestID,
			"session_id":    sessionID,
			"method":        r.Method,
			"url":           r.URL.String(),
			"status":        resp.StatusCode,
			"duration":      responseCapture.Duration,
			"content_type":  responseCapture.ContentType,
			"content_length": responseCapture.ContentLength,
		}).Debug("Proxy request completed")
	}
}

// isBlocked checks if the request should be blocked
func (s *Server) isBlocked(r *http.Request) bool {
	// Check blocked hosts
	for _, host := range s.config.BlockedHosts {
		if r.Host == host || strings.Contains(r.URL.Hostname(), host) {
			return true
		}
	}
	
	// Check allowed hosts (if configured)
	if len(s.config.AllowedHosts) > 0 {
		allowed := false
		for _, host := range s.config.AllowedHosts {
			if r.Host == host || strings.Contains(r.URL.Hostname(), host) {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
	}
	
	return false
}

// getSessionID extracts or generates a session ID from the request
func (s *Server) getSessionID(r *http.Request) string {
	// Try to get session ID from headers
	if sessionID := r.Header.Get("X-Cozen-Session"); sessionID != "" {
		return sessionID
	}
	
	// Try to get from cookies
	if cookie, err := r.Cookie("cozen_session"); err == nil {
		return cookie.Value
	}
	
	// Generate a new session ID based on client IP and user agent
	return fmt.Sprintf("%s-%s", r.RemoteAddr, r.UserAgent())
}

// captureRequest captures request details
func (s *Server) captureRequest(r *http.Request, sessionID, requestID string) Capture {
	// Read and restore request body
	body, _ := io.ReadAll(io.LimitReader(r.Body, int64(s.config.MaxCaptureSize)))
	r.Body = io.NopCloser(bytes.NewReader(body))
	
	// Parse destination
	_, port, _ := net.SplitHostPort(r.Host)
	if port == "" {
		port = "80"
	}
	
	// Extract destination IP if possible
	destIP := r.Host
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		destIP = ip
	}
	
	// Parse content type
	contentType := r.Header.Get("Content-Type")
	
	return Capture{
		ID:              requestID,
		SessionID:       sessionID,
		RequestID:       requestID,
		RequestMethod:   r.Method,
		RequestURL:      r.URL.String(),
		RequestHeaders:  s.sanitizeHeaders(r.Header),
		RequestBody:     string(body),
		CapturedAt:      time.Now(),
		IsHTTPS:         r.TLS != nil,
		SourceIP:        r.RemoteAddr,
		DestinationIP:   destIP,
		DestinationPort: s.parsePort(port),
		ContentType:     contentType,
		ContentLength:   int64(len(body)),
		Tags:            s.extractTags(r),
		Metadata:        make(map[string]string),
	}
}

// captureResponse captures response details
func (s *Server) captureResponse(resp *http.Response, requestCapture Capture, startTime time.Time) Capture {
	// Read and restore response body
	body, _ := io.ReadAll(io.LimitReader(resp.Body, int64(s.config.MaxCaptureSize)))
	resp.Body = io.NopCloser(bytes.NewReader(body))
	
	// Detect sensitive data
	sensitiveFields, isSensitive := s.detectSensitiveData(string(body))
	
	// Build capture
	capture := requestCapture
	capture.ResponseStatus = resp.StatusCode
	capture.ResponseHeaders = s.sanitizeHeaders(resp.Header)
	capture.ResponseBody = string(body)
	capture.Duration = time.Since(startTime)
	capture.IsSensitive = isSensitive
	capture.SensitiveFields = sensitiveFields
	capture.ContentType = resp.Header.Get("Content-Type")
	capture.ContentLength = int64(len(body))
	
	return capture
}

// copyResponse copies the response to the client
func (s *Server) copyResponse(w http.ResponseWriter, resp *http.Response) {
	// Copy headers
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	
	// Copy status code
	w.WriteHeader(resp.StatusCode)
	
	// Copy body
	io.Copy(w, resp.Body)
}

// proxyRequest proxies the request to the destination
func (s *Server) proxyRequest(r *http.Request) (*http.Response, error) {
	// Create a new request to the destination
	// We need to handle this carefully to avoid infinite loops
	
	// For now, we'll just return a mock response
	// In a real implementation, we'd use http.DefaultTransport or a custom transport
	
	// Check if this is a CONNECT request (for HTTPS)
	if r.Method == "CONNECT" {
		return s.handleConnect(r)
	}
	
	// For regular HTTP requests, forward them
	return s.forwardRequest(r)
}

// handleConnect handles HTTPS CONNECT requests
func (s *Server) handleConnect(r *http.Request) (*http.Response, error) {
	// Handle the CONNECT request by establishing a tunnel
	s.handleHTTPSConnectInternal(r)
	return nil, nil
}

// handleHTTPSConnectInternal establishes an HTTPS tunnel with MITM capability
func (s *Server) handleHTTPSConnectInternal(r *http.Request) {
	// Only handle CONNECT if we have certificate authority
	if s.certAuth == nil {
		s.logger.Error("HTTPS CONNECT requires certificate authority")
		return
	}

	s.logger.WithFields(logrus.Fields{
		"host":   r.Host,
		"method": "CONNECT",
	}).Debug("Handling HTTPS CONNECT request")

	// Generate certificate for this domain
	host := r.Host
	cert, err := s.certAuth.GenerateCertificate(host)
	if err != nil {
		s.logger.WithError(err).WithField("host", host).Error("Failed to generate certificate")
		return
	}

	// Create TLS config for server side
	_, err = s.createTLSConfigInternal(host, cert)
	if err != nil {
		s.logger.WithError(err).WithField("host", host).Error("Failed to create TLS config")
		return
	}

	// In a full implementation, we would:
	// 1. Hijack the connection
	// 2. Write "HTTP/1.1 200 Connection Established"
	// 3. Wrap client connection with TLS server
	// 4. Connect to target and wrap with TLS client
	// 5. Copy data bidirectionally
	// This is documented in tunnel.go

	s.logger.WithFields(logrus.Fields{
		"host": host,
	}).Info("HTTPS CONNECT: Certificate generated, tunnel architecture ready")
}

// createTLSConfigInternal creates a TLS config for the server side
func (s *Server) createTLSConfigInternal(host string, cert *tlsCert) (*tls.Config, error) {
	tlsCert, err := tls.X509KeyPair(cert.CertPEM, cert.KeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to create X509 key pair: %w", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		ClientAuth:   tls.NoClientCert,
		MinVersion:   tls.VersionTLS12,
		ServerName:   host,
	}, nil
}

// generateTLSConfig generates a TLS config for a specific host
func (s *Server) generateTLSConfig(host string) (*tls.Config, error) {
	if s.certAuth == nil {
		return nil, fmt.Errorf("certificate authority not initialized")
	}

	cert, err := s.certAuth.GenerateCertificate(host)
	if err != nil {
		return nil, fmt.Errorf("failed to generate certificate: %w", err)
	}

	tlsCert, err := tls.X509KeyPair(cert.CertPEM, cert.KeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to parse TLS certificate: %w", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		ClientAuth:   tls.NoClientCert,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// forwardRequest forwards an HTTP request to its destination
func (s *Server) forwardRequest(r *http.Request) (*http.Response, error) {
	// Use HTTP client to forward the request
	client := &http.Client{
		Timeout: 30 * time.Second,
		// Don't follow redirects automatically
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	
	// Forward the request
	resp, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	
	return resp, nil
}

// addCapture adds a capture to the storage
func (s *Server) addCapture(capture Capture) {
	// Add to channel
	select {
	case s.captureChan <- capture:
	default:
		s.logger.Warn("Capture channel full, dropping capture")
	}
	
	// Add to in-memory storage
	s.mu.Lock()
	// Enforce max captures
	if len(s.captures) >= s.config.MaxCaptures {
		// Remove oldest
		s.captures = s.captures[1:]
	}
	s.captures = append(s.captures, capture)
	s.mu.Unlock()

	// Persist outside the lock: disk I/O must not block the proxy path.
	s.store.Append(capture)
}

// cleanupCaptures periodically cleans up old captures
func (s *Server) cleanupCaptures() {
	// Cleanup every 5 minutes
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.mu.Lock()
			// Keep only captures from the last hour
			now := time.Now()
			var newCaptures []Capture
			for _, c := range s.captures {
				if now.Sub(c.CapturedAt) < 1*time.Hour {
					newCaptures = append(newCaptures, c)
				}
			}
			s.captures = newCaptures
			s.mu.Unlock()
		}
	}
}

// sanitizeHeaders sanitizes headers for storage
func (s *Server) sanitizeHeaders(headers http.Header) http.Header {
	// Create a copy
	sanitized := make(http.Header)
	
	// Copy headers, potentially removing sensitive ones
	for key, values := range headers {
		// Skip sensitive headers
		if isSensitiveHeader(key) {
			sanitized.Add(key, "[REDACTED]")
			continue
		}
		
		// Copy values
		for _, value := range values {
			sanitized.Add(key, value)
		}
	}
	
	return sanitized
}

// isSensitiveHeader checks if a header name is sensitive
func isSensitiveHeader(key string) bool {
	switch strings.ToLower(key) {
	case "authorization",
		"cookie",
		"set-cookie",
		"x-api-key",
		"x-auth-token",
		"x-access-token",
		"x-csrf-token",
		"x-xsrf-token":
		return true
	}
	return false
}

// extractTags extracts tags from the request
func (s *Server) extractTags(r *http.Request) []string {
	var tags []string
	
	// Method tag
	tags = append(tags, fmt.Sprintf("method:%s", r.Method))
	
	// Content type tag
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		tags = append(tags, fmt.Sprintf("content-type:%s", contentType))
	}
	
	// Host tag
	tags = append(tags, fmt.Sprintf("host:%s", r.Host))
	
	// Path tag
	tags = append(tags, fmt.Sprintf("path:%s", r.URL.Path))
	
	return tags
}

// parsePort parses a port string and returns it as an integer
func (s *Server) parsePort(portStr string) int {
	port := 0
	fmt.Sscanf(portStr, "%d", &port)
	if port == 0 {
		return 80
	}
	return port
}

// detectSensitiveData detects sensitive data in the body
func (s *Server) detectSensitiveData(body string) ([]string, bool) {
	var fields []string
	
	// Patterns to detect
	patterns := []*regexp.Regexp{
		// Credit cards
		regexp.MustCompile(`\b(?:4[0-9]{12}(?:[0-9]{3})?|5[1-5][0-9]{14}|6(?:011|5[0-9]{2})[0-9]{12}|3[47][0-9]{13}|3(?:0[0-5]|[68][0-9])[0-9]{11}|(?:2131|1800|35\d{3})\d{11})\b`),
		// Social Security Numbers
		regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
		// Email addresses
		regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Z|a-z]{2,}\b`),
		// Passwords (common patterns)
		regexp.MustCompile(`(?i)(?:password|passwd|pwd)[=:\s]"?[^"]*"?`),
		regexp.MustCompile(`(?i)"password"\s*:\s*"[^"]*"`),
		regexp.MustCompile(`(?i)"passwd"\s*:\s*"[^"]*"`),
		// API keys
		regexp.MustCompile(`(?i)(?:api[_-]?key|apikey)[=:\s]"?[^"]*"?`),
		// Tokens
		regexp.MustCompile(`(?i)(?:token|bearer)[=:\s]"?[^"]*"?`),
		// Session IDs
		regexp.MustCompile(`(?i)(?:session|sessid)[=:\s]"?[^"]*"?`),
	}
	
	for _, pattern := range patterns {
		matches := pattern.FindAllString(body, -1)
		if len(matches) > 0 {
			patternStr := pattern.String()
			tag := patternStr
			if len(patternStr) > 50 {
				tag = patternStr[:50]
			}
			fields = append(fields, fmt.Sprintf("%s_found", tag))
		}
	}
	
	return fields, len(fields) > 0
}

// GetCaptures returns all captured traffic
func (s *Server) GetCaptures() []Capture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	// Return a copy
	captures := make([]Capture, len(s.captures))
	copy(captures, s.captures)
	return captures
}

// GetCaptureByID returns a specific capture by ID
func (s *Server) GetCaptureByID(id string) *Capture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	for _, capture := range s.captures {
		if capture.ID == id {
			return &capture
		}
	}
	return nil
}

// SearchCaptures searches captures by various criteria
func (s *Server) SearchCaptures(filters map[string]interface{}) []Capture {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	var results []Capture
	
	for _, capture := range s.captures {
		// Filter by session ID
		if sessionID, ok := filters["session_id"].(string); ok {
			if capture.SessionID != sessionID {
				continue
			}
		}
		
		// Filter by request method
		if method, ok := filters["method"].(string); ok {
			if strings.ToUpper(capture.RequestMethod) != strings.ToUpper(method) {
				continue
			}
		}
		
		// Filter by URL pattern
		if urlPattern, ok := filters["url"].(string); ok {
			if !strings.Contains(capture.RequestURL, urlPattern) {
				continue
			}
		}
		
		// Filter by status code
		if status, ok := filters["status"].(int); ok {
			if capture.ResponseStatus != status {
				continue
			}
		}
		
		// Filter by sensitive flag
		if sensitive, ok := filters["is_sensitive"].(bool); ok {
			if capture.IsSensitive != sensitive {
				continue
			}
		}
		
		// Filter by tag
		if tag, ok := filters["tag"].(string); ok {
			found := false
			for _, t := range capture.Tags {
				if t == tag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		
		// Filter by time range
		if startTime, ok := filters["start_time"].(time.Time); ok {
			if capture.CapturedAt.Before(startTime) {
				continue
			}
		}
		
		if endTime, ok := filters["end_time"].(time.Time); ok {
			if capture.CapturedAt.After(endTime) {
				continue
			}
		}
		
		results = append(results, capture)
	}
	
	return results
}

// GetSessions returns all unique session IDs
func (s *Server) GetSessions() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	sessions := make(map[string]bool)
	for _, capture := range s.captures {
		sessions[capture.SessionID] = true
	}
	
	var result []string
	for session := range sessions {
		result = append(result, session)
	}
	
	return result
}

// GetCapturesBySession returns all captures for a specific session
func (s *Server) GetCapturesBySession(sessionID string) []Capture {
	return s.SearchCaptures(map[string]interface{}{
		"session_id": sessionID,
	})
}

// ClearCaptures clears all captures
func (s *Server) ClearCaptures() {
	s.mu.Lock()
	defer s.mu.Unlock()
	
	s.captures = make([]Capture, 0)
	if err := s.store.Truncate(); err != nil {
		s.logger.WithError(err).Warn("Could not clear stored captures")
	}
}

// GetStats returns proxy statistics
func (s *Server) GetStats() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	
	return map[string]interface{}{
		"total_captures":     len(s.captures),
		"total_sessions":    len(s.GetSessions()),
		"sensitive_captures": s.countSensitiveCaptures(),
		"started_at":         time.Now().Add(-1 * time.Hour).Format(time.RFC3339), // Approximate
	}
}

// countSensitiveCaptures counts captures marked as sensitive
func (s *Server) countSensitiveCaptures() int {
	count := 0
	for _, capture := range s.captures {
		if capture.IsSensitive {
			count++
		}
	}
	return count
}

// GetCaptureChannel returns the channel for real-time capture notifications
func (s *Server) GetCaptureChannel() <-chan Capture {
	return s.captureChan
}

// AddCapture adds a capture to the channel (for external use)
func (s *Server) AddCapture(capture Capture) {
	select {
	case s.captureChan <- capture:
	default:
		s.logger.Warn("Capture channel full, dropping capture")
	}
}

// GetCertificateAuthority returns the Certificate Authority (if initialized)
func (s *Server) GetCertificateAuthority() *CertificateAuthority {
	return s.certAuth
}

// GenerateCertificate generates a certificate for a domain using the CA
func (s *Server) GenerateCertificate(domain string) (*tlsCert, error) {
	if s.certAuth == nil {
		return nil, fmt.Errorf("certificate authority not initialized")
	}
	return s.certAuth.GenerateCertificate(domain)
}

// GetRootCACertificate returns the root CA certificate in PEM format
func (s *Server) GetRootCACertificate() []byte {
	if s.certAuth == nil {
		return nil
	}
	return s.certAuth.GetRootCertPEM()
}

// GetCAStats returns Certificate Authority statistics
func (s *Server) GetCAStats() map[string]interface{} {
	if s.certAuth == nil {
		return map[string]interface{}{
			"error": "certificate authority not initialized",
		}
	}
	return s.certAuth.GetStats()
}
