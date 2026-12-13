package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/morrisraybrooks/cozen/internal/api/middleware"
)

func TestAuthHandler_Login(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Test valid login
	loginReq := LoginRequest{
		Username: "admin",
		Password: "admin",
	}
	
	body, _ := json.Marshal(loginReq)
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	
	rr := httptest.NewRecorder()
	handler.Login(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d, body: %s", rr.Code, rr.Body.String())
	}
	
	// Parse response
	var resp LoginResponse
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	
	if resp.AccessToken == "" {
		t.Error("Expected access token in response")
	}
	
	if resp.RefreshToken == "" {
		t.Error("Expected refresh token in response")
	}
	
	if resp.TokenType != "Bearer" {
		t.Errorf("Expected token type 'Bearer', got '%s'", resp.TokenType)
	}
	
	if resp.User.Username != "admin" {
		t.Errorf("Expected username 'admin', got '%s'", resp.User.Username)
	}
}

func TestAuthHandler_Login_InvalidCredentials(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Test invalid login
	loginReq := LoginRequest{
		Username: "invalid",
		Password: "invalid",
	}
	
	body, _ := json.Marshal(loginReq)
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	
	rr := httptest.NewRecorder()
	handler.Login(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr.Code)
	}
}

func TestAuthHandler_Login_WrongPassword(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Test login with wrong password
	loginReq := LoginRequest{
		Username: "admin",
		Password: "wrongpassword",
	}
	
	body, _ := json.Marshal(loginReq)
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	
	rr := httptest.NewRecorder()
	handler.Login(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr.Code)
	}
}

func TestAuthHandler_GetCurrentUser(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Create a test user
	user := &User{
		ID:       "test-user",
		Username: "testuser",
		Password: "password",
		Roles:    []string{"operator"},
		IsAdmin:  false,
		Enabled:  true,
	}
	handler.userStore.(*SimpleUserStore).CreateUser(user)
	
	// Create a request with user info in context
	req := httptest.NewRequest("GET", "/api/auth/me", nil)
	ctx := middleware.WithUserInfo(req.Context(), &middleware.UserInfo{
		ID:       "test-user",
		Username: "testuser",
		Roles:    []string{"operator"},
		IsAdmin:  false,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	handler.GetCurrentUser(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr.Code)
	}
	
	// Parse response
	var resp User
	if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	
	if resp.Username != "testuser" {
		t.Errorf("Expected username 'testuser', got '%s'", resp.Username)
	}
	
	// Password should be empty
	if resp.Password != "" {
		t.Error("Password should be empty in response")
	}
}

func TestAuthHandler_GetCurrentUser_Unauthorized(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Create a request without user info
	req := httptest.NewRequest("GET", "/api/auth/me", nil)
	
	rr := httptest.NewRecorder()
	handler.GetCurrentUser(rr, req)
	
	if rr.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr.Code)
	}
}

func TestAuthHandler_ListUsers(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	// Create some test users
	user1 := &User{
		ID:       "user1",
		Username: "user1",
		Password: "password1",
		Roles:    []string{"operator"},
		IsAdmin:  false,
		Enabled:  true,
	}
	user2 := &User{
		ID:       "user2",
		Username: "user2",
		Password: "password2",
		Roles:    []string{"viewer"},
		IsAdmin:  false,
		Enabled:  true,
	}
	
	handler.userStore.(*SimpleUserStore).CreateUser(user1)
	handler.userStore.(*SimpleUserStore).CreateUser(user2)
	
	// Create a request with admin user in context
	req := httptest.NewRequest("GET", "/api/auth/users", nil)
	ctx := middleware.WithUserInfo(req.Context(), &middleware.UserInfo{
		ID:       "admin",
		Username: "admin",
		Roles:    []string{"admin"},
		IsAdmin:  true,
	})
	req = req.WithContext(ctx)
	
	rr := httptest.NewRecorder()
	handler.ListUsers(rr, req)
	
	if rr.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr.Code)
	}
	
	// Parse response
	var users []*User
	if err := json.NewDecoder(rr.Body).Decode(&users); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}
	
	// Should have at least 2 users (plus default admin and operator)
	if len(users) < 2 {
		t.Errorf("Expected at least 2 users, got %d", len(users))
	}
	
	// Check that passwords are empty
	for _, user := range users {
		if user.Password != "" {
			t.Error("Password should be empty in response")
		}
	}
}

