// Package integration provides integration tests for the Cozen agent system
package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
	"github.com/morrisraybrooks/cozen/internal/agent/goals"
	"github.com/morrisraybrooks/cozen/internal/agent/planner"
	"github.com/morrisraybrooks/cozen/internal/agent/worker"
)

// TestAgentWorkflow tests the complete agent workflow: Goals → Planner → Worker
// This integration test tests agent communication and data flow without a real database
func TestAgentWorkflow(t *testing.T) {
	// Create mock graph client
	graphClient := NewMockGraphClient()
	
	// Create LLM clients (not heavily used in this test)
	llmClient := &MockLLMClient{}
	
	// Create agents
	goalsConfig := &goals.Config{
		MaxDescriptionLength: 5000,
		DefaultScope:        map[string]interface{}{"allow_all": true},
		DefaultRules:         map[string]interface{}{"timeout": 3600},
	}
	
	plannerConfig := &planner.Config{
		MaxIntentsPerCycle: 4,
		MaxActiveIntents:    20,
		CycleInterval:      1 * time.Second,
		MaxRetries:          3,
	}
	
	workerConfig := &worker.Config{
		WorkerID:     0,
		ToolTimeouts: map[string]time.Duration{"default": 5 * time.Second},
		WorkDir:      "/tmp/cozen-integration",
		Shell:        "/bin/bash",
	}
	
	goalsAgent := goals.NewAgent(graphClient, llmClient, goalsConfig)
	plannerAgent := planner.NewAgent(graphClient, llmClient, plannerConfig)
	workerAgent := worker.NewAgent(graphClient, llmClient, workerConfig)
	
	// Step 1: Goals Agent processes input
	ctx := context.Background()
	goalsInput := goals.Input{
		OperatorID: "test-operator",
		Prompt:     "Perform a vulnerability scan on 192.168.1.1",
		Target:     "192.168.1.1",
	}
	
	goal, err := goalsAgent.ProcessInput(ctx, goalsInput)
	if err != nil {
		t.Fatalf("Failed to process input: %v", err)
	}
	
	if goal == nil {
		t.Fatal("ProcessInput returned nil goal")
	}
	
	if goal.Title == "" {
		t.Error("Goal title should not be empty")
	}
	
	t.Logf("Created goal: %s", goal.Title)
	
	// Step 2: Store the goal
	if err := goalsAgent.StoreGoal(ctx, goal); err != nil {
		t.Fatalf("Failed to store goal: %v", err)
	}
	
	// Verify goal was stored
	if len(graphClient.Nodes) != 1 {
		t.Errorf("Expected 1 node (goal), got %d", len(graphClient.Nodes))
	}
	
	// Step 3: Test Planner's public methods
	// Load pending goals
	pendingGoals, err := plannerAgent.LoadPendingGoals(ctx)
	if err != nil {
		t.Fatalf("Failed to load pending goals: %v", err)
	}
	
	if len(pendingGoals) != 1 {
		t.Errorf("Expected 1 pending goal, got %d", len(pendingGoals))
	}
	
	// Create intents for the goal
	intents, err := plannerAgent.CreateIntentsForGoal(ctx, pendingGoals[0])
	if err != nil {
		t.Fatalf("Failed to create intents: %v", err)
	}
	
	if len(intents) == 0 {
		t.Error("Expected at least 1 intent, got 0")
	}
	
	t.Logf("Created %d intents", len(intents))
	
	// Verify intent structure
	for _, intent := range intents {
		if intent.GoalID != goal.ID {
			t.Errorf("Expected GoalID %s, got %s", goal.ID, intent.GoalID)
		}
		if intent.Status != string(core.IntentStatusPending) {
			t.Errorf("Expected Status pending, got %s", intent.Status)
		}
		if intent.Title == "" {
			t.Error("Intent title should not be empty")
		}
	}
	
	// Step 4: Store intents for the worker to claim
	for _, intent := range intents {
		intentNode := &core.Node{
			ID:   intent.ID,
			Type: "intent",
			Data: map[string]interface{}{
				"goal_id":         intent.GoalID,
				"title":           intent.Title,
				"description":     intent.Description,
				"priority":        intent.Priority,
				"status":          intent.Status,
				"parameters":      intent.Parameters,
				"assigned_worker": "",
			},
		}
		graphClient.Nodes = append(graphClient.Nodes, intentNode)
	}
	
	// Step 5: Worker claims an intent
	claimedIntent, err := workerAgent.ClaimIntent(ctx)
	if err != nil {
		t.Fatalf("Failed to claim intent: %v", err)
	}
	
	if claimedIntent == nil {
		t.Fatal("ClaimIntent returned nil")
	}
	
	t.Logf("Worker claimed intent: %s", claimedIntent.Title)
	
	// Verify the intent was assigned to this worker
	if claimedIntent.AssignedWorker == "" {
		t.Error("Expected AssignedWorker to be set")
	}
	
	// Step 6: Verify intent status was updated to assigned
	updatedNode, err := graphClient.GetNode(ctx, claimedIntent.ID)
	if err != nil {
		t.Fatalf("Failed to get intent node: %v", err)
	}
	
	if updatedNode == nil {
		t.Fatal("Intent node not found after claiming")
	}
	
	if status, ok := updatedNode.Data["status"].(string); ok {
		if status != string(core.IntentStatusAssigned) {
			t.Errorf("Expected status assigned, got %s", status)
		}
	} else {
		t.Error("Status field missing from intent node")
	}
	
	t.Log("Agent workflow test completed successfully")
}

