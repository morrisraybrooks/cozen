package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthConfig(t *testing.T) {
	config := DefaultAuthConfig()
	
	if config.JWTSecret == "" {
		t.Error("Expected JWT secret to be set")
	}
	
	if config.TokenExpiration <= 0 {
		t.Error("Expected token expiration to be positive")
	}
	
	if config.RefreshExpiration <= 0 {
		t.Error("Expected refresh expiration to be positive")
	}
	
	if !config.EnableAPIKeys {
		t.Error("Expected API keys to be enabled by default")
	}
	
	if !config.EnableJWT {
		t.Error("Expected JWT to be enabled by default")
	}
}

func TestIsPublicEndpoint(t *testing.T) {
	tests := []struct {
		path     string
		expected bool
	}{
		{"/api/health", true},
		{"/api/ws/health", true},
		{"/api/auth/login", true},
		{"/api/auth/refresh", true},
		{"/api/auth/logout", true},
		{"/console/", true},
		{"/", true},
		{"/api/agents", false},
		{"/api/plugins", false},
		{"/api/auth/me", false},
	}
	
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			result := isPublicEndpoint(tt.path)
			if result != tt.expected {
				t.Errorf("isPublicEndpoint(%q) = %v, expected %v", tt.path, result, tt.expected)
			}
		})
	}
}

func TestAuthMiddleware_PublicEndpoint(t *testing.T) {
	config := DefaultAuthConfig()
	middleware := AuthMiddleware(config)
	
	// Create a test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	// Wrap with middleware
	wrapped := middleware(handler)
	
	// Test public endpoint (no auth required)
	req := httptest.NewRequest("GET", "/api/health", nil)
	rr := httptest.NewRecorder()
	
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200 for public endpoint, got %d", rr.Code)
	}
}

func TestAuthMiddleware_APIKeyAuth(t *testing.T) {
	config := DefaultAuthConfig()
	
	// Add a test API key
	config.APIKeys["test-api-key"] = true
	config.EnableJWT = false // Disable JWT to test only API key
	
	middleware := AuthMiddleware(config)
	
	// Create a test handler that checks user info
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userInfo, ok := GetUserInfo(r)
		if !ok {
			http.Error(w, "User not authenticated", http.StatusUnauthorized)
			return
		}
		
		if userInfo.Username != "service" {
			http.Error(w, "Wrong user", http.StatusUnauthorized)
			return
		}
		
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	wrapped := middleware(handler)
	
	// Test with API key in Authorization header
	req := httptest.NewRequest("GET", "/api/agents", nil)
	req.Header.Set("Authorization", "Bearer test-api-key")
	rr := httptest.NewRecorder()
	
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200 with valid API key, got %d, body: %s", rr.Code, rr.Body.String())
	}
}

func TestAuthMiddleware_APIKeyAuth_Header(t *testing.T) {
	config := DefaultAuthConfig()
	config.APIKeys["test-api-key"] = true
	
	middleware := AuthMiddleware(config)
	
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	wrapped := middleware(handler)
	
	// Test with API key in X-API-Key header
	req := httptest.NewRequest("GET", "/api/agents", nil)
	req.Header.Set("X-API-Key", "test-api-key")
	rr := httptest.NewRecorder()
	
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200 with valid API key in X-API-Key header, got %d", rr.Code)
	}
}

func TestAuthMiddleware_InvalidAPIKey(t *testing.T) {
	config := DefaultAuthConfig()
	config.APIKeys["valid-key"] = true
	config.EnableJWT = false // Disable JWT to test only API key
	
	middleware := AuthMiddleware(config)
	
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	wrapped := middleware(handler)
	
	// Test with invalid API key
	req := httptest.NewRequest("GET", "/api/agents", nil)
	req.Header.Set("Authorization", "Bearer invalid-key")
	rr := httptest.NewRecorder()
	
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 with invalid API key, got %d, body: %s", rr.Code, rr.Body.String())
	}
}

