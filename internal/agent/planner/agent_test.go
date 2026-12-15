package planner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// MockGraphClient implements core.GraphClient for testing
type MockGraphClient struct {
	Nodes   []*core.Node
	Edges   []*core.Edge
	LastErr error
}

func (m *MockGraphClient) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	node := &core.Node{
		ID:        "node-" + string(rune(len(m.Nodes)+1)),
		Type:      nodeType,
		Data:      data,
		Metadata:  make(map[string]interface{}),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	m.Nodes = append(m.Nodes, node)
	return node, nil
}

func (m *MockGraphClient) GetNode(ctx context.Context, id string) (*core.Node, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	for _, n := range m.Nodes {
		if n.ID == id {
			return n, nil
		}
	}
	return nil, nil
}

func (m *MockGraphClient) UpdateNode(ctx context.Context, id string, data map[string]interface{}) (*core.Node, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	for i, n := range m.Nodes {
		if n.ID == id {
			m.Nodes[i].Data = data
			return m.Nodes[i], nil
		}
	}
	return nil, nil
}

func (m *MockGraphClient) QueryNodes(ctx context.Context, filters map[string]interface{}, limit, offset int) ([]*core.Node, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	var result []*core.Node
	for _, n := range m.Nodes {
		// Filter by type if specified
		if t, ok := filters["type"].(string); ok {
			if n.Type != t {
				continue
			}
		}
		// Filter by goal_id if specified
		if goalID, ok := filters["goal_id"].(string); ok {
			if n.Data["goal_id"] != goalID {
				continue
			}
		}
		result = append(result, n)
	}
	return result, nil
}

func (m *MockGraphClient) CreateEdge(ctx context.Context, sourceID, targetID, edgeType string, properties map[string]interface{}) (*core.Edge, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	edge := &core.Edge{
		ID:         "edge-" + string(rune(len(m.Edges)+1)),
		SourceID:   sourceID,
		TargetID:   targetID,
		Type:       edgeType,
		Properties: properties,
		CreatedAt:  time.Now(),
	}
	m.Edges = append(m.Edges, edge)
	return edge, nil
}

// Signature follows core.GraphClient: sourceID and targetID are plain
// strings. The mocks still took *string, so these packages' tests did
// not compile at all.
func (m *MockGraphClient) QueryEdges(ctx context.Context, sourceID string, targetID string, edgeType *string) ([]*core.Edge, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	return m.Edges, nil
}

func (m *MockGraphClient) DeleteNode(ctx context.Context, id string) error {
	if m.LastErr != nil {
		return m.LastErr
	}
	return nil
}

func (m *MockGraphClient) DeleteEdge(ctx context.Context, id string) error {
	if m.LastErr != nil {
		return m.LastErr
	}
	return nil
}

// MockLLMClient implements core.LLMClient for testing
type MockLLMClient struct{}

func (m *MockLLMClient) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	return &core.LLMResponse{
		Content: "{}",
	}, nil
}

func (m *MockLLMClient) SendStreamingRequest(ctx context.Context, req core.LLMRequest) (<-chan core.LLMResponse, error) {
	return nil, nil
}

// TestAgent_Creation tests agent creation
func TestAgent_Creation(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}

	agent := NewAgent(graphClient, llmClient, config)

	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}

	if agent.GetType() != core.AgentTypePlanner {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypePlanner, agent.GetType())
	}

	if agent.GetID() == "" {
		t.Error("Agent ID should not be empty")
	}
}

