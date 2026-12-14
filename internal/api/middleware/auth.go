// Package middleware provides HTTP middleware for the Cozen API
package middleware

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sirupsen/logrus"
)

// AuthConfig holds authentication configuration
type AuthConfig struct {
	// JWT secret key for signing tokens
	JWTSecret string
	// Token expiration time
	TokenExpiration time.Duration
	// Refresh token expiration time
	RefreshExpiration time.Duration
	// API key for service-to-service authentication
	APIKeys map[string]bool
	// Enable API key authentication
	EnableAPIKeys bool
	// Enable JWT authentication
	EnableJWT bool
}

// DefaultJWTSecret is the fallback signing key. It is public knowledge: any
// token signed with it can be forged by anyone holding this source. Set
// COZEN_JWT_SECRET to replace it.
const DefaultJWTSecret = "cozen-default-secret-change-me"

// jwtSecretFromEnv returns the configured signing key.
//
// k8s/cozen-deployment.yaml has always injected JWT_SECRET, but nothing read
// it, so every deployment signed tokens with the built-in default.
func jwtSecretFromEnv() string {
	for _, key := range []string{"COZEN_JWT_SECRET", "JWT_SECRET"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}

	logrus.Warn("No COZEN_JWT_SECRET set; signing tokens with the built-in " +
		"default key, which is public. Do not expose this server.")
	return DefaultJWTSecret
}

// DefaultAuthConfig returns a default authentication configuration
func DefaultAuthConfig() *AuthConfig {
	return &AuthConfig{
		JWTSecret:          jwtSecretFromEnv(),
		TokenExpiration:   24 * time.Hour,
		RefreshExpiration: 7 * 24 * time.Hour,
		APIKeys:            make(map[string]bool),
		EnableAPIKeys:      true,
		EnableJWT:          true,
	}
}

// Claims represents JWT claims
type Claims struct {
	// User ID
	UserID string `json:"user_id"`
	// Username
	Username string `json:"username"`
	// User roles
	Roles []string `json:"roles"`
	// Is admin
	IsAdmin bool `json:"is_admin"`
	// Token type
	TokenType string `json:"token_type"`
	
	// Standard JWT claims
	jwt.RegisteredClaims
}

// UserInfo represents authenticated user information
type UserInfo struct {
	ID       string
	Username string
	Roles    []string
	IsAdmin  bool
}

// contextKey is a custom type for context keys to avoid collisions
type contextKey string

const (
	userInfoKey contextKey = "user_info"
)

// AuthMiddleware creates a new authentication middleware
func AuthMiddleware(config *AuthConfig) func(http.Handler) http.Handler {
	logger := logrus.WithField("component", "auth_middleware")
	
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip authentication for health checks and public endpoints
			if isPublicEndpoint(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// Try API key authentication first
			if config.EnableAPIKeys {
				if userInfo, ok := authenticateWithAPIKey(r, config); ok {
					// Add user info to request context
					ctx := context.WithValue(r.Context(), userInfoKey, userInfo)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			// Try JWT authentication
			if config.EnableJWT {
				if userInfo, ok := authenticateWithJWT(r, config); ok {
					// Add user info to request context
					ctx := context.WithValue(r.Context(), userInfoKey, userInfo)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			// No valid authentication
			logger.WithFields(logrus.Fields{
				"path": r.URL.Path,
				"method": r.Method,
			}).Warn("Authentication failed")

			w.Header().Set("WWW-Authenticate", "Bearer realm=\"Cozen API\"")
			http.Error(w, `{"error": "Unauthorized", "message": "Authentication required"}`, http.StatusUnauthorized)
		})
	}
}

// isPublicEndpoint checks if the endpoint is public (no auth required)
func isPublicEndpoint(path string) bool {
	// Exact matches first
	switch path {
	case "/api/health",
		"/api/ws/health",
		"/api/auth/login",
		"/api/auth/refresh",
		"/api/auth/logout":
		return true
	}
	
	// Prefix matches
	if strings.HasPrefix(path, "/console/") || path == "/console" {
		return true
	}
	
	if path == "/" {
		return true
	}
	
	return false
}

// authenticateWithAPIKey authenticates using API key
func authenticateWithAPIKey(r *http.Request, config *AuthConfig) (*UserInfo, bool) {
	// Check Authorization header
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		apiKey := strings.TrimPrefix(authHeader, "Bearer ")
		if config.APIKeys[apiKey] {
			// API key is valid - return a generic service user
			return &UserInfo{
				ID:       "service-user",
				Username: "service",
				Roles:    []string{"service"},
				IsAdmin:  false,
			}, true
		}
	}
	
	// Check X-API-Key header
	if apiKey := r.Header.Get("X-API-Key"); apiKey != "" {
		if config.APIKeys[apiKey] {
			return &UserInfo{
				ID:       "service-user",
				Username: "service",
				Roles:    []string{"service"},
				IsAdmin:  false,
			}, true
		}
	}
	
	return nil, false
}

// authenticateWithJWT authenticates using JWT token
func authenticateWithJWT(r *http.Request, config *AuthConfig) (*UserInfo, bool) {
	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return nil, false
	}

	tokenString := strings.TrimPrefix(authHeader, "Bearer ")
	
	// Parse token
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// Validate signing method
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(config.JWTSecret), nil
	})
	
	if err != nil {
		return nil, false
	}
	
	// Validate token
	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return &UserInfo{
			ID:       claims.UserID,
			Username: claims.Username,
			Roles:    claims.Roles,
			IsAdmin:  claims.IsAdmin,
		}, true
	}
	
	return nil, false
}

