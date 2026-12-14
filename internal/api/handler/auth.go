// Package handler provides HTTP handlers for the Cozen API
package handler

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"

	"github.com/morrisraybrooks/cozen/internal/api/middleware"
)

// AuthHandler handles authentication-related endpoints
type AuthHandler struct {
	config     *middleware.AuthConfig
	logger     *logrus.Entry
	userStore  UserStore
	tokenStore TokenStore
}

// UserStore defines the interface for user storage
type UserStore interface {
	// GetUserByUsername retrieves a user by username
	GetUserByUsername(username string) (*User, error)
	// GetUserByID retrieves a user by ID
	GetUserByID(id string) (*User, error)
	// ValidatePassword validates a user's password
	ValidatePassword(username, password string) (bool, error)
	// CreateUser creates a new user
	CreateUser(user *User) error
	// UpdateUser updates a user
	UpdateUser(user *User) error
	// DeleteUser deletes a user
	DeleteUser(id string) error
	// ListUsers lists all users
	ListUsers() ([]*User, error)
}

// TokenStore defines the interface for token storage (for refresh tokens)
type TokenStore interface {
	// StoreRefreshToken stores a refresh token
	StoreRefreshToken(token, userID string, expiry time.Time) error
	// GetRefreshToken retrieves a refresh token
	GetRefreshToken(token string) (string, time.Time, error)
	// RevokeRefreshToken revokes a refresh token
	RevokeRefreshToken(token string) error
}

// User represents a user account
type User struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Password string   `json:"password,omitempty"` // Hashed password
	Email    string   `json:"email,omitempty"`
	Roles    []string `json:"roles"`
	IsAdmin  bool     `json:"is_admin"`
	Enabled  bool     `json:"enabled"`
	// Add more fields as needed
}

// LoginRequest represents a login request
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse represents a login response
type LoginResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"`
	User         *User     `json:"user"`
	IssuedAt     time.Time `json:"issued_at"`
}

// RefreshRequest represents a refresh token request
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// RefreshResponse represents a refresh token response
type RefreshResponse struct {
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int64     `json:"expires_in"`
	IssuedAt     time.Time `json:"issued_at"`
}

// SimpleUserStore is a simple in-memory user store for development
type SimpleUserStore struct {
	users map[string]*User
}

// NewSimpleUserStore creates a new simple user store
func NewSimpleUserStore() *SimpleUserStore {
	store := &SimpleUserStore{
		users: make(map[string]*User),
	}
	
	// Add default admin user
	admin := &User{
		ID:       "admin",
		Username: "admin",
		Password: defaultPasswordHash("COZEN_ADMIN_PASSWORD", "admin"),
		Email:    "admin@cozen.local",
		Roles:    []string{"admin", "operator"},
		IsAdmin:  true,
		Enabled:  true,
	}
	store.users["admin"] = admin
	
	// Add default operator user
	operator := &User{
		ID:       "operator",
		Username: "operator",
		Password: defaultPasswordHash("COZEN_OPERATOR_PASSWORD", "operator"),
		Email:    "operator@cozen.local",
		Roles:    []string{"operator"},
		IsAdmin:  false,
		Enabled:  true,
	}
	store.users["operator"] = operator
	
	return store
}

// GetUserByUsername retrieves a user by username
func (s *SimpleUserStore) GetUserByUsername(username string) (*User, error) {
	user, ok := s.users[username]
	if !ok {
		return nil, nil
	}
	return user, nil
}

// GetUserByID retrieves a user by ID
func (s *SimpleUserStore) GetUserByID(id string) (*User, error) {
	for _, user := range s.users {
		if user.ID == id {
			return user, nil
		}
	}
	return nil, nil
}

// defaultPasswordHash returns a bcrypt hash of the password in envKey, or of
// fallback when that variable is unset.
//
// The stored hashes used to be the literal string
// "$2a$10$xJwL5v5z3b3Z3b3Z3b3Z3u" - 30 characters, where bcrypt is 60, so it
// was not a hash at all and was never compared against anything.
func defaultPasswordHash(envKey, fallback string) string {
	password := strings.TrimSpace(os.Getenv(envKey))
	if password == "" {
		password = fallback
		logrus.Warnf("No %s set; using the built-in default password. "+
			"Do not expose this server.", envKey)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		// Only happens if the password is over 72 bytes.
		logrus.WithError(err).Errorf("Could not hash the password from %s; "+
			"this account will not be able to log in", envKey)
		return ""
	}
	return string(hash)
}