// TestCreateIntentsRuleBased tests rule-based intent creation
func TestCreateIntentsRuleBased(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{
		MaxIntentsPerCycle: 10,
		MaxActiveIntents:   20,
	}
	agent := NewAgent(graphClient, llmClient, config)

	goals := []*core.Goal{
		{
			ID:    "goal-1",
			Title: "Perform a vulnerability scan on 192.168.1.1",
			ScopeBoundaries: map[string]interface{}{
				"target":      "192.168.1.1",
				"target_type": "ip",
			},
		},
		{
			ID:    "goal-2",
			Title: "Enumerate network services on example.com",
			ScopeBoundaries: map[string]interface{}{
				"target":      "example.com",
				"target_type": "domain",
			},
		},
		{
			ID:    "goal-3",
			Title: "Test web application at https://app.example.com",
			ScopeBoundaries: map[string]interface{}{
				"target":      "https://app.example.com",
				"target_type": "url",
			},
		},
		{
			ID:    "goal-4",
			Title: "General security assessment",
			ScopeBoundaries: map[string]interface{}{
				"target":      "10.0.0.1",
				"target_type": "ip",
			},
		},
	}

	tests := []struct {
		name    string
		goal    *core.Goal
		wantMin int // Minimum number of intents expected
		wantMax int // Maximum number of intents expected
		checkFn func([]*core.Intent) bool
	}{
		{
			name:    "vulnerability scan",
			goal:    goals[0],
			wantMin: 1,
			wantMax: 2,
			checkFn: func(intents []*core.Intent) bool {
				for _, i := range intents {
					if strings.Contains(i.Title, "Vulnerability") || strings.Contains(i.Title, "Scan") {
						return true
					}
				}
				return false
			},
		},
		{
			name:    "network enumeration",
			goal:    goals[1],
			wantMin: 1,
			wantMax: 2,
			checkFn: func(intents []*core.Intent) bool {
				for _, i := range intents {
					if strings.Contains(i.Title, "Enumeration") || strings.Contains(i.Title, "Network") {
						return true
					}
				}
				return false
			},
		},
		{
			name:    "web testing",
			goal:    goals[2],
			wantMin: 1,
			wantMax: 2,
			checkFn: func(intents []*core.Intent) bool {
				for _, i := range intents {
					if strings.Contains(i.Title, "Web") || strings.Contains(i.Title, "Application") {
						return true
					}
				}
				return false
			},
		},
		{
			name:    "general assessment",
			goal:    goals[3],
			wantMin: 1,
			wantMax: 1,
			checkFn: func(intents []*core.Intent) bool {
				for _, i := range intents {
					if strings.Contains(i.Title, "General") {
						return true
					}
				}
				return false
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			intents, err := agent.createIntentsRuleBased(context.Background(), tt.goal)
			if err != nil {
				t.Fatalf("createIntentsRuleBased failed: %v", err)
			}

			if len(intents) < tt.wantMin {
				t.Errorf("Expected at least %d intents, got %d", tt.wantMin, len(intents))
			}

			if len(intents) > tt.wantMax {
				t.Errorf("Expected at most %d intents, got %d", tt.wantMax, len(intents))
			}

			if !tt.checkFn(intents) {
				t.Errorf("Intent check failed for %s", tt.name)
			}

			// Verify intent structure
			for _, intent := range intents {
				if intent.ID == "" {
					t.Error("Intent ID should not be empty")
				}
				if intent.GoalID != tt.goal.ID {
					t.Errorf("Expected GoalID %s, got %s", tt.goal.ID, intent.GoalID)
				}
				if intent.Title == "" {
					t.Error("Intent title should not be empty")
				}
				if intent.Status != string(core.IntentStatusPending) {
					t.Errorf("Expected status pending, got %s", intent.Status)
				}
				if intent.Priority <= 0 {
					t.Error("Intent priority should be positive")
				}
			}
		})
	}
}

