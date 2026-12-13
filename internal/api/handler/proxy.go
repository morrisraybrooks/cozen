package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/proxy"
)

// ProxyHandler handles HTTP requests related to the MITM proxy
type ProxyHandler struct {
	ProxyServer *proxy.Server
	logger      *logrus.Entry
}

// NewProxyHandler creates a new proxy handler
func NewProxyHandler(proxyServer *proxy.Server) *ProxyHandler {
	return &ProxyHandler{
		ProxyServer: proxyServer,
		logger:      logrus.WithField("handler", "proxy"),
	}
}

// RegisterRoutes registers proxy-related routes
func (h *ProxyHandler) RegisterRoutes(router *mux.Router) {
	// Proxy status and configuration
	router.HandleFunc("/proxy", h.GetProxyStatus).Methods("GET")
	router.HandleFunc("/proxy/config", h.GetProxyConfig).Methods("GET")
	router.HandleFunc("/proxy/config", h.UpdateProxyConfig).Methods("POST")

	// Certificate Authority
	router.HandleFunc("/proxy/ca", h.GetCACert).Methods("GET")
	router.HandleFunc("/proxy/ca/stats", h.GetCAStats).Methods("GET")

	// Captures
	router.HandleFunc("/proxy/captures", h.ListCaptures).Methods("GET")
	// "search" is a literal path and must be registered before the {id}
	// wildcard, or mux matches it as a capture with id="search".
	router.HandleFunc("/proxy/captures/search", h.SearchCaptures).Methods("GET")
	router.HandleFunc("/proxy/captures/{id}", h.GetCapture).Methods("GET")
	router.HandleFunc("/proxy/captures", h.ClearCaptures).Methods("DELETE")

	// Capture by session
	router.HandleFunc("/proxy/sessions", h.ListSessions).Methods("GET")
	router.HandleFunc("/proxy/sessions/{session_id}/captures", h.GetCapturesBySession).Methods("GET")

	// Statistics
	router.HandleFunc("/proxy/stats", h.GetProxyStats).Methods("GET")

	// Actions
	router.HandleFunc("/proxy/start", h.StartProxy).Methods("POST")
	router.HandleFunc("/proxy/stop", h.StopProxy).Methods("POST")
	router.HandleFunc("/proxy/restart", h.RestartProxy).Methods("POST")
}

// GetProxyStatus returns the current status of the proxy
func (h *ProxyHandler) GetProxyStatus(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error":   "Proxy server not initialized",
			"status":  "not_initialized",
		})
		return
	}

	// Check if proxy is started
	status := "stopped"
	if h.ProxyServer.IsStarted() {
		status = "running"
	}

	response := map[string]interface{}{
		"status":      status,
		"host":        h.ProxyServer.GetConfig().Host,
		"port":        h.ProxyServer.GetConfig().Port,
		"https":       h.ProxyServer.GetConfig().EnableHTTPS,
		"captures":    len(h.ProxyServer.GetCaptures()),
		"sessions":    len(h.ProxyServer.GetSessions()),
		"started_at":  h.ProxyServer.GetStartTime(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetProxyConfig returns the proxy configuration
func (h *ProxyHandler) GetProxyConfig(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	config := h.ProxyServer.GetConfig()

	response := map[string]interface{}{
		"host":            config.Host,
		"port":            config.Port,
		"enable_https":    config.EnableHTTPS,
		"generate_certs":  config.GenerateCerts,
		"cert_dir":        config.CertDir,
		"storage_path":    config.StoragePath,
		"max_capture_size": config.MaxCaptureSize,
		"max_captures":    config.MaxCaptures,
		"allowed_hosts":   config.AllowedHosts,
		"blocked_hosts":   config.BlockedHosts,
		"verbose":         config.Verbose,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// UpdateProxyConfig updates the proxy configuration
func (h *ProxyHandler) UpdateProxyConfig(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	var update struct {
		Port            *int    `json:"port,omitempty"`
		EnableHTTPS     *bool   `json:"enable_https,omitempty"`
		GenerateCerts   *bool   `json:"generate_certs,omitempty"`
		CertDir         *string `json:"cert_dir,omitempty"`
		StoragePath     *string `json:"storage_path,omitempty"`
		MaxCaptureSize  *int    `json:"max_capture_size,omitempty"`
		MaxCaptures     *int    `json:"max_captures,omitempty"`
		AllowedHosts    *[]string `json:"allowed_hosts,omitempty"`
		BlockedHosts    *[]string `json:"blocked_hosts,omitempty"`
		Verbose        *bool   `json:"verbose,omitempty"`
	}

	// Handle empty body
	if r.Body != nil {
		defer r.Body.Close()
		if err := json.NewDecoder(r.Body).Decode(&update); err != nil && err != io.EOF {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"error": "Invalid request body",
			})
			return
		}
	}

	// Note: Configuration updates would require restarting the server
	// For now, we'll just acknowledge the update
	h.logger.Info("Proxy configuration update requested (requires restart to take effect)")

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Configuration update requested. Restart proxy to apply changes.",
	})
}

