package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// AgentHandler handles HTTP requests related to agents
type AgentHandler struct {
	orchestrator *core.AgentOrchestrator
	logger        *logrus.Entry
}

// NewAgentHandler creates a new agent handler
func NewAgentHandler(orchestrator *core.AgentOrchestrator) *AgentHandler {
	return &AgentHandler{
		orchestrator: orchestrator,
		logger:        logrus.WithField("handler", "agents"),
	}
}

// RegisterRoutes registers agent-related routes on an "/api" subrouter.
// The paths are relative: prefixing them with "/api" here produced
// "/api/api/agents", the same bug the proxy handler had.
func (h *AgentHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/agents", h.ListAgents).Methods("GET")
	router.HandleFunc("/agents/{id}", h.GetAgent).Methods("GET")
	router.HandleFunc("/agents/{id}/status", h.GetAgentStatus).Methods("GET")
	router.HandleFunc("/agents/{id}/state", h.GetAgentState).Methods("GET")
	router.HandleFunc("/agents/{id}/stop", h.StopAgent).Methods("POST")
	router.HandleFunc("/agents/{id}/start", h.StartAgent).Methods("POST")
}

// ListAgents returns a list of all agents
func (h *AgentHandler) ListAgents(w http.ResponseWriter, r *http.Request) {
	agents := h.orchestrator.GetAll()

	// Convert agents to a serializable format
	response := make([]map[string]interface{}, 0, len(agents))
	for _, agent := range agents {
		response = append(response, map[string]interface{}{
			"id":      agent.GetID(),
			"type":    agent.GetType(),
			"status":  agent.GetStatus(),
			"state":   agent.GetState(),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetAgent returns details of a specific agent
func (h *AgentHandler) GetAgent(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	agent, ok := h.orchestrator.GetAgent(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	response := map[string]interface{}{
		"id":      agent.GetID(),
		"type":    agent.GetType(),
		"status":  agent.GetStatus(),
		"state":   agent.GetState(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetAgentStatus returns the status of a specific agent
func (h *AgentHandler) GetAgentStatus(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	agent, ok := h.orchestrator.GetAgent(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	response := map[string]interface{}{
		"id":     agent.GetID(),
		"status": agent.GetStatus(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// GetAgentState returns the state of a specific agent
func (h *AgentHandler) GetAgentState(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	agent, ok := h.orchestrator.GetAgent(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	response := map[string]interface{}{
		"id":    agent.GetID(),
		"state": agent.GetState(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// StopAgent stops a specific agent
func (h *AgentHandler) StopAgent(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	agent, ok := h.orchestrator.GetAgent(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Bound the wait so a wedged agent cannot hold the request open, and do
	// not use r.Context(), which is cancelled the moment we respond.
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := agent.Stop(stopCtx); err != nil {
		h.logger.WithField("agent_id", id).Errorf("Failed to stop agent: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Agent stopped successfully",
		"id":      id,
	})
}

// StartAgent starts a specific agent
func (h *AgentHandler) StartAgent(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	id := vars["id"]

	agent, ok := h.orchestrator.GetAgent(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Refuse a second start rather than running two loops over one agent.
	if agent.GetStatus() == core.AgentStatusRunning {
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "agent is already running",
			"id":    id,
		})
		return
	}

	// context.Background(), not r.Context(): the request's context is
	// cancelled as soon as this response is written, which stopped the
	// agent again immediately.
	go func() {
		if err := agent.Start(context.Background()); err != nil {
			h.logger.WithField("agent_id", id).Errorf("Failed to start agent: %v", err)
		}
	}()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Agent started successfully",
		"id":      id,
	})
}