// TestIsGoalComplete tests goal completion checking
func TestIsGoalComplete(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// Create a goal with completed status
	completedGoal := &core.Goal{
		ID:     "goal-1",
		Status: "completed",
	}

	// Create a goal with pending status
	pendingGoal := &core.Goal{
		ID:     "goal-2",
		Status: "pending",
	}

	t.Run("completed goal", func(t *testing.T) {
		result := agent.isGoalComplete(context.Background(), completedGoal)
		if !result {
			t.Error("Expected completed goal to be complete")
		}
	})

	t.Run("pending goal with no intents", func(t *testing.T) {
		result := agent.isGoalComplete(context.Background(), pendingGoal)
		if result {
			t.Error("Expected pending goal to be incomplete")
		}
	})

	t.Run("pending goal with completed intent", func(t *testing.T) {
		// Add an intent node for this goal
		graphClient.Nodes = append(graphClient.Nodes, &core.Node{
			ID:   "intent-1",
			Type: "intent",
			Data: map[string]interface{}{
				"goal_id": "goal-2",
				"status":  "completed",
			},
		})

		result := agent.isGoalComplete(context.Background(), pendingGoal)
		if !result {
			t.Error("Expected goal with completed intent to be complete")
		}
	})

	t.Run("pending goal with incomplete intent", func(t *testing.T) {
		// Clear and add an incomplete intent
		graphClient.Nodes = []*core.Node{
			{
				ID:   "intent-1",
				Type: "intent",
				Data: map[string]interface{}{
					"goal_id": "goal-2",
					"status":  "pending",
				},
			},
		}

		result := agent.isGoalComplete(context.Background(), pendingGoal)
		if result {
			t.Error("Expected goal with pending intent to be incomplete")
		}
	})
}

// TestLoadPendingGoals tests loading pending goals
func TestLoadPendingGoals(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// Add some goal nodes
	graphClient.Nodes = []*core.Node{
		{
			ID:   "goal-1",
			Type: "goal",
			Data: map[string]interface{}{
				"title":       "Test Goal 1",
				"status":      "pending",
				"target":      "192.168.1.1",
				"target_type": "ip",
			},
		},
		{
			ID:   "goal-2",
			Type: "goal",
			Data: map[string]interface{}{
				"title":       "Test Goal 2",
				"status":      "completed",
				"target":      "example.com",
				"target_type": "domain",
			},
		},
		{
			ID:   "goal-3",
			Type: "goal",
			Data: map[string]interface{}{
				"title":       "Test Goal 3",
				"status":      "pending",
				"target":      "10.0.0.1",
				"target_type": "ip",
			},
		},
	}

	goals, err := agent.LoadPendingGoals(context.Background())
	if err != nil {
		t.Fatalf("LoadPendingGoals failed: %v", err)
	}

	// Should return 2 pending goals (goal-1 and goal-3)
	if len(goals) != 2 {
		t.Errorf("Expected 2 goals, got %d", len(goals))
	}

	// Verify goal IDs
	goalIDs := make(map[string]bool)
	for _, g := range goals {
		goalIDs[g.ID] = true
	}
	if !goalIDs["goal-1"] || !goalIDs["goal-3"] {
		t.Error("Expected goal-1 and goal-3")
	}
	if goalIDs["goal-2"] {
		t.Error("Should not include completed goal-2")
	}
}

// TestStoreIntent tests intent storage
func TestStoreIntent(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// First, create a goal node
	goalNode := &core.Node{
		ID:   "goal-1",
		Type: "goal",
		Data: map[string]interface{}{
			"title":  "Test Goal",
			"status": "pending",
		},
	}
	graphClient.Nodes = append(graphClient.Nodes, goalNode)

	// Create an intent node
	intentNode := &core.Node{
		ID:   "intent-1",
		Type: "intent",
		Data: map[string]interface{}{
			"goal_id": "goal-1",
			"title":   "Test Intent",
			"status":  "pending",
		},
	}

	// Store the intent
	err := agent.storeIntent(context.Background(), intentNode)
	if err != nil {
		t.Fatalf("storeIntent failed: %v", err)
	}

	// Should have created intent node
	if len(graphClient.Nodes) < 2 {
		t.Error("Expected intent node to be created")
	}

	// Should have created edge
	if len(graphClient.Edges) < 1 {
		t.Error("Expected edge to be created")
	}

	// The edge target must be the id the graph actually assigned the
	// stored intent node, not the local pre-generated "intent-1" (which
	// was never inserted). Targeting a non-existent id is exactly the
	// foreign-key bug this asserts against.
	var storedIntentID string
	for _, n := range graphClient.Nodes {
		if n.Type == "intent" {
			storedIntentID = n.ID
		}
	}
	if storedIntentID == "" {
		t.Fatal("no intent node was stored")
	}

	if len(graphClient.Edges) > 0 {
		edge := graphClient.Edges[0]
		if edge.SourceID != "goal-1" {
			t.Errorf("Expected source ID goal-1, got %s", edge.SourceID)
		}
		if edge.TargetID != storedIntentID {
			t.Errorf("edge target %q does not match stored intent node %q (FK would fail)", edge.TargetID, storedIntentID)
		}
		if n, _ := graphClient.GetNode(context.Background(), edge.TargetID); n == nil {
			t.Errorf("edge target node %q does not exist in the graph", edge.TargetID)
		}
		if edge.Type != "contains" {
			t.Errorf("Expected edge type contains, got %s", edge.Type)
		}
	}
}

