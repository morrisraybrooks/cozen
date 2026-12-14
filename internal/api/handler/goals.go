package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
	"github.com/morrisraybrooks/cozen/internal/api/middleware"
)

// GoalsHandler is the front door to the agent pipeline. Submitting a goal
// writes a "goal" node to the graph; the Planner polls for those, breaks
// each into intents, and the Workers run them. Before this existed there
// was no way to tell the harness what to work on.
type GoalsHandler struct {
	graph  core.GraphClient
	logger *logrus.Entry
}

// NewGoalsHandler creates the handler.
func NewGoalsHandler(graph core.GraphClient) *GoalsHandler {
	return &GoalsHandler{
		graph:  graph,
		logger: logrus.WithField("handler", "goals"),
	}
}

// RegisterRoutes registers the goal routes on an "/api" subrouter.
func (h *GoalsHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/goals", h.CreateGoal).Methods("POST")
	router.HandleFunc("/goals", h.ListGoals).Methods("GET")
}

// createGoalRequest is the submission form's payload.
type createGoalRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Target      string `json:"target"`
	TargetType  string `json:"target_type"` // ip | domain | url
	Scope       string `json:"scope"`
	Authorized  bool   `json:"authorized"`
}

// validTargetTypes are the target kinds the Planner and Workers understand.
var validTargetTypes = map[string]bool{"ip": true, "domain": true, "url": true}

// CreateGoal validates a submission and writes a pending goal to the graph.
//
// Submitting a goal can cause the Workers to run security tools against the
// target, so it refuses unless the operator has affirmed they are
// authorized to test it. That is a claim the operator makes, recorded on
// the goal; it is not something the server can verify.
func (h *GoalsHandler) CreateGoal(w http.ResponseWriter, r *http.Request) {
	var req createGoalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "could not read the request: "+err.Error())
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	req.Target = strings.TrimSpace(req.Target)
	req.TargetType = strings.ToLower(strings.TrimSpace(req.TargetType))

	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "a title is required")
		return
	}
	if req.Target == "" {
		writeError(w, http.StatusBadRequest, "a target is required")
		return
	}
	if !validTargetTypes[req.TargetType] {
		writeError(w, http.StatusBadRequest,
			"target_type must be one of: ip, domain, url")
		return
	}
	if !req.Authorized {
		writeError(w, http.StatusBadRequest,
			"the pipeline runs security tools against the target; "+
				"set authorized=true only if you are permitted to test it")
		return
	}

	operatorID := ""
	if user, ok := middleware.GetUserInfo(r); ok {
		operatorID = user.Username
	}

	data := map[string]interface{}{
		"title":       req.Title,
		"description": req.Description,
		"operator_id": operatorID,
		"status":      "pending",
		"scope_boundaries": map[string]interface{}{
			"target":      req.Target,
			"target_type": req.TargetType,
			"scope":       strings.TrimSpace(req.Scope),
			"authorized":  true,
		},
	}

	node, err := h.graph.CreateNode(r.Context(), string(core.NodeTypeGoal), data)
	if err != nil {
		h.logger.WithError(err).Error("Could not create the goal")
		writeError(w, http.StatusInternalServerError, "could not store the goal: "+err.Error())
		return
	}

	h.logger.WithFields(logrus.Fields{
		"goal_id": node.ID,
		"target":  req.Target,
	}).Info("Goal submitted")

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"id":     node.ID,
		"title":  req.Title,
		"target": req.Target,
		"status": "pending",
	})
}

// goalView is one row in the goals list, with progress rolled up from its
// intents.
type goalView struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Target    string `json:"target"`
	Status    string `json:"status"`
	Intents   int    `json:"intents"`
	Completed int    `json:"completed"`
	Failed    int    `json:"failed"`
	CreatedAt string `json:"created_at"`
}

// ListGoals returns every goal, newest first, with a count of how its
// intents are going so the console can show progress.
func (h *GoalsHandler) ListGoals(w http.ResponseWriter, r *http.Request) {
	goalNodes, err := h.graph.QueryNodes(r.Context(),
		map[string]interface{}{"type": string(core.NodeTypeGoal)}, 200, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read goals: "+err.Error())
		return
	}

	// One pass over intents, bucketed by goal, so the list is a single
	// extra query rather than one per goal.
	intentNodes, err := h.graph.QueryNodes(r.Context(),
		map[string]interface{}{"type": string(core.NodeTypeIntent)}, 1000, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read intents: "+err.Error())
		return
	}

	type tally struct{ total, done, failed int }
	byGoal := map[string]*tally{}
	for _, n := range intentNodes {
		goalID, _ := n.Data["goal_id"].(string)
		if goalID == "" {
			continue
		}
		t := byGoal[goalID]
		if t == nil {
			t = &tally{}
			byGoal[goalID] = t
		}
		t.total++
		switch status, _ := n.Data["status"].(string); status {
		case "completed":
			t.done++
		case "failed":
			t.failed++
		}
	}

	views := make([]goalView, 0, len(goalNodes))
	for _, n := range goalNodes {
		target := ""
		if scope, ok := n.Data["scope_boundaries"].(map[string]interface{}); ok {
			target, _ = scope["target"].(string)
		}
		v := goalView{
			ID:        n.ID,
			Title:     stringOr(n.Data["title"]),
			Target:    target,
			Status:    stringOr(n.Data["status"]),
			CreatedAt: n.CreatedAt.Format("2006-01-02 15:04:05"),
		}
		if t := byGoal[n.ID]; t != nil {
			v.Intents, v.Completed, v.Failed = t.total, t.done, t.failed
		}
		views = append(views, v)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{"goals": views})
}

func stringOr(v interface{}) string {
	s, _ := v.(string)
	return s
}