// TestMultiAgentMessageFlow tests message passing between agents
func TestMultiAgentMessageFlow(t *testing.T) {
	// Create mock graph client
	graphClient := NewMockGraphClient()
	
	// Create LLM clients
	llmClient := &MockLLMClient{}
	
	// Create agents
	goalsAgent := goals.NewAgent(graphClient, llmClient, &goals.Config{})
	plannerAgent := planner.NewAgent(graphClient, llmClient, &planner.Config{})
	_ = worker.NewAgent(graphClient, llmClient, &worker.Config{})
	
	// Test message from Goals to Planner
	goal := &core.Goal{
		ID:     "goal-1",
		Title:  "Test Goal",
		Status: "pending",
	}
	
	msg := core.Message{
		ID:        "msg-1",
		From:      goalsAgent.GetType(),
		To:        plannerAgent.GetType(),
		Type:      string(core.MessageTypeIntentCreated),
		Payload:   goal,
		Timestamp: time.Now(),
	}
	
	// Verify message structure
	if msg.From != core.AgentTypeGoals {
		t.Errorf("Expected From %s, got %s", core.AgentTypeGoals, msg.From)
	}
	
	if msg.To != core.AgentTypePlanner {
		t.Errorf("Expected To %s, got %s", core.AgentTypePlanner, msg.To)
	}
	
	if msg.Type != string(core.MessageTypeIntentCreated) {
		t.Errorf("Expected Type %s, got %s", core.MessageTypeIntentCreated, msg.Type)
	}
	
	t.Log("Message structure test passed")
}

// TestCompleteWorkflow tests the full workflow from input to intent completion
func TestCompleteWorkflow(t *testing.T) {
	// Create mock graph client
	graphClient := NewMockGraphClient()
	
	// Create LLM client
	llmClient := &MockLLMClient{}
	
	// Create agents with proper config
	goalsAgent := goals.NewAgent(graphClient, llmClient, &goals.Config{
		MaxDescriptionLength: 5000,
		DefaultScope:        map[string]interface{}{"allow_all": true},
		DefaultRules:         map[string]interface{}{"timeout": 3600},
	})
	plannerAgent := planner.NewAgent(graphClient, llmClient, &planner.Config{
		MaxIntentsPerCycle: 4,
		MaxActiveIntents:    20,
		CycleInterval:      1 * time.Second,
		MaxRetries:          3,
	})
	
	ctx := context.Background()
	
	// Step 1: Process input
	input := goals.Input{
		OperatorID: "test-operator",
		Prompt:     "Scan 192.168.1.1 for vulnerabilities",
		Target:     "192.168.1.1",
	}
	
	goal, err := goalsAgent.ProcessInput(ctx, input)
	if err != nil {
		t.Fatalf("Failed to process input: %v", err)
	}
	
	// Step 2: Store goal
	if err := goalsAgent.StoreGoal(ctx, goal); err != nil {
		t.Fatalf("Failed to store goal: %v", err)
	}
	
	// Step 3: Load pending goals in planner
	pendingGoals, err := plannerAgent.LoadPendingGoals(ctx)
	if err != nil {
		t.Fatalf("Failed to load pending goals: %v", err)
	}
	
	if len(pendingGoals) != 1 {
		t.Errorf("Expected 1 pending goal, got %d", len(pendingGoals))
	}
	
	// Step 4: Create intents
	intents, err := plannerAgent.CreateIntentsForGoal(ctx, pendingGoals[0])
	if err != nil {
		t.Fatalf("Failed to create intents: %v", err)
	}
	
	if len(intents) == 0 {
		t.Error("Expected at least 1 intent")
	}
	
	// Verify intent properties
	for _, intent := range intents {
		if intent.GoalID != goal.ID {
			t.Errorf("Expected GoalID %s, got %s", goal.ID, intent.GoalID)
		}
		if intent.Status != string(core.IntentStatusPending) {
			t.Errorf("Expected Status pending, got %s", intent.Status)
		}
		if intent.Title == "" {
			t.Error("Intent title should not be empty")
		}
		// Verify parameters exist
		if intent.Parameters == nil {
			t.Error("Intent parameters should not be nil")
		}
	}
	
	t.Logf("Complete workflow test passed: created goal %s with %d intents", goal.ID, len(intents))
}

