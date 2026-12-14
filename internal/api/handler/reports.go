package handler

import (
	"net/http"
	"sort"

	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// ReportsHandler serves the reports the Reporter agent compiles from scan
// findings. This is how the operator is kept in the loop: a finished goal
// produces a report, and these endpoints surface it to the console.
type ReportsHandler struct {
	graph  core.GraphClient
	logger *logrus.Entry
}

// NewReportsHandler creates the handler.
func NewReportsHandler(graph core.GraphClient) *ReportsHandler {
	return &ReportsHandler{
		graph:  graph,
		logger: logrus.WithField("handler", "reports"),
	}
}

// RegisterRoutes registers the report routes on an "/api" subrouter.
func (h *ReportsHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/reports", h.ListReports).Methods("GET")
	router.HandleFunc("/reports/{goalID}", h.GetReport).Methods("GET")
}

// reportView is one row in the reports list.
type reportView struct {
	GoalID      string `json:"goal_id"`
	Title       string `json:"title"`
	GeneratedAt string `json:"generated_at"`
	Total       int    `json:"total_findings"`
	Critical    int    `json:"critical_findings"`
	High        int    `json:"high_findings"`
	Medium      int    `json:"medium_findings"`
	Low         int    `json:"low_findings"`
}

// ListReports returns every compiled report, newest first.
func (h *ReportsHandler) ListReports(w http.ResponseWriter, r *http.Request) {
	nodes, err := h.graph.QueryNodes(r.Context(),
		map[string]interface{}{"type": "report"}, 500, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read reports: "+err.Error())
		return
	}

	views := make([]reportView, 0, len(nodes))
	for _, n := range nodes {
		views = append(views, reportView{
			GoalID:      stringOr(n.Data["goal_id"]),
			Title:       stringOr(n.Data["title"]),
			GeneratedAt: stringOr(n.Data["generated_at"]),
			Total:       intOr(n.Data["total_findings"]),
			Critical:    intOr(n.Data["critical_findings"]),
			High:        intOr(n.Data["high_findings"]),
			Medium:      intOr(n.Data["medium_findings"]),
			Low:         intOr(n.Data["low_findings"]),
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"reports": views})
}

// GetReport returns the full report for one goal, findings included.
func (h *ReportsHandler) GetReport(w http.ResponseWriter, r *http.Request) {
	goalID := mux.Vars(r)["goalID"]

	nodes, err := h.graph.QueryNodes(r.Context(),
		map[string]interface{}{"type": "report", "goal_id": goalID}, 1, 0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read report: "+err.Error())
		return
	}
	if len(nodes) == 0 {
		writeError(w, http.StatusNotFound, "no report for that goal yet")
		return
	}
	n := nodes[0]

	findings := extractFindings(n.Data["findings"])
	// Most severe first.
	sort.SliceStable(findings, func(i, j int) bool {
		return severityRank(findings[i]["severity"]) > severityRank(findings[j]["severity"])
	})

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"goal_id":           goalID,
		"title":             stringOr(n.Data["title"]),
		"generated_at":      stringOr(n.Data["generated_at"]),
		"executive_summary": stringOr(n.Data["executive_summary"]),
		"total_findings":    intOr(n.Data["total_findings"]),
		"critical_findings": intOr(n.Data["critical_findings"]),
		"high_findings":     intOr(n.Data["high_findings"]),
		"medium_findings":   intOr(n.Data["medium_findings"]),
		"low_findings":      intOr(n.Data["low_findings"]),
		"findings":          findings,
	})
}

func extractFindings(v interface{}) []map[string]interface{} {
	raw, ok := v.([]interface{})
	if !ok {
		return []map[string]interface{}{}
	}
	out := make([]map[string]interface{}, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out
}

func severityRank(v interface{}) int {
	switch stringOr(v) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func intOr(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}