// TestExtractString tests the extractString helper
func TestExtractString(t *testing.T) {
	tests := []struct {
		name string
		m    map[string]interface{}
		key  string
		want string
	}{
		{
			name: "string value",
			m:    map[string]interface{}{"key": "value"},
			key:  "key",
			want: "value",
		},
		{
			name: "missing key",
			m:    map[string]interface{}{"other": "value"},
			key:  "key",
			want: "",
		},
		{
			name: "non-string value",
			m:    map[string]interface{}{"key": 123},
			key:  "key",
			want: "",
		},
		{
			name: "nil map",
			m:    nil,
			key:  "key",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractString(tt.m, tt.key)
			if got != tt.want {
				t.Errorf("extractString(%v, %s) = %s, want %s", tt.m, tt.key, got, tt.want)
			}
		})
	}
}

// TestUpdateGoalStatus tests goal status update
func TestUpdateGoalStatus(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// Create a goal node
	goalNode := &core.Node{
		ID:   "goal-1",
		Type: "goal",
		Data: map[string]interface{}{
			"title":  "Test Goal",
			"status": "pending",
		},
	}
	graphClient.Nodes = append(graphClient.Nodes, goalNode)

	// Create goal
	goal := &core.Goal{
		ID:        "goal-1",
		Title:     "Test Goal",
		Status:    "completed",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	// Update status
	err := agent.updateGoalStatus(context.Background(), goal)
	if err != nil {
		t.Fatalf("updateGoalStatus failed: %v", err)
	}

	// Verify node was updated
	if len(graphClient.Nodes) != 1 {
		t.Error("Expected 1 node")
	}

	updatedNode := graphClient.Nodes[0]
	if updatedNode.Data["status"] != "completed" {
		t.Errorf("Expected status completed, got %v", updatedNode.Data["status"])
	}
}

// TestPlanCreatesIntentsWithoutDeadlock is a regression test. plan() holds
// a.mu for the whole cycle and used to call CreateIntentsForGoal, which
// takes a.mu again. Go mutexes are not reentrant, so the planner deadlocked
// the first time a goal was ever submitted. This runs plan() with a pending
// goal under a deadline and fails if it hangs or creates no intents.
func TestPlanCreatesIntentsWithoutDeadlock(t *testing.T) {
	graphClient := &MockGraphClient{
		Nodes: []*core.Node{
			{
				ID:   "goal-deadlock",
				Type: "goal",
				Data: map[string]interface{}{
					"title":  "Enumerate services on the lab box",
					"status": "pending",
					"scope_boundaries": map[string]interface{}{
						"target":      "127.0.0.1",
						"target_type": "ip",
					},
				},
			},
		},
	}
	agent := NewAgent(graphClient, &MockLLMClient{}, &Config{
		MaxIntentsPerCycle: 10, MaxActiveIntents: 20,
	})

	done := make(chan error, 1)
	go func() { done <- agent.plan(context.Background()) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("plan() returned an error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("plan() deadlocked on a pending goal")
	}

	intents := 0
	for _, n := range graphClient.Nodes {
		if n.Type == "intent" {
			intents++
		}
	}
	if intents == 0 {
		t.Fatal("plan() created no intents for a pending goal")
	}
}

// TestPlanCycle_ResolvesGoalWhenIntentsComplete is the regression test for
// goals stuck at "waiting for the Planner"/PENDING forever: once a goal's
// intents are all completed in the graph, a planning cycle must flip the
// goal's own status to completed.
func TestPlanCycle_ResolvesGoalWhenIntentsComplete(t *testing.T) {
	graph := &MockGraphClient{
		Nodes: []*core.Node{
			{ID: "goal-1", Type: "goal", Data: map[string]interface{}{
				"title":  "Scan the ODROID",
				"status": "pending",
			}},
			{ID: "intent-1", Type: "intent", Data: map[string]interface{}{
				"goal_id": "goal-1",
				"title":   "Vulnerability Scan",
				"status":  "completed",
			}},
		},
	}
	agent := NewAgent(graph, &MockLLMClient{}, &Config{})

	if err := agent.plan(context.Background()); err != nil {
		t.Fatalf("plan: %v", err)
	}

	// The goal node in the graph must now be completed.
	var goalStatus string
	for _, n := range graph.Nodes {
		if n.ID == "goal-1" {
			goalStatus, _ = n.Data["status"].(string)
		}
	}
	if goalStatus != "completed" {
		t.Fatalf("goal status = %q, want completed", goalStatus)
	}
}

// TestPlanCycle_GoalStaysOpenWhileIntentRuns guards against closing a goal
// too early: a still-running intent must leave the goal pending.
func TestPlanCycle_GoalStaysOpenWhileIntentRuns(t *testing.T) {
	graph := &MockGraphClient{
		Nodes: []*core.Node{
			{ID: "goal-1", Type: "goal", Data: map[string]interface{}{"status": "pending"}},
			{ID: "intent-1", Type: "intent", Data: map[string]interface{}{
				"goal_id": "goal-1", "status": "in_progress",
			}},
		},
	}
	agent := NewAgent(graph, &MockLLMClient{}, &Config{})
	if err := agent.plan(context.Background()); err != nil {
		t.Fatalf("plan: %v", err)
	}
	for _, n := range graph.Nodes {
		if n.ID == "goal-1" && n.Data["status"] != "pending" {
			t.Fatalf("goal closed early: status=%v", n.Data["status"])
		}
	}
}

// scriptedLLM returns a fixed reply (or error) so the planner's LLM path can
// be tested without a model.
type scriptedLLM struct {
	reply string
	err   error
}

func (s *scriptedLLM) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &core.LLMResponse{Content: s.reply}, nil
}
func (s *scriptedLLM) SendStreamingRequest(ctx context.Context, req core.LLMRequest) (<-chan core.LLMResponse, error) {
	return nil, nil
}

func TestParsePlanSteps(t *testing.T) {
	in := "Here is the plan:\n```json\n[{\"type\":\"network_enumeration\",\"priority\":1,\"description\":\"recon\"}," +
		"{\"type\":\"vulnerability_scan\",\"priority\":2}]\n```\nDone."
	steps, err := parsePlanSteps(in)
	if err != nil {
		t.Fatalf("parsePlanSteps: %v", err)
	}
	if len(steps) != 2 || steps[0].Type != "network_enumeration" || steps[1].Priority != 2 {
		t.Fatalf("unexpected steps: %+v", steps)
	}
	if _, err := parsePlanSteps("no array here"); err == nil {
		t.Error("expected error when no JSON array present")
	}
}

// ministral-8b does not always return a bare JSON array. These are the real
// shapes seen in the wild that used to fall back to keyword rules.
func TestParsePlanSteps_Robust(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{
			name: "object wrapper plan",
			in:   `{"plan":[{"type":"exposure_audit","priority":1,"description":"a"},{"type":"vulnerability_scan","priority":2}]}`,
			want: 2,
		},
		{
			name: "object wrapper steps with prose",
			in:   "Sure, here is the plan:\n{\"steps\": [{\"type\":\"credential_audit\",\"priority\":1}]}\nGood luck.",
			want: 1,
		},
		{
			name: "bare sequence no array brackets",
			in:   "{\"type\":\"exposure_audit\",\"priority\":1,\"description\":\"a\"}\n{\"type\":\"credential_audit\",\"priority\":2,\"description\":\"b\"}",
			want: 2,
		},
		{
			name: "fenced bare sequence",
			in:   "```json\n{\"type\":\"network_enumeration\",\"priority\":1}\n{\"type\":\"service_enumeration\",\"priority\":2}\n```",
			want: 2,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			steps, err := parsePlanSteps(c.in)
			if err != nil {
				t.Fatalf("parsePlanSteps(%s): %v", c.name, err)
			}
			if len(steps) != c.want {
				t.Fatalf("%s: got %d steps, want %d: %+v", c.name, len(steps), c.want, steps)
			}
		})
	}
}

