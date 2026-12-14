// Package middleware provides HTTP middleware for the Cozen API
package middleware

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/sirupsen/logrus"
)

// CORSConfig holds CORS configuration
type CORSConfig struct {
	// Allowed origins (empty = all)
	AllowedOrigins []string
	// Allowed methods
	AllowedMethods []string
	// Allowed headers
	AllowedHeaders []string
	// Exposed headers
	ExposedHeaders []string
	// Allow credentials
	AllowCredentials bool
	// Max age for preflight cache
	MaxAge int
	// Enable CORS
	Enabled bool
}

// DefaultCORSConfig returns default CORS configuration
// In development, allows all origins. In production, should be configured.
func DefaultCORSConfig() *CORSConfig {
	// Check if we're in development mode (no COZEN_ALLOWED_ORIGINS set)
	allowedOrigins := []string{""} // Empty string means allow all
	if origins := os.Getenv("COZEN_ALLOWED_ORIGINS"); origins != "" {
		allowedOrigins = strings.Split(origins, ",")
	}

	return &CORSConfig{
		AllowedOrigins: allowedOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"},
		AllowedHeaders: []string{
			"Authorization", "Content-Type", "X-API-Key", "X-Requested-With", "Accept",
		},
		ExposedHeaders: []string{"Authorization", "X-API-Key"},
		AllowCredentials: true,
		MaxAge:          86400, // 24 hours
		Enabled:         true,
	}
}

// CORMiddleware creates a CORS middleware
func CORMiddleware(config *CORSConfig) func(http.Handler) http.Handler {
	if !config.Enabled {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Handle preflight requests
			if r.Method == "OPTIONS" {
				handlePreflight(w, r, config)
				return
			}

			// Set CORS headers for actual requests
			origin := r.Header.Get("Origin")
			if origin != "" && isOriginAllowed(origin, config) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", strBool(config.AllowCredentials))
				if len(config.ExposedHeaders) > 0 {
					w.Header().Set("Access-Control-Expose-Headers", strings.Join(config.ExposedHeaders, ", "))
				}
			}

			// Add Vary header
			w.Header().Set("Vary", "Origin")

			next.ServeHTTP(w, r)
		})
	}
}

// handlePreflight handles OPTIONS requests
func handlePreflight(w http.ResponseWriter, r *http.Request, config *CORSConfig) {
	origin := r.Header.Get("Origin")
	
	if origin == "" {
		// No Origin header, not a CORS request
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if !isOriginAllowed(origin, config) {
		logrus.WithField("origin", origin).Warn("CORS preflight: origin not allowed")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", strings.Join(config.AllowedMethods, ", "))
	w.Header().Set("Access-Control-Allow-Headers", strings.Join(config.AllowedHeaders, ", "))
	w.Header().Set("Access-Control-Allow-Credentials", strBool(config.AllowCredentials))
	w.Header().Set("Access-Control-Max-Age", strconv.Itoa(config.MaxAge))
	w.Header().Set("Vary", "Origin")

	w.WriteHeader(http.StatusNoContent)
}

// isOriginAllowed checks if an origin is allowed
func isOriginAllowed(origin string, config *CORSConfig) bool {
	// Allow all if no specific origins configured
	if len(config.AllowedOrigins) == 0 || (len(config.AllowedOrigins) == 1 && config.AllowedOrigins[0] == "") {
		return true
	}

	for _, allowed := range config.AllowedOrigins {
		if allowed == origin {
			return true
		}
	}

	return false
}

// strBool converts a boolean to "true" or "false"
func strBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
