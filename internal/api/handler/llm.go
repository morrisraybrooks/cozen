package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/llm"
)

// maskedKey is what the console sees in place of a stored API key.
// Sending it back on save means "keep the key you already have".
const maskedKey = "__COZEN_KEEP__"

// AgentRoles are the roles a model can be assigned to, in the order the
// console shows them.
var AgentRoles = []string{"goals", "planner", "worker", "chat", "reporter", "retester"}

// LLMHandler serves the model pool to the console.
type LLMHandler struct {
	pool   *llm.Pool
	store  *llm.Store
	logger *logrus.Entry
}

// NewLLMHandler creates the handler.
func NewLLMHandler(pool *llm.Pool, store *llm.Store) *LLMHandler {
	return &LLMHandler{
		pool:   pool,
		store:  store,
		logger: logrus.WithField("handler", "llm"),
	}
}

// RegisterRoutes registers the pool routes on an "/api" subrouter.
func (h *LLMHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/llm/pool", h.GetPool).Methods("GET")
	router.HandleFunc("/llm/pool", h.SavePool).Methods("PUT")
	router.HandleFunc("/llm/pool/test", h.TestModel).Methods("POST")
}

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// maskConfig replaces stored API keys so they never reach the browser.
func maskConfig(cfg llm.Config) llm.Config {
	out := cfg
	out.Models = make([]llm.ModelSpec, len(cfg.Models))
	copy(out.Models, cfg.Models)
	for i := range out.Models {
		if out.Models[i].APIKey != "" {
			out.Models[i].APIKey = maskedKey
		}
	}
	return out
}

// unmaskConfig restores keys the console sent back masked.
func unmaskConfig(incoming llm.Config, current llm.Config) llm.Config {
	existing := map[string]string{}
	for _, m := range current.Models {
		existing[m.Name] = m.APIKey
	}

	out := incoming
	out.Models = make([]llm.ModelSpec, len(incoming.Models))
	copy(out.Models, incoming.Models)
	for i := range out.Models {
		if out.Models[i].APIKey == maskedKey {
			out.Models[i].APIKey = existing[out.Models[i].Name]
		}
	}
	return out
}

// GetPool returns the pool configuration, with keys masked, plus live health.
func (h *LLMHandler) GetPool(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config":   maskConfig(h.pool.Config()),
		"health":   h.pool.Health(),
		"roles":    AgentRoles,
		"saved_to": h.store.Path(),
	})
}

// SavePool validates and applies a new configuration, then persists it.
// Agents pick the change up on their next request: each holds a client
// bound to a role, not to an endpoint.
func (h *LLMHandler) SavePool(w http.ResponseWriter, r *http.Request) {
	var incoming llm.Config
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		writeError(w, http.StatusBadRequest, "could not read the request: "+err.Error())
		return
	}

	merged := unmaskConfig(incoming, h.pool.Config())
	if err := merged.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	h.pool.SetConfig(merged)

	if err := h.store.Save(merged); err != nil {
		// The pool is already live; say the save failed so the operator
		// knows it will not survive a restart.
		h.logger.WithError(err).Error("Could not save the model pool")
		writeError(w, http.StatusInternalServerError,
			"the pool is active but could not be saved: "+err.Error())
		return
	}

	h.logger.WithField("models", len(merged.Models)).Info("Model pool updated")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"config": maskConfig(h.pool.Config()),
		"health": h.pool.Health(),
	})
}

// TestModel sends one small request to an endpoint so the operator can see
// whether a pod is actually answering.
func (h *LLMHandler) TestModel(w http.ResponseWriter, r *http.Request) {
	var spec llm.ModelSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		writeError(w, http.StatusBadRequest, "could not read the request: "+err.Error())
		return
	}

	// Allow testing a saved entry without the browser ever holding its key.
	if spec.APIKey == maskedKey {
		for _, m := range h.pool.Config().Models {
			if m.Name == spec.Name {
				spec.APIKey = m.APIKey
				break
			}
		}
	}

	single := llm.Config{Models: []llm.ModelSpec{spec}}
	if err := single.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	started := time.Now()
	resp, err := llm.Probe(ctx, spec)
	elapsed := time.Since(started)

	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":         false,
			"error":      err.Error(),
			"elapsed_ms": elapsed.Milliseconds(),
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"reply":      resp.Content,
		"model":      resp.Model,
		"elapsed_ms": elapsed.Milliseconds(),
	})
}
