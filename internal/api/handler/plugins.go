// Package handler provides HTTP handlers for the API
// This file handles plugin-related requests
package handler

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/plugin"
)

// PluginHandler handles HTTP requests related to plugins
type PluginHandler struct {
	PluginManager *plugin.PluginManager
	PluginExecutor *plugin.PluginExecutor
	logger        *logrus.Entry
}

// NewPluginHandler creates a new plugin handler
func NewPluginHandler(manager *plugin.PluginManager, executor *plugin.PluginExecutor) *PluginHandler {
	return &PluginHandler{
		PluginManager: manager,
		PluginExecutor: executor,
		logger:        logrus.WithField("handler", "plugins"),
	}
}

// RegisterRoutes registers plugin-related routes
func (h *PluginHandler) RegisterRoutes(router *mux.Router) {
	// Plugin management
	router.HandleFunc("/api/plugins", h.ListPlugins).Methods("GET")
	router.HandleFunc("/api/plugins/{id}", h.GetPlugin).Methods("GET")
	router.HandleFunc("/api/plugins/reload", h.ReloadPlugins).Methods("POST")

	// Plugin categories and tags
	router.HandleFunc("/api/plugins/categories", h.ListCategories).Methods("GET")
	router.HandleFunc("/api/plugins/tags", h.ListTags).Methods("GET")
	router.HandleFunc("/api/plugins/category/{category}", h.GetPluginsByCategory).Methods("GET")
	router.HandleFunc("/api/plugins/tag/{tag}", h.GetPluginsByTag).Methods("GET")

	// Plugin execution
	router.HandleFunc("/api/plugins/{id}/execute", h.ExecutePlugin).Methods("POST")
	router.HandleFunc("/api/plugins/{id}/execute/async", h.ExecutePluginAsync).Methods("POST")

	// Plugin enable/disable
	router.HandleFunc("/api/plugins/{id}/enable", h.EnablePlugin).Methods("POST")
	router.HandleFunc("/api/plugins/{id}/disable", h.DisablePlugin).Methods("POST")

	// Execution status
	router.HandleFunc("/api/executions", h.ListExecutions).Methods("GET")
	router.HandleFunc("/api/executions/{id}", h.GetExecution).Methods("GET")
	router.HandleFunc("/api/executions/{id}/cancel", h.CancelExecution).Methods("POST")

	// Plugin stats
	router.HandleFunc("/api/plugins/stats", h.GetPluginStats).Methods("GET")
	router.HandleFunc("/api/executions/stats", h.GetExecutionStats).Methods("GET")
}

// ListPlugins returns all plugins
func (h *PluginHandler) ListPlugins(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	plugins := h.PluginManager.GetAllPlugins()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(plugins)
}

// GetPlugin returns a specific plugin
func (h *PluginHandler) GetPlugin(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	plugin, ok := h.PluginManager.GetPlugin(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(plugin)
}

// ReloadPlugins reloads all plugins
func (h *PluginHandler) ReloadPlugins(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	if err := h.PluginManager.ReloadPlugins(); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Plugins reloaded successfully",
		"count":   len(h.PluginManager.GetAllPlugins()),
	})
}

// ListCategories returns all plugin categories
func (h *PluginHandler) ListCategories(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	categories := h.PluginManager.GetPluginCategories()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(categories)
}

// ListTags returns all plugin tags
func (h *PluginHandler) ListTags(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	tags := h.PluginManager.GetAllTags()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tags)
}

// GetPluginsByCategory returns plugins filtered by category
func (h *PluginHandler) GetPluginsByCategory(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	category := vars["category"]

	plugins := h.PluginManager.GetPluginsByCategory(category)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(plugins)
}

// GetPluginsByTag returns plugins filtered by tag
func (h *PluginHandler) GetPluginsByTag(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	tag := vars["tag"]

	plugins := h.PluginManager.GetPluginsByTag(tag)
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(plugins)
}