// WithUserInfo adds user info to the request context
func WithUserInfo(ctx context.Context, userInfo *UserInfo) context.Context {
	return context.WithValue(ctx, userInfoKey, userInfo)
}

// GetUserInfo retrieves user info from the request context
func GetUserInfo(r *http.Request) (*UserInfo, bool) {
	userInfo, ok := r.Context().Value(userInfoKey).(*UserInfo)
	return userInfo, ok
}

// GenerateJWTToken generates a new JWT token for a user
func GenerateJWTToken(userID, username string, roles []string, isAdmin bool, config *AuthConfig) (string, error) {
	claims := Claims{
		UserID:    userID,
		Username:  username,
		Roles:     roles,
		IsAdmin:   isAdmin,
		TokenType: "access",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(config.TokenExpiration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    "cozen",
		},
	}
	
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(config.JWTSecret))
}

// GenerateRefreshToken generates a new refresh token
func GenerateRefreshToken(userID, username string, config *AuthConfig) (string, error) {
	claims := Claims{
		UserID:    userID,
		Username:  username,
		TokenType: "refresh",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(config.RefreshExpiration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    "cozen",
		},
	}
	
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(config.JWTSecret))
}

// ValidateToken validates a JWT token and returns claims
func ValidateToken(tokenString string, config *AuthConfig) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(config.JWTSecret), nil
	})
	
	if err != nil {
		return nil, err
	}
	
	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return claims, nil
	}
	
	return nil, fmt.Errorf("invalid token")
}

// RoleMiddleware creates a middleware that checks for specific roles
func RoleMiddleware(requiredRoles []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userInfo, ok := GetUserInfo(r)
			if !ok {
				http.Error(w, `{"error": "Unauthorized", "message": "User not authenticated"}`, http.StatusUnauthorized)
				return
			}

			// Check if user has any of the required roles
			hasRequiredRole := false
			for _, requiredRole := range requiredRoles {
				for _, userRole := range userInfo.Roles {
					if subtle.ConstantTimeCompare([]byte(userRole), []byte(requiredRole)) == 1 {
						hasRequiredRole = true
						break
					}
				}
				if hasRequiredRole {
					break
				}
			}

			// Admin can access anything
			if userInfo.IsAdmin {
				hasRequiredRole = true
			}

			if !hasRequiredRole {
				http.Error(w, `{"error": "Forbidden", "message": "Insufficient permissions"}`, http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// AdminMiddleware creates a middleware that requires admin privileges
func AdminMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userInfo, ok := GetUserInfo(r)
		if !ok {
			http.Error(w, `{"error": "Unauthorized", "message": "User not authenticated"}`, http.StatusUnauthorized)
			return
		}

		if !userInfo.IsAdmin {
			http.Error(w, `{"error": "Forbidden", "message": "Admin privileges required"}`, http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// LoggingMiddleware creates a middleware that logs request information
func LoggingMiddleware(next http.Handler) http.Handler {
	logger := logrus.WithField("component", "logging_middleware")
	
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		
		// Get user info if available
		userInfo, hasUser := GetUserInfo(r)
		username := "anonymous"
		if hasUser {
			username = userInfo.Username
		}

		logger.WithFields(logrus.Fields{
			"method":      r.Method,
			"path":        r.URL.Path,
			"remote_addr": r.RemoteAddr,
			"user_agent":  r.UserAgent(),
			"username":    username,
		}).Info("Request started")

		// Call the next handler
		next.ServeHTTP(w, r)

		// Log response time
		logger.WithFields(logrus.Fields{
			"duration":    time.Since(start),
			"status_code": "", // Would need response writer wrapper to get this
		}).Info("Request completed")
	})
}