// ValidatePassword validates a user's password against its bcrypt hash.
//
// This used to be a hardcoded comparison against the literal strings "admin"
// and "operator", so the stored hash was ignored and changing it had no
// effect whatsoever.
func (s *SimpleUserStore) ValidatePassword(username, password string) (bool, error) {
	user, err := s.GetUserByUsername(username)
	if err != nil || user == nil {
		// Still run a hash comparison, so a missing user does not answer
		// faster than a wrong password.
		bcrypt.CompareHashAndPassword(
			[]byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"),
			[]byte(password))
		return false, nil
	}

	if !user.Enabled {
		return false, nil
	}

	if user.Password == "" {
		return false, nil
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)); err != nil {
		return false, nil
	}
	return true, nil
}

// CreateUser creates a new user
func (s *SimpleUserStore) CreateUser(user *User) error {
	s.users[user.Username] = user
	return nil
}

// UpdateUser updates a user
func (s *SimpleUserStore) UpdateUser(user *User) error {
	s.users[user.Username] = user
	return nil
}

// DeleteUser deletes a user
func (s *SimpleUserStore) DeleteUser(id string) error {
	for username, user := range s.users {
		if user.ID == id {
			delete(s.users, username)
			return nil
		}
	}
	return nil
}

// ListUsers lists all users
func (s *SimpleUserStore) ListUsers() ([]*User, error) {
	users := make([]*User, 0, len(s.users))
	for _, user := range s.users {
		users = append(users, user)
	}
	return users, nil
}

// SimpleTokenStore is a simple in-memory token store
type SimpleTokenStore struct {
	tokens map[string]string // token -> userID
	Expiry  map[string]time.Time
}

// NewSimpleTokenStore creates a new simple token store
func NewSimpleTokenStore() *SimpleTokenStore {
	return &SimpleTokenStore{
		tokens: make(map[string]string),
		Expiry:  make(map[string]time.Time),
	}
}

// StoreRefreshToken stores a refresh token
func (s *SimpleTokenStore) StoreRefreshToken(token, userID string, expiry time.Time) error {
	s.tokens[token] = userID
	s.Expiry[token] = expiry
	return nil
}

// GetRefreshToken retrieves a refresh token
func (s *SimpleTokenStore) GetRefreshToken(token string) (string, time.Time, error) {
	userID, ok := s.tokens[token]
	if !ok {
		return "", time.Time{}, nil
	}
	return userID, s.Expiry[token], nil
}

// RevokeRefreshToken revokes a refresh token
func (s *SimpleTokenStore) RevokeRefreshToken(token string) error {
	delete(s.tokens, token)
	delete(s.Expiry, token)
	return nil
}

// NewAuthHandler creates a new AuthHandler
func NewAuthHandler(config *middleware.AuthConfig) *AuthHandler {
	return &AuthHandler{
		config:     config,
		logger:     logrus.WithField("component", "auth_handler"),
		userStore:  NewSimpleUserStore(),
		tokenStore: NewSimpleTokenStore(),
	}
}

// NewAuthHandlerWithStores creates a new AuthHandler with custom stores
func NewAuthHandlerWithStores(config *middleware.AuthConfig, userStore UserStore, tokenStore TokenStore) *AuthHandler {
	return &AuthHandler{
		config:     config,
		logger:     logrus.WithField("component", "auth_handler"),
		userStore:  userStore,
		tokenStore: tokenStore,
	}
}

// RegisterRoutes registers auth routes
func (h *AuthHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/api/auth/login", h.Login).Methods("POST")
	router.HandleFunc("/api/auth/refresh", h.Refresh).Methods("POST")
	router.HandleFunc("/api/auth/logout", h.Logout).Methods("POST")
	router.HandleFunc("/api/auth/me", h.GetCurrentUser).Methods("GET")
	router.HandleFunc("/api/auth/users", h.ListUsers).Methods("GET")
	router.HandleFunc("/api/auth/users/{id}", h.GetUser).Methods("GET")
	router.HandleFunc("/api/auth/users", h.CreateUser).Methods("POST")
	router.HandleFunc("/api/auth/users/{id}", h.UpdateUser).Methods("PUT")
	router.HandleFunc("/api/auth/users/{id}", h.DeleteUser).Methods("DELETE")
	router.HandleFunc("/api/auth/api-keys", h.ListAPIKeys).Methods("GET")
	router.HandleFunc("/api/auth/api-keys", h.CreateAPIKey).Methods("POST")
	router.HandleFunc("/api/auth/api-keys/{key}", h.RevokeAPIKey).Methods("DELETE")
}