// ExecutePlugin executes a plugin synchronously
func (h *PluginHandler) ExecutePlugin(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	// Parse request body for arguments
	var requestBody struct {
		Args    []string `json:"args"`
		Options struct {
			WorkingDir string            `json:"working_dir"`
			Env        map[string]string `json:"env"`
			Timeout    int               `json:"timeout"`
			RequireSafe bool              `json:"require_safe"`
			Input      string            `json:"input"`
			Target     string            `json:"target"`
		} `json:"options"`
	}

	if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Invalid request body",
		})
		return
	}

	// Execute the plugin
	result, err := h.PluginExecutor.Execute(
		id,
		requestBody.Args,
		plugin.ExecuteOptions{
			WorkingDir:   requestBody.Options.WorkingDir,
			Env:          requestBody.Options.Env,
			Timeout:      requestBody.Options.Timeout,
			RequireSafe:  requestBody.Options.RequireSafe,
			Input:        requestBody.Options.Input,
			Target:       requestBody.Options.Target,
		},
	)

	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error":       err.Error(),
			"execution_id": result.ID,
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// ExecutePluginAsync executes a plugin asynchronously
func (h *PluginHandler) ExecutePluginAsync(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	// Parse request body for arguments
	var requestBody struct {
		Args    []string `json:"args"`
		Options struct {
			WorkingDir string            `json:"working_dir"`
			Env        map[string]string `json:"env"`
			Timeout    int               `json:"timeout"`
			RequireSafe bool              `json:"require_safe"`
			Input      string            `json:"input"`
			Target     string            `json:"target"`
		} `json:"options"`
	}

	if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Invalid request body",
		})
		return
	}

	// Execute the plugin asynchronously
	result, err := h.PluginExecutor.ExecuteAsync(
		id,
		requestBody.Args,
		plugin.ExecuteOptions{
			WorkingDir:   requestBody.Options.WorkingDir,
			Env:          requestBody.Options.Env,
			Timeout:      requestBody.Options.Timeout,
			RequireSafe:  requestBody.Options.RequireSafe,
			Input:        requestBody.Options.Input,
			Target:       requestBody.Options.Target,
		},
	)

	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message":      "Plugin execution started",
		"execution_id": result.ID,
		"status":       result.Status,
	})
}

// EnablePlugin enables a plugin
func (h *PluginHandler) EnablePlugin(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	if err := h.PluginManager.EnablePlugin(id); err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Plugin enabled",
		"id":      id,
	})
}

// DisablePlugin disables a plugin
func (h *PluginHandler) DisablePlugin(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	if err := h.PluginManager.DisablePlugin(id); err != nil {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Plugin disabled",
		"id":      id,
	})
}

// ListExecutions returns all current executions
func (h *PluginHandler) ListExecutions(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	executions := h.PluginExecutor.GetAllExecutions()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(executions)
}

// GetExecution returns a specific execution
func (h *PluginHandler) GetExecution(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	result, ok := h.PluginExecutor.GetExecution(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// CancelExecution cancels an ongoing execution
func (h *PluginHandler) CancelExecution(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	vars := mux.Vars(r)
	id := vars["id"]

	if err := h.PluginExecutor.CancelExecution(id); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"message": "Execution cancelled",
		"id":      id,
	})
}

// GetPluginStats returns plugin manager statistics
func (h *PluginHandler) GetPluginStats(w http.ResponseWriter, r *http.Request) {
	if h.PluginManager == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin manager not initialized",
		})
		return
	}

	stats := h.PluginManager.GetStats()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

// GetExecutionStats returns execution statistics
func (h *PluginHandler) GetExecutionStats(w http.ResponseWriter, r *http.Request) {
	if h.PluginExecutor == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": "Plugin executor not initialized",
		})
		return
	}

	stats := h.PluginExecutor.GetStats()
	
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}