// GetCACert returns the root CA certificate
func (h *ProxyHandler) GetCACert(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	caCert := h.ProxyServer.GetRootCACertificate()
	if len(caCert) == 0 {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Root CA certificate not available",
		})
		return
	}

	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", "attachment; filename=cozen-root-ca.crt")
	w.Write(caCert)
}

// GetCAStats returns Certificate Authority statistics
func (h *ProxyHandler) GetCAStats(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	stats := h.ProxyServer.GetCAStats()
	if stats == nil {
		stats = map[string]interface{}{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

// ListCaptures returns all captured traffic
func (h *ProxyHandler) ListCaptures(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	captures := h.ProxyServer.GetCaptures()

	// Convert to serializable format
	response := make([]map[string]interface{}, 0, len(captures))
	for _, c := range captures {
		response = append(response, map[string]interface{}{
			"id":               c.ID,
			"session_id":       c.SessionID,
			"request_id":      c.RequestID,
			"request_method":  c.RequestMethod,
			"request_url":     c.RequestURL,
			"response_status": c.ResponseStatus,
			"is_https":        c.IsHTTPS,
			"source_ip":       c.SourceIP,
			"destination_ip":  c.DestinationIP,
			"destination_port": c.DestinationPort,
			"content_type":    c.ContentType,
			"content_length":  c.ContentLength,
			"duration":        c.Duration.String(),
			"is_sensitive":    c.IsSensitive,
			"sensitive_fields": c.SensitiveFields,
			"tags":            c.Tags,
			"captured_at":    c.CapturedAt.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetCapture returns a specific capture by ID
func (h *ProxyHandler) GetCapture(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	capture := h.ProxyServer.GetCaptureByID(id)
	if capture == nil {
		http.NotFound(w, r)
		return
	}

	response := map[string]interface{}{
		"id":                capture.ID,
		"session_id":        capture.SessionID,
		"request_id":       capture.RequestID,
		"request_method":   capture.RequestMethod,
		"request_url":      capture.RequestURL,
		"request_headers":   capture.RequestHeaders,
		"request_body":     capture.RequestBody,
		"response_status":  capture.ResponseStatus,
		"response_headers":  capture.ResponseHeaders,
		"response_body":    capture.ResponseBody,
		"is_https":         capture.IsHTTPS,
		"source_ip":        capture.SourceIP,
		"destination_ip":   capture.DestinationIP,
		"destination_port":  capture.DestinationPort,
		"content_type":     capture.ContentType,
		"content_length":   capture.ContentLength,
		"duration":         capture.Duration.String(),
		"is_sensitive":     capture.IsSensitive,
		"sensitive_fields": capture.SensitiveFields,
		"tags":             capture.Tags,
		"metadata":         capture.Metadata,
		"captured_at":     capture.CapturedAt.Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// SearchCaptures searches captures by various criteria
func (h *ProxyHandler) SearchCaptures(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	// Parse query parameters
	query := r.URL.Query()
	
	filters := make(map[string]interface{})
	
	if sessionID := query.Get("session_id"); sessionID != "" {
		filters["session_id"] = sessionID
	}
	if method := query.Get("method"); method != "" {
		filters["method"] = method
	}
	if url := query.Get("url"); url != "" {
		filters["url"] = url
	}
	if statusStr := query.Get("status"); statusStr != "" {
		var status int
		fmt.Sscanf(statusStr, "%d", &status)
		if status > 0 {
			filters["status"] = status
		}
	}
	if sensitive := query.Get("is_sensitive"); sensitive != "" {
		filters["is_sensitive"] = sensitive == "true"
	}
	if tag := query.Get("tag"); tag != "" {
		filters["tag"] = tag
	}

	captures := h.ProxyServer.SearchCaptures(filters)

	// Convert to serializable format
	response := make([]map[string]interface{}, 0, len(captures))
	for _, c := range captures {
		response = append(response, map[string]interface{}{
			"id":               c.ID,
			"session_id":       c.SessionID,
			"request_id":      c.RequestID,
			"request_method":  c.RequestMethod,
			"request_url":     c.RequestURL,
			"response_status": c.ResponseStatus,
			"is_https":        c.IsHTTPS,
			"is_sensitive":    c.IsSensitive,
			"captured_at":    c.CapturedAt.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// ClearCaptures clears all captures
func (h *ProxyHandler) ClearCaptures(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	h.ProxyServer.ClearCaptures()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "All captures cleared",
	})
}

// ListSessions returns all unique session IDs
func (h *ProxyHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	sessions := h.ProxyServer.GetSessions()
	// A nil slice marshals to JSON null, and the console calls .map() on
	// this, so always send an array.
	if sessions == nil {
		sessions = []string{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"sessions": sessions,
		"count":   len(sessions),
	})
}

// GetCapturesBySession returns all captures for a specific session
func (h *ProxyHandler) GetCapturesBySession(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	sessionID := vars["session_id"]

	captures := h.ProxyServer.GetCapturesBySession(sessionID)

	// Convert to serializable format
	response := make([]map[string]interface{}, 0, len(captures))
	for _, c := range captures {
		response = append(response, map[string]interface{}{
			"id":               c.ID,
			"session_id":       c.SessionID,
			"request_id":      c.RequestID,
			"request_method":  c.RequestMethod,
			"request_url":     c.RequestURL,
			"response_status": c.ResponseStatus,
			"is_https":        c.IsHTTPS,
			"is_sensitive":    c.IsSensitive,
			"captured_at":    c.CapturedAt.Format(time.RFC3339),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetProxyStats returns proxy statistics
func (h *ProxyHandler) GetProxyStats(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	stats := h.ProxyServer.GetStats()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

// StartProxy starts the proxy server
func (h *ProxyHandler) StartProxy(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	// Start in a goroutine since Start() is blocking
	go func() {
		if err := h.ProxyServer.Start(); err != nil {
			h.logger.WithError(err).Error("Failed to start proxy server")
		}
	}()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Proxy server starting...",
	})
}

// StopProxy stops the proxy server
func (h *ProxyHandler) StopProxy(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	h.ProxyServer.Stop()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Proxy server stopped",
	})
}

// RestartProxy restarts the proxy server
func (h *ProxyHandler) RestartProxy(w http.ResponseWriter, r *http.Request) {
	if h.ProxyServer == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Proxy server not initialized",
		})
		return
	}

	h.ProxyServer.Stop()
	
	// Start in a goroutine since Start() is blocking
	go func() {
		if err := h.ProxyServer.Start(); err != nil {
			h.logger.WithError(err).Error("Failed to restart proxy server")
		}
	}()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Proxy server restarting...",
	})
}