func TestAuthMiddleware_NoAuth(t *testing.T) {
	config := DefaultAuthConfig()
	config.EnableAPIKeys = false
	config.EnableJWT = false
	
	middleware := AuthMiddleware(config)
	
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	wrapped := middleware(handler)
	
	// Test without any authentication on a protected endpoint
	req := httptest.NewRequest("GET", "/api/agents", nil)
	rr := httptest.NewRecorder()
	
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 without authentication, got %d, body: %s", rr.Code, rr.Body.String())
	}
}

func TestGenerateJWTToken(t *testing.T) {
	config := DefaultAuthConfig()
	config.JWTSecret = "test-secret"
	
	token, err := GenerateJWTToken("user-123", "testuser", []string{"operator"}, true, config)
	
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}
	
	if token == "" {
		t.Error("Expected non-empty token")
	}
}

func TestValidateToken(t *testing.T) {
	config := DefaultAuthConfig()
	config.JWTSecret = "test-secret"
	
	// Generate a token
	token, err := GenerateJWTToken("user-123", "testuser", []string{"operator"}, true, config)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}
	
	// Validate the token
	claims, err := ValidateToken(token, config)
	if err != nil {
		t.Fatalf("Failed to validate token: %v", err)
	}
	
	if claims.UserID != "user-123" {
		t.Errorf("Expected user ID 'user-123', got '%s'", claims.UserID)
	}
	
	if claims.Username != "testuser" {
		t.Errorf("Expected username 'testuser', got '%s'", claims.Username)
	}
	
	if len(claims.Roles) != 1 || claims.Roles[0] != "operator" {
		t.Errorf("Expected roles ['operator'], got %v", claims.Roles)
	}
	
	if !claims.IsAdmin {
		t.Error("Expected IsAdmin to be true")
	}
}

func TestValidateToken_Invalid(t *testing.T) {
	config := DefaultAuthConfig()
	config.JWTSecret = "test-secret"
	
	// Try to validate an invalid token
	_, err := ValidateToken("invalid-token", config)
	
	if err == nil {
		t.Error("Expected error for invalid token")
	}
}

func TestValidateToken_WrongSecret(t *testing.T) {
	config := DefaultAuthConfig()
	config.JWTSecret = "test-secret"
	
	// Generate a token with one secret
	token, err := GenerateJWTToken("user-123", "testuser", []string{"operator"}, true, config)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}
	
	// Try to validate with a different secret
	config2 := DefaultAuthConfig()
	config2.JWTSecret = "different-secret"
	
	_, err = ValidateToken(token, config2)
	
	if err == nil {
		t.Error("Expected error for token signed with different secret")
	}
}

func TestGenerateRefreshToken(t *testing.T) {
	config := DefaultAuthConfig()
	config.JWTSecret = "test-secret"
	
	token, err := GenerateRefreshToken("user-123", "testuser", config)
	
	if err != nil {
		t.Fatalf("Failed to generate refresh token: %v", err)
	}
	
	if token == "" {
		t.Error("Expected non-empty refresh token")
	}
	
	// Validate the token
	claims, err := ValidateToken(token, config)
	if err != nil {
		t.Fatalf("Failed to validate refresh token: %v", err)
	}
	
	if claims.TokenType != "refresh" {
		t.Errorf("Expected token type 'refresh', got '%s'", claims.TokenType)
	}
}

func TestWithUserInfo(t *testing.T) {
	userInfo := &UserInfo{
		ID:       "user-123",
		Username: "testuser",
		Roles:    []string{"operator"},
		IsAdmin:  false,
	}
	
	ctx := context.Background()
	ctx = WithUserInfo(ctx, userInfo)
	
	retrieved, ok := ctx.Value(userInfoKey).(*UserInfo)
	
	if !ok {
		t.Fatal("Expected to retrieve user info from context")
	}
	
	if retrieved.ID != userInfo.ID {
		t.Errorf("Expected ID '%s', got '%s'", userInfo.ID, retrieved.ID)
	}
}

func TestGetUserInfo(t *testing.T) {
	userInfo := &UserInfo{
		ID:       "user-123",
		Username: "testuser",
		Roles:    []string{"operator"},
		IsAdmin:  false,
	}
	
	// Create a request with user info in context
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := context.WithValue(req.Context(), userInfoKey, userInfo)
	req = req.WithContext(ctx)
	
	retrieved, ok := GetUserInfo(req)
	
	if !ok {
		t.Fatal("Expected to retrieve user info from request")
	}
	
	if retrieved.Username != "testuser" {
		t.Errorf("Expected username 'testuser', got '%s'", retrieved.Username)
	}
}