// ============================================================================
// Mock Implementations
// ============================================================================

// MockGraphClient implements core.GraphClient for integration tests
type MockGraphClient struct {
	Nodes   []*core.Node
	Edges   []*core.Edge
	LastErr error
}

// NewMockGraphClient creates a new MockGraphClient
func NewMockGraphClient() *MockGraphClient {
	return &MockGraphClient{
		Nodes: make([]*core.Node, 0),
		Edges: make([]*core.Edge, 0),
	}
}

// CreateNode creates a new node
func (m *MockGraphClient) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	node := &core.Node{
		ID:        fmtNodeID(len(m.Nodes) + 1),
		Type:      nodeType,
		Data:      data,
		Metadata:  make(map[string]interface{}),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	m.Nodes = append(m.Nodes, node)
	return node, nil
}

// GetNode retrieves a node by ID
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

// UpdateNode updates a node by ID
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

// QueryNodes queries nodes with filters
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
		// Filter by status if specified
		if status, ok := filters["status"].(string); ok {
			if n.Data["status"] != status {
				continue
			}
		}
		// Filter by assigned_worker if specified (nil means not assigned)
		if _, ok := filters["assigned_worker"]; ok {
			if assignedWorker, ok2 := n.Data["assigned_worker"].(string); ok2 {
				if assignedWorker != "" {
					continue
				}
			} else {
				// assigned_worker field doesn't exist or is not a string
				// Check if it's nil
				if _, exists := n.Data["assigned_worker"]; exists {
					continue
				}
			}
		}
		result = append(result, n)
	}
	// Apply limit
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

// CreateEdge creates a new edge
func (m *MockGraphClient) CreateEdge(ctx context.Context, sourceID, targetID, edgeType string, properties map[string]interface{}) (*core.Edge, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	edge := &core.Edge{
		ID:         fmtEdgeID(len(m.Edges) + 1),
		SourceID:   sourceID,
		TargetID:   targetID,
		Type:       edgeType,
		Properties: properties,
		CreatedAt:  time.Now(),
	}
	m.Edges = append(m.Edges, edge)
	return edge, nil
}

// QueryEdges queries edges
// Signature follows core.GraphClient: sourceID and targetID are plain
// strings. The mocks still took *string, so these packages' tests did
// not compile at all.
func (m *MockGraphClient) QueryEdges(ctx context.Context, sourceID string, targetID string, edgeType *string) ([]*core.Edge, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	return m.Edges, nil
}

// DeleteNode deletes a node
func (m *MockGraphClient) DeleteNode(ctx context.Context, id string) error {
	if m.LastErr != nil {
		return m.LastErr
	}
	return nil
}

// DeleteEdge deletes an edge
func (m *MockGraphClient) DeleteEdge(ctx context.Context, id string) error {
	if m.LastErr != nil {
		return m.LastErr
	}
	return nil
}

// MockLLMClient implements core.LLMClient for integration tests
type MockLLMClient struct{}

// SendRequest sends a request to the LLM
func (m *MockLLMClient) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	return &core.LLMResponse{
		Content: "{}",
	}, nil
}

// SendStreamingRequest sends a streaming request to the LLM
func (m *MockLLMClient) SendStreamingRequest(ctx context.Context, req core.LLMRequest) (<-chan core.LLMResponse, error) {
	return nil, nil
}

// Helper functions
func fmtNodeID(i int) string {
	return "node-" + fmt.Sprintf("%04d", i)
}

func fmtEdgeID(i int) string {
	return "edge-" + fmt.Sprintf("%04d", i)
}
