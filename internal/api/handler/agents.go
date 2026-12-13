package handler

import (
	"encoding/json"
	"net/http"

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

// RegisterRoutes registers agent-related routes
func (h *AgentHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/api/agents", h.ListAgents).Methods("GET")
	router.HandleFunc("/api/agents/{id}", h.GetAgent).Methods("GET")
	router.HandleFunc("/api/agents/{id}/status", h.GetAgentStatus).Methods("GET")
	router.HandleFunc("/api/agents/{id}/state", h.GetAgentState).Methods("GET")
	router.HandleFunc("/api/agents/{id}/stop", h.StopAgent).Methods("POST")
	router.HandleFunc("/api/agents/{id}/start", h.StartAgent).Methods("POST")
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

	if err := agent.Stop(r.Context()); err != nil {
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

	go func() {
		if err := agent.Start(r.Context()); err != nil {
			h.logger.WithField("agent_id", id).Errorf("Failed to start agent: %v", err)
		}
	}()

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Agent started successfully",
		"id":      id,
	})
}
