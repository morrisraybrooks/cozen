package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/gorilla/mux"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// fakeGraph is a minimal in-memory GraphClient for the goal handler tests.
type fakeGraph struct {
	nodes []*core.Node
	err   error
}

func (f *fakeGraph) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	if f.err != nil {
		return nil, f.err
	}
	n := &core.Node{ID: "node-" + nodeType + "-x", Type: nodeType, Data: data, CreatedAt: time.Now()}
	f.nodes = append(f.nodes, n)
	return n, nil
}
func (f *fakeGraph) QueryNodes(ctx context.Context, filters map[string]interface{}, limit, offset int) ([]*core.Node, error) {
	var out []*core.Node
	for _, n := range f.nodes {
		if t, ok := filters["type"]; ok && n.Type != t {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}
func (f *fakeGraph) GetNode(context.Context, string) (*core.Node, error) { return nil, nil }
func (f *fakeGraph) UpdateNode(context.Context, string, map[string]interface{}) (*core.Node, error) {
	return nil, nil
}
func (f *fakeGraph) CreateEdge(context.Context, string, string, string, map[string]interface{}) (*core.Edge, error) {
	return nil, nil
}
func (f *fakeGraph) QueryEdges(context.Context, string, string, *string) ([]*core.Edge, error) {
	return nil, nil
}
func (f *fakeGraph) DeleteNode(context.Context, string) error { return nil }
func (f *fakeGraph) DeleteEdge(context.Context, string) error { return nil }

func goalsRouter(t *testing.T) (*fakeGraph, *mux.Router) {
	t.Helper()
	g := &fakeGraph{}
	h := NewGoalsHandler(g)
	router := mux.NewRouter()
	h.RegisterRoutes(router.PathPrefix("/api").Subrouter())
	return g, router
}

func TestCreateGoalStoresAPendingNode(t *testing.T) {
	g, router := goalsRouter(t)
	rec := do(t, router, "POST", "/api/goals", map[string]interface{}{
		"title": "scan the lab box", "target": "127.0.0.1",
		"target_type": "ip", "authorized": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(g.nodes) != 1 || g.nodes[0].Type != "goal" {
		t.Fatalf("expected one goal node, got %v", g.nodes)
	}
	if g.nodes[0].Data["status"] != "pending" {
		t.Errorf("status = %v, want pending", g.nodes[0].Data["status"])
	}
	scope := g.nodes[0].Data["scope_boundaries"].(map[string]interface{})
	if scope["target"] != "127.0.0.1" {
		t.Errorf("target = %v", scope["target"])
	}
}

// Submitting without affirming authorization must be refused: the goal
// would otherwise run tools against a target the operator never vouched for.
func TestCreateGoalRequiresAuthorization(t *testing.T) {
	g, router := goalsRouter(t)
	rec := do(t, router, "POST", "/api/goals", map[string]interface{}{
		"title": "scan", "target": "10.0.0.5", "target_type": "ip",
		"authorized": false,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(g.nodes) != 0 {
		t.Error("a goal was stored despite no authorization")
	}
}

func TestCreateGoalValidatesTargetType(t *testing.T) {
	_, router := goalsRouter(t)
	rec := do(t, router, "POST", "/api/goals", map[string]interface{}{
		"title": "x", "target": "y", "target_type": "banana", "authorized": true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestCreateGoalRequiresTargetAndTitle(t *testing.T) {
	_, router := goalsRouter(t)
	for _, body := range []map[string]interface{}{
		{"title": "", "target": "127.0.0.1", "target_type": "ip", "authorized": true},
		{"title": "x", "target": "", "target_type": "ip", "authorized": true},
	} {
		rec := do(t, router, "POST", "/api/goals", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %v: status = %d, want 400", body, rec.Code)
		}
	}
}

func TestListGoalsRollsUpIntentProgress(t *testing.T) {
	g, router := goalsRouter(t)
	g.nodes = append(g.nodes,
		&core.Node{ID: "g1", Type: "goal", Data: map[string]interface{}{
			"title": "G1", "status": "in_progress",
			"scope_boundaries": map[string]interface{}{"target": "127.0.0.1"},
		}, CreatedAt: time.Now()},
		&core.Node{ID: "i1", Type: "intent", Data: map[string]interface{}{"goal_id": "g1", "status": "completed"}},
		&core.Node{ID: "i2", Type: "intent", Data: map[string]interface{}{"goal_id": "g1", "status": "failed"}},
		&core.Node{ID: "i3", Type: "intent", Data: map[string]interface{}{"goal_id": "g1", "status": "pending"}},
	)
	rec := do(t, router, "GET", "/api/goals", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`"intents":3`, `"completed":1`, `"failed":1`, `"target":"127.0.0.1"`} {
		if !contains(body, want) {
			t.Errorf("response missing %s\n%s", want, body)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