func TestGetUserInfo_NoUser(t *testing.T) {
	req := httptest.NewRequest("GET", "/test", nil)
	
	_, ok := GetUserInfo(req)
	
	if ok {
		t.Error("Expected no user info for request without context")
	}
}

func TestRoleMiddleware(t *testing.T) {
	// Create a test handler
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	// Wrap with role middleware
	middleware := RoleMiddleware([]string{"operator", "admin"})
	wrapped := middleware(handler)
	
	// Create a request with admin user
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := context.WithValue(req.Context(), userInfoKey, &UserInfo{
		ID:       "admin",
		Username: "admin",
		Roles:    []string{"admin"},
		IsAdmin:  true,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200 for admin user, got %d", rr.Code)
	}
}

func TestRoleMiddleware_Unauthorized(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := RoleMiddleware([]string{"operator"})
	wrapped := middleware(handler)
	
	// Create a request with user without required role
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := context.WithValue(req.Context(), userInfoKey, &UserInfo{
		ID:       "viewer",
		Username: "viewer",
		Roles:    []string{"viewer"},
		IsAdmin:  false,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 for user without required role, got %d", rr.Code)
	}
}

func TestRoleMiddleware_NoUser(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := RoleMiddleware([]string{"operator"})
	wrapped := middleware(handler)
	
	// Create a request without user info
	req := httptest.NewRequest("GET", "/test", nil)
	
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 for request without user, got %d", rr.Code)
	}
}

func TestAdminMiddleware(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := AdminMiddleware(handler)
	
	// Test with admin user
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := context.WithValue(req.Context(), userInfoKey, &UserInfo{
		ID:       "admin",
		Username: "admin",
		Roles:    []string{"admin"},
		IsAdmin:  true,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	middleware.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200 for admin user, got %d", rr.Code)
	}
}

func TestAdminMiddleware_NonAdmin(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := AdminMiddleware(handler)
	
	// Test with non-admin user
	req := httptest.NewRequest("GET", "/test", nil)
	ctx := context.WithValue(req.Context(), userInfoKey, &UserInfo{
		ID:       "user",
		Username: "user",
		Roles:    []string{"operator"},
		IsAdmin:  false,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	middleware.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 for non-admin user, got %d", rr.Code)
	}
}

func TestAdminMiddleware_NoUser(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := AdminMiddleware(handler)
	
	// Test without user
	req := httptest.NewRequest("GET", "/test", nil)
	
	rr := httptest.NewRecorder()
	middleware.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401 for request without user, got %d", rr.Code)
	}
}

func TestLoggingMiddleware(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	middleware := LoggingMiddleware(handler)
	
	req := httptest.NewRequest("GET", "/test", nil)
	req.RemoteAddr = "127.0.0.1"
	
	rr := httptest.NewRecorder()
	middleware.ServeHTTP(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr.Code)
	}
	// Note: Actual logging output is not tested here, just that the middleware doesn't break
}

func TestTokenExpiration(t *testing.T) {
	config := &AuthConfig{
		JWTSecret:        "test-secret",
		TokenExpiration: 1 * time.Second,
		RefreshExpiration: 1 * time.Second,
		EnableAPIKeys:     false,
		EnableJWT:        true,
	}
	
	// Generate a token
	token, err := GenerateJWTToken("user-123", "testuser", []string{"operator"}, true, config)
	if err != nil {
		t.Fatalf("Failed to generate token: %v", err)
	}
	
	// Validate immediately
	_, err = ValidateToken(token, config)
	if err != nil {
		t.Fatalf("Failed to validate token immediately: %v", err)
	}
	
	// Wait for token to expire
	time.Sleep(2 * time.Second)
	
	// Validate after expiration
	_, err = ValidateToken(token, config)
	if err == nil {
		t.Error("Expected error for expired token")
	}
}
