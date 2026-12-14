package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
	"github.com/morrisraybrooks/cozen/internal/api/handler"
	"github.com/morrisraybrooks/cozen/internal/api/middleware"
	"github.com/morrisraybrooks/cozen/internal/llm"
	"github.com/morrisraybrooks/cozen/internal/proxy"
)

// Handler holds all API handlers
type Handler struct {
	AgentHandler    *handler.AgentHandler
	ProxyHandler    *handler.ProxyHandler
	WebSocketHandler *handler.WebSocketHandler
	AuthHandler     *handler.AuthHandler
	AuthConfig      *middleware.AuthConfig
	Logger          *logrus.Entry

	// Orchestrator is kept so the WebSocket chat route can reach the agents.
	Orchestrator *core.AgentOrchestrator

	// LLMHandler serves the model pool. It is nil until SetLLMPool is called.
	LLMHandler *handler.LLMHandler

	// GoalsHandler is the front door to the agent pipeline. Nil until
	// SetGoalStore is called.
	GoalsHandler *handler.GoalsHandler

	// ReportsHandler serves compiled reports. Nil until SetGoalStore.
	ReportsHandler *handler.ReportsHandler

	// SystemInfo is the sanitized configuration shown on the console's
	// Settings page. main owns the real Config struct, so it fills this in.
	// Never put the database password or any key in here.
	SystemInfo map[string]interface{}
}

// SetLLMPool wires the model pool into the API. Call it before
// RegisterRoutes, or the pool routes are not served.
func (h *Handler) SetLLMPool(pool *llm.Pool, store *llm.Store) {
	h.LLMHandler = handler.NewLLMHandler(pool, store)
}

// SetGoalStore wires goal submission into the API. Call it before
// RegisterRoutes, or the goal routes are not served.
func (h *Handler) SetGoalStore(graph core.GraphClient) {
	h.GoalsHandler = handler.NewGoalsHandler(graph)
	h.ReportsHandler = handler.NewReportsHandler(graph)
}

// SetSystemInfo sets the sanitized configuration served at /api/config.
func (h *Handler) SetSystemInfo(info map[string]interface{}) {
	h.SystemInfo = info
}

// GetConfig serves the sanitized configuration for the Settings page.
func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	info := h.SystemInfo
	if info == nil {
		info = map[string]interface{}{}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(info); err != nil {
		h.Logger.WithError(err).Error("Failed to encode config")
	}
}

// NewHandler creates a new API handler
func NewHandler(proxyServer *proxy.Server) (*Handler, error) {
	// Create agent orchestrator (simplified for Phase 1)
	// Full implementation will be added in later phases
	orchestrator := core.NewAgentOrchestrator(nil, nil, nil, map[string]interface{}{})

	// Create WebSocket handler
	wsHandler := handler.NewWebSocketHandler()
	wsHandler.Run()

	// Create auth handler with default config
	authConfig := middleware.DefaultAuthConfig()
	authHandler := handler.NewAuthHandler(authConfig)

	h := &Handler{
		AgentHandler:    handler.NewAgentHandler(orchestrator),
		ProxyHandler:    handler.NewProxyHandler(proxyServer),
		WebSocketHandler: wsHandler,
		AuthHandler:     authHandler,
		AuthConfig:      authConfig,
		Orchestrator:    orchestrator,
		Logger:          logrus.WithField("component", "api"),
	}

	return h, nil
}

// NewHandlerWithOrchestrator creates a new API handler with a custom orchestrator
func NewHandlerWithOrchestrator(proxyServer *proxy.Server, orchestrator *core.AgentOrchestrator) (*Handler, error) {
	// Create WebSocket handler with orchestrator
	wsHandler := handler.NewWebSocketHandler()
	wsHandler.Run()

	// Create auth handler with default config
	authConfig := middleware.DefaultAuthConfig()
	authHandler := handler.NewAuthHandler(authConfig)

	h := &Handler{
		AgentHandler:    handler.NewAgentHandler(orchestrator),
		ProxyHandler:    handler.NewProxyHandler(proxyServer),
		WebSocketHandler: wsHandler,
		AuthHandler:     authHandler,
		AuthConfig:      authConfig,
		Orchestrator:    orchestrator,
		Logger:          logrus.WithField("component", "api"),
	}

	return h, nil
}