func TestCreateIntentsLLM_ValidPlan(t *testing.T) {
	plan := `[{"type":"exposure_audit","priority":1,"description":"what's open"},
	          {"type":"credential_audit","priority":2},
	          {"type":"not_a_real_type","priority":3},
	          {"type":"exposure_audit","priority":4}]`
	agent := NewAgent(&MockGraphClient{}, &scriptedLLM{reply: plan},
		&Config{MaxIntentsPerCycle: 10, MaxActiveIntents: 20,
			LLMConfig: LLMConfig{Enabled: true}})
	goal := &core.Goal{ID: "g1", Title: "find the holes and exploit them",
		ScopeBoundaries: map[string]interface{}{"target": "192.168.0.169", "target_type": "ip"}}

	intents, err := agent.createIntentsLLM(context.Background(), goal)
	if err != nil {
		t.Fatalf("createIntentsLLM: %v", err)
	}
	// Two valid, deduped, order preserved; unknown type and duplicate dropped.
	if len(intents) != 2 {
		t.Fatalf("expected 2 intents, got %d: %+v", len(intents), intents)
	}
	if intents[0].Parameters["type"] != "exposure_audit" {
		t.Errorf("step 0 type = %v", intents[0].Parameters["type"])
	}
	if intents[1].Parameters["type"] != "credential_audit" {
		t.Errorf("step 1 type = %v", intents[1].Parameters["type"])
	}
	if intents[0].Parameters["target"] != "192.168.0.169" {
		t.Errorf("target not set: %v", intents[0].Parameters["target"])
	}
}