// Login handles user login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Bad Request", "message": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Validate credentials
	valid, err := h.userStore.ValidatePassword(req.Username, req.Password)
	if err != nil || !valid {
		h.logger.WithFields(logrus.Fields{
			"username": req.Username,
		}).Warn("Failed login attempt")
		http.Error(w, `{"error": "Unauthorized", "message": "Invalid username or password"}`, http.StatusUnauthorized)
		return
	}

	// Get user
	user, err := h.userStore.GetUserByUsername(req.Username)
	if err != nil || user == nil {
		http.Error(w, `{"error": "Unauthorized", "message": "User not found"}`, http.StatusUnauthorized)
		return
	}

	if !user.Enabled {
		http.Error(w, `{"error": "Forbidden", "message": "User account is disabled"}`, http.StatusForbidden)
		return
	}

	// Generate tokens
	accessToken, err := middleware.GenerateJWTToken(user.ID, user.Username, user.Roles, user.IsAdmin, h.config)
	if err != nil {
		h.logger.WithError(err).Error("Failed to generate access token")
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to generate token"}`, http.StatusInternalServerError)
		return
	}

	refreshToken, err := middleware.GenerateRefreshToken(user.ID, user.Username, h.config)
	if err != nil {
		h.logger.WithError(err).Error("Failed to generate refresh token")
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to generate refresh token"}`, http.StatusInternalServerError)
		return
	}

	// Store refresh token
	if err := h.tokenStore.StoreRefreshToken(refreshToken, user.ID, time.Now().Add(h.config.RefreshExpiration)); err != nil {
		h.logger.WithError(err).Error("Failed to store refresh token")
		// Continue anyway - token is still valid
	}

	// Prepare response
	now := time.Now()
	resp := &LoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(h.config.TokenExpiration.Seconds()),
		User:         user,
		IssuedAt:     now,
	}

	// Return response
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}

	h.logger.WithFields(logrus.Fields{
		"username": req.Username,
	}).Info("User logged in successfully")
}

// Refresh handles token refresh
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req RefreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error": "Bad Request", "message": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Validate refresh token
	claims, err := middleware.ValidateToken(req.RefreshToken, h.config)
	if err != nil || claims.TokenType != "refresh" {
		http.Error(w, `{"error": "Unauthorized", "message": "Invalid refresh token"}`, http.StatusUnauthorized)
		return
	}

	// Check if refresh token is stored (optional, for revocation)
	userID, expiry, err := h.tokenStore.GetRefreshToken(req.RefreshToken)
	if err != nil || userID == "" || time.Now().After(expiry) {
		http.Error(w, `{"error": "Unauthorized", "message": "Refresh token expired or revoked"}`, http.StatusUnauthorized)
		return
	}

	// Get user
	user, err := h.userStore.GetUserByID(userID)
	if err != nil || user == nil {
		http.Error(w, `{"error": "Unauthorized", "message": "User not found"}`, http.StatusUnauthorized)
		return
	}

	// Generate new access token
	accessToken, err := middleware.GenerateJWTToken(user.ID, user.Username, user.Roles, user.IsAdmin, h.config)
	if err != nil {
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to generate token"}`, http.StatusInternalServerError)
		return
	}

	// Prepare response
	now := time.Now()
	resp := &RefreshResponse{
		AccessToken: accessToken,
		TokenType:   "Bearer",
		ExpiresIn:   int64(h.config.TokenExpiration.Seconds()),
		IssuedAt:    now,
	}

	// Return response
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}

	h.logger.WithFields(logrus.Fields{
		"user_id": userID,
	}).Info("Token refreshed successfully")
}

// Logout handles user logout (revokes refresh token)
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	// Get refresh token from request
	authHeader := r.Header.Get("Authorization")
	refreshToken := ""
	if strings.HasPrefix(authHeader, "Bearer ") {
		refreshToken = strings.TrimPrefix(authHeader, "Bearer ")
	}

	// Revoke refresh token
	if refreshToken != "" {
		if err := h.tokenStore.RevokeRefreshToken(refreshToken); err != nil {
			h.logger.WithError(err).Error("Failed to revoke refresh token")
		}
	}

	// In a real implementation, we might also add the access token to a revocation list
	// For JWT, this is typically handled by keeping track of short-lived tokens

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"message": "Logged out successfully"}`))

	h.logger.Info("User logged out successfully")
}

// GetCurrentUser returns the current authenticated user
func (h *AuthHandler) GetCurrentUser(w http.ResponseWriter, r *http.Request) {
	userInfo, ok := middleware.GetUserInfo(r)
	if !ok {
		http.Error(w, `{"error": "Unauthorized", "message": "User not authenticated"}`, http.StatusUnauthorized)
		return
	}

	// Get full user details
	user, err := h.userStore.GetUserByID(userInfo.ID)
	if err != nil || user == nil {
		http.Error(w, `{"error": "Not Found", "message": "User not found"}`, http.StatusNotFound)
		return
	}

	// Sanitize user (remove password)
	user.Password = ""

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(user); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}
}

// ListUsers lists all users (admin only)
func (h *AuthHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.userStore.ListUsers()
	if err != nil {
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to list users"}`, http.StatusInternalServerError)
		return
	}

	// Sanitize users (remove passwords)
	for _, user := range users {
		user.Password = ""
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(users); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}
}