// RegisterRoutes registers all API routes
func RegisterRoutes(router *mux.Router, h *Handler) {
	// Create middleware
	authMiddleware := middleware.AuthMiddleware(h.AuthConfig)
	adminMiddleware := middleware.AdminMiddleware
	roleMiddleware := middleware.RoleMiddleware

	// ========== PUBLIC ROUTES (No Authentication Required) ==========

	// Health checks
	router.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status": "ok"}`))
	}).Methods("GET")

	router.HandleFunc("/api/ws/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status": "ok", "ws_clients": ` + fmt.Sprint(h.WebSocketHandler.GetClientCount()) + `}`))
	}).Methods("GET")

	// Authentication routes
	h.AuthHandler.RegisterRoutes(router)

	// ========== PROTECTED ROUTES (Authentication Required) ==========

	// Apply auth middleware to all protected routes
	protectedRouter := router.PathPrefix("/api").Subrouter()
	protectedRouter.Use(authMiddleware)

	// Agent routes
	protectedRouter.HandleFunc("/agents", h.AgentHandler.ListAgents).Methods("GET")
	protectedRouter.HandleFunc("/agents/{id}", h.AgentHandler.GetAgent).Methods("GET")
	protectedRouter.HandleFunc("/agents/{id}/status", h.AgentHandler.GetAgentStatus).Methods("GET")
	protectedRouter.HandleFunc("/agents/{id}/state", h.AgentHandler.GetAgentState).Methods("GET")
	protectedRouter.HandleFunc("/agents/{id}/stop", h.AgentHandler.StopAgent).Methods("POST")
	protectedRouter.HandleFunc("/agents/{id}/start", h.AgentHandler.StartAgent).Methods("POST")

	// Sanitized server/database configuration for the Settings page.
	protectedRouter.HandleFunc("/config", h.GetConfig).Methods("GET")

	// Model pool: endpoints, per-agent assignment and health.
	if h.LLMHandler != nil {
		h.LLMHandler.RegisterRoutes(protectedRouter)
	}

	// Goals: the front door to the agent pipeline.
	if h.ReportsHandler != nil {
		h.ReportsHandler.RegisterRoutes(protectedRouter)
	}
	if h.GoalsHandler != nil {
		h.GoalsHandler.RegisterRoutes(protectedRouter)
	}

	// Proxy routes
	h.ProxyHandler.RegisterRoutes(protectedRouter)

	// WebSocket routes.
	// These go on the ROOT router, not protectedRouter: the console dials
	// /ws/chat, and a browser cannot attach an Authorization header to a
	// WebSocket handshake. The handler validates a ?token= parameter itself.
	h.WebSocketHandler.SetAuthConfig(h.AuthConfig)
	h.registerChatBridge()
	h.WebSocketHandler.RegisterRoutes(router)

	// User routes (require authentication)
	protectedRouter.HandleFunc("/auth/me", h.AuthHandler.GetCurrentUser).Methods("GET")
	protectedRouter.HandleFunc("/auth/logout", h.AuthHandler.Logout).Methods("POST")

	// ========== ADMIN ROUTES (Admin Privileges Required) ==========

	// Create admin subrouter
	adminRouter := protectedRouter.PathPrefix("").Subrouter()
	adminRouter.Use(adminMiddleware)

	// User management (admin only)
	adminRouter.HandleFunc("/auth/users", h.AuthHandler.ListUsers).Methods("GET")
	adminRouter.HandleFunc("/auth/users/{id}", h.AuthHandler.GetUser).Methods("GET")
	adminRouter.HandleFunc("/auth/users", h.AuthHandler.CreateUser).Methods("POST")
	adminRouter.HandleFunc("/auth/users/{id}", h.AuthHandler.UpdateUser).Methods("PUT")
	adminRouter.HandleFunc("/auth/users/{id}", h.AuthHandler.DeleteUser).Methods("DELETE")

	// API key management (admin only)
	adminRouter.HandleFunc("/auth/api-keys", h.AuthHandler.ListAPIKeys).Methods("GET")
	adminRouter.HandleFunc("/auth/api-keys", h.AuthHandler.CreateAPIKey).Methods("POST")
	adminRouter.HandleFunc("/auth/api-keys/{key}", h.AuthHandler.RevokeAPIKey).Methods("DELETE")

	// Agent management (admin only)
	adminRouter.HandleFunc("/agents/{id}/stop", h.AgentHandler.StopAgent).Methods("POST")
	adminRouter.HandleFunc("/agents/{id}/start", h.AgentHandler.StartAgent).Methods("POST")

	// ========== ROLE-BASED ROUTES ==========

	// Operator routes (require operator role)
	operatorRouter := protectedRouter.PathPrefix("").Subrouter()
	operatorRouter.Use(roleMiddleware([]string{"operator", "admin"}))

	// Operator can execute agents
	operatorRouter.HandleFunc("/agents/{id}/start", h.AgentHandler.StartAgent).Methods("POST")

	// ========== SERVE STATIC FILES ==========

	// Redirect root to console
	router.HandleFunc("/", h.ServeConsole)
}

// ServeConsole serves the embedded Next.js console
func (h *Handler) ServeConsole(w http.ResponseWriter, r *http.Request) {
	// Redirect to the web console
	http.Redirect(w, r, "/console/", http.StatusFound)
}

// GetAuthConfig returns the authentication configuration
func (h *Handler) GetAuthConfig() *middleware.AuthConfig {
	return h.AuthConfig
}

// SetAuthConfig sets the authentication configuration
func (h *Handler) SetAuthConfig(config *middleware.AuthConfig) {
	h.AuthConfig = config
	// Update the auth handler's config if it exists
	if h.AuthHandler != nil {
		h.AuthHandler = handler.NewAuthHandler(config)
	}
}