func TestCreateIntentsLLM_ErrorAndEmpty(t *testing.T) {
	goal := &core.Goal{ID: "g1", Title: "scan it",
		ScopeBoundaries: map[string]interface{}{"target": "10.0.0.1", "target_type": "ip"}}

	// Transport error -> error returned (caller falls back).
	a1 := NewAgent(&MockGraphClient{}, &scriptedLLM{err: context.DeadlineExceeded},
		&Config{MaxIntentsPerCycle: 10, LLMConfig: LLMConfig{Enabled: true}})
	if _, err := a1.createIntentsLLM(context.Background(), goal); err == nil {
		t.Error("expected error on transport failure")
	}

	// Answered but no valid steps -> empty slice, no error (caller falls back).
	a2 := NewAgent(&MockGraphClient{}, &scriptedLLM{reply: `[{"type":"bogus"}]`},
		&Config{MaxIntentsPerCycle: 10, LLMConfig: LLMConfig{Enabled: true}})
	intents, err := a2.createIntentsLLM(context.Background(), goal)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if len(intents) != 0 {
		t.Errorf("expected 0 valid intents, got %d", len(intents))
	}
}

func TestEnsureBaselineStepsAddsCredentialAudit(t *testing.T) {
	a := &Agent{}
	goal := &core.Goal{ID: "g1", ScopeBoundaries: map[string]interface{}{"target": "10.0.0.5", "target_type": "ip"}}
	// A plan with no credential audit gets one appended.
	in := []*core.Intent{createIntent("g1", "Service Enumeration", "x", 1, "10.0.0.5", "ip")}
	out := a.ensureBaselineSteps(goal, in)
	found := false
	for _, i := range out {
		if extractString(i.Parameters, "type") == "credential_audit" {
			found = true
		}
	}
	if !found {
		t.Fatalf("credential_audit not added; got %d intents", len(out))
	}
	// A plan that already has one is unchanged.
	in2 := []*core.Intent{createIntent("g1", "Credential Audit", "x", 1, "10.0.0.5", "ip")}
	if got := a.ensureBaselineSteps(goal, in2); len(got) != 1 {
		t.Fatalf("duplicate credential_audit added; got %d", len(got))
	}
}