// GetUser gets a specific user by ID (admin only)
func (h *AuthHandler) GetUser(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	user, err := h.userStore.GetUserByID(id)
	if err != nil || user == nil {
		http.Error(w, `{"error": "Not Found", "message": "User not found"}`, http.StatusNotFound)
		return
	}

	// Sanitize user (remove password)
	user.Password = ""

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(user); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}
}

// CreateUser creates a new user (admin only)
func (h *AuthHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	var user User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(w, `{"error": "Bad Request", "message": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Validate required fields
	if user.Username == "" || user.Password == "" {
		http.Error(w, `{"error": "Bad Request", "message": "Username and password are required"}`, http.StatusBadRequest)
		return
	}

	// Check if user already exists
	if _, err := h.userStore.GetUserByUsername(user.Username); err == nil {
		http.Error(w, `{"error": "Conflict", "message": "User already exists"}`, http.StatusConflict)
		return
	}

	// Create user
	if err := h.userStore.CreateUser(&user); err != nil {
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to create user"}`, http.StatusInternalServerError)
		return
	}

	// Sanitize user (remove password)
	user.Password = ""

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(user); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}

	h.logger.WithFields(logrus.Fields{
		"username": user.Username,
	}).Info("User created successfully")
}

// UpdateUser updates a user (admin only)
func (h *AuthHandler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	var user User
	if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
		http.Error(w, `{"error": "Bad Request", "message": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	// Get existing user
	existingUser, err := h.userStore.GetUserByID(id)
	if err != nil || existingUser == nil {
		http.Error(w, `{"error": "Not Found", "message": "User not found"}`, http.StatusNotFound)
		return
	}

	// Update user
	user.ID = id
	if err := h.userStore.UpdateUser(&user); err != nil {
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to update user"}`, http.StatusInternalServerError)
		return
	}

	// Sanitize user (remove password)
	user.Password = ""

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(user); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}

	h.logger.WithFields(logrus.Fields{
		"user_id": id,
	}).Info("User updated successfully")
}

// DeleteUser deletes a user (admin only)
func (h *AuthHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	if err := h.userStore.DeleteUser(id); err != nil {
		http.Error(w, `{"error": "Internal Server Error", "message": "Failed to delete user"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"message": "User deleted successfully"}`))

	h.logger.WithFields(logrus.Fields{
		"user_id": id,
	}).Info("User deleted successfully")
}

// ListAPIKeys lists all API keys (admin only)
func (h *AuthHandler) ListAPIKeys(w http.ResponseWriter, r *http.Request) {
	apiKeys := make([]string, 0, len(h.config.APIKeys))
	for key := range h.config.APIKeys {
		apiKeys = append(apiKeys, key)
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(apiKeys); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}
}

// CreateAPIKey creates a new API key (admin only)
func (h *AuthHandler) CreateAPIKey(w http.ResponseWriter, r *http.Request) {
	// Generate a random API key
	apiKey := generateRandomString(32)

	// Add to config
	h.config.APIKeys[apiKey] = true

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]string{"api_key": apiKey}); err != nil {
		h.logger.WithError(err).Error("Failed to encode response")
	}

	h.logger.Info("API key created successfully")
}

// RevokeAPIKey revokes an API key (admin only)
func (h *AuthHandler) RevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	key := vars["key"]

	if _, ok := h.config.APIKeys[key]; !ok {
		http.Error(w, `{"error": "Not Found", "message": "API key not found"}`, http.StatusNotFound)
		return
	}

	delete(h.config.APIKeys, key)

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"message": "API key revoked successfully"}`))

	h.logger.Info("API key revoked successfully")
}

// generateRandomString generates a random string for API keys
func generateRandomString(length int) string {
	// Simple implementation - in production, use crypto/rand
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	result := make([]byte, length)
	for i := range result {
		result[i] = charset[i%len(charset)]
	}
	return string(result)
}