func TestAuthHandler_RegisterRoutes(t *testing.T) {
	config := middleware.DefaultAuthConfig()
	handler := NewAuthHandler(config)
	
	router := mux.NewRouter()
	handler.RegisterRoutes(router)
	
	// Test that routes are registered
	tests := []struct {
		method string
		path   string
	}{
		{"POST", "/api/auth/login"},
		{"POST", "/api/auth/refresh"},
		{"POST", "/api/auth/logout"},
		{"GET", "/api/auth/me"},
		{"GET", "/api/auth/users"},
		{"POST", "/api/auth/users"},
		{"GET", "/api/auth/users/{id}"},
		{"PUT", "/api/auth/users/{id}"},
		{"DELETE", "/api/auth/users/{id}"},
		{"GET", "/api/auth/api-keys"},
		{"POST", "/api/auth/api-keys"},
		{"DELETE", "/api/auth/api-keys/{key}"},
	}
	
	for _, tt := range tests {
		t.Run(tt.method+"_"+tt.path, func(t *testing.T) {
			// Try to match the route
			req := httptest.NewRequest(tt.method, tt.path, nil)
			match := &mux.RouteMatch{}
			if router.Match(req, match) {
				// Route exists
			} else {
				t.Errorf("Route %s %s not found", tt.method, tt.path)
			}
		})
	}
}

func TestSimpleUserStore(t *testing.T) {
	store := NewSimpleUserStore()
	
	// Test default users exist
	admin, err := store.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("Failed to get admin user: %v", err)
	}
	
	if admin == nil {
		t.Error("Expected admin user to exist")
	}
	
	if !admin.IsAdmin {
		t.Error("Expected admin user to have IsAdmin=true")
	}
	
	operator, err := store.GetUserByUsername("operator")
	if err != nil {
		t.Fatalf("Failed to get operator user: %v", err)
	}
	
	if operator == nil {
		t.Error("Expected operator user to exist")
	}
	
	if operator.IsAdmin {
		t.Error("Expected operator user to have IsAdmin=false")
	}
	
	// Test validate password
	valid, err := store.ValidatePassword("admin", "admin")
	if err != nil {
		t.Fatalf("Failed to validate password: %v", err)
	}
	
	if !valid {
		t.Error("Expected admin/admin to be valid")
	}
	
	valid, err = store.ValidatePassword("admin", "wrong")
	if err != nil {
		t.Fatalf("Failed to validate password: %v", err)
	}
	
	if valid {
		t.Error("Expected admin/wrong to be invalid")
	}
	
	// Test create user
	newUser := &User{
		ID:       "newuser",
		Username: "newuser",
		Password: "password",
		Roles:    []string{"viewer"},
		IsAdmin:  false,
		Enabled:  true,
	}
	
	if err := store.CreateUser(newUser); err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}
	
	// Verify user was created
	created, err := store.GetUserByUsername("newuser")
	if err != nil {
		t.Fatalf("Failed to get created user: %v", err)
	}
	
	if created == nil {
		t.Error("Expected created user to exist")
	}
	
	if created.Username != "newuser" {
		t.Errorf("Expected username 'newuser', got '%s'", created.Username)
	}
	
	// Test list users
	users, err := store.ListUsers()
	if err != nil {
		t.Fatalf("Failed to list users: %v", err)
	}
	
	if len(users) < 3 { // admin, operator, newuser
		t.Errorf("Expected at least 3 users, got %d", len(users))
	}
	
	// Test delete user
	if err := store.DeleteUser("newuser"); err != nil {
		t.Fatalf("Failed to delete user: %v", err)
	}
	
	// Verify user was deleted
	deleted, err := store.GetUserByUsername("newuser")
	if err != nil {
		t.Fatalf("Failed to get deleted user: %v", err)
	}
	
	if deleted != nil {
		t.Error("Expected deleted user to not exist")
	}
}

func TestSimpleTokenStore(t *testing.T) {
	store := NewSimpleTokenStore()
	
	// Test store token
	token := "test-token"
	userID := "test-user"
	expiry := time.Now().Add(24 * time.Hour)
	
	if err := store.StoreRefreshToken(token, userID, expiry); err != nil {
		t.Fatalf("Failed to store token: %v", err)
	}
	
	// Test get token
	retrievedUserID, retrievedExpiry, err := store.GetRefreshToken(token)
	if err != nil {
		t.Fatalf("Failed to get token: %v", err)
	}
	
	if retrievedUserID != userID {
		t.Errorf("Expected user ID '%s', got '%s'", userID, retrievedUserID)
	}
	
	if !retrievedExpiry.Equal(expiry) {
		t.Errorf("Expected expiry '%v', got '%v'", expiry, retrievedExpiry)
	}
	
	// Test revoke token
	if err := store.RevokeRefreshToken(token); err != nil {
		t.Fatalf("Failed to revoke token: %v", err)
	}
	
	// Verify token was revoked
	retrievedUserID2, _, err := store.GetRefreshToken(token)
	if err != nil {
		t.Fatalf("Failed to get revoked token: %v", err)
	}
	
	if retrievedUserID2 != "" {
		t.Error("Expected token to be revoked")
	}
}
