package goals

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
	return m.Nodes, nil
}

func (m *MockGraphClient) CreateEdge(ctx context.Context, sourceID, targetID, edgeType string, properties map[string]interface{}) (*core.Edge, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	return nil, nil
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
type MockLLMClient struct {
	LastRequest *core.LLMRequest
	LastErr     error
	Responses   []*core.LLMResponse
	ResponseIdx int
}

func (m *MockLLMClient) SendRequest(ctx context.Context, req core.LLMRequest) (*core.LLMResponse, error) {
	if m.LastErr != nil {
		return nil, m.LastErr
	}
	m.LastRequest = &req
	if m.ResponseIdx < len(m.Responses) {
		resp := m.Responses[m.ResponseIdx]
		m.ResponseIdx++
		return resp, nil
	}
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
	config := &Config{MaxDescriptionLength: 5000}

	agent := NewAgent(graphClient, llmClient, config)

	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}

	if agent.GetType() != core.AgentTypeGoals {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypeGoals, agent.GetType())
	}

	if agent.GetID() == "" {
		t.Error("Agent ID should not be empty")
	}
}

// TestExtractTitleAndDescription tests title and description extraction
func TestExtractTitleAndDescription(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{MaxDescriptionLength: 5000}
	agent := NewAgent(graphClient, llmClient, config)

	tests := []struct {
		name        string
		prompt      string
		expectedTitle string
	}{
		{
			name:        "short prompt",
			prompt:      "Test goal",
			expectedTitle: "Test goal",
		},
		{
			name:        "long prompt with period",
			prompt:      "This is the first sentence. This is the second.",
			expectedTitle: "This is the first sentence. This is the second.",
		},
		{
			name:        "long prompt with newline",
			prompt:      "First line\nSecond line",
			expectedTitle: "First line\nSecond line",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title, _ := agent.extractTitleAndDescription(tt.prompt)
			if title != tt.expectedTitle {
				t.Errorf("Expected title %q, got %q", tt.expectedTitle, title)
			}
			if !strings.Contains(tt.prompt, title) {
				t.Errorf("Title should be part of prompt")
			}
		})
	}
}

// TestExtractScope tests scope extraction
func TestExtractScope(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{MaxDescriptionLength: 5000}
	agent := NewAgent(graphClient, llmClient, config)

	tests := []struct {
		name     string
		target   string
		context  map[string]interface{}
		wantType string
	}{
		{
			name:     "IP address",
			target:   "192.168.1.1",
			wantType: "ip",
		},
		{
			name:     "domain",
			target:   "example.com",
			wantType: "domain",
		},
		{
			name:     "URL",
			target:   "https://example.com",
			wantType: "url",
		},
		{
			name:     "unknown target",
			target:   "random string!",
			wantType: "unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scope, targetInfo := agent.extractScope(tt.target, tt.context)
			if targetType, ok := targetInfo["type"].(string); ok {
				if targetType != tt.wantType {
					t.Errorf("Expected type %s, got %s", tt.wantType, targetType)
				}
			} else {
				t.Errorf("targetInfo should have type field")
			}
			if _, ok := scope["target_type"]; !ok && tt.wantType != "unknown" {
				t.Errorf("scope should have target_type")
			}
		})
	}
}

// TestValidateGoal tests goal validation
func TestValidateGoal(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{MaxDescriptionLength: 100}
	agent := NewAgent(graphClient, llmClient, config)

	tests := []struct {
		name        string
		title       string
		description string
		scope       map[string]interface{}
		rules       map[string]interface{}
		wantErr     bool
	}{
		{
			name:        "valid goal",
			title:       "Test goal",
			description: "Test description",
			scope:       map[string]interface{}{"target_type": "ip"},
			rules:       map[string]interface{}{},
			wantErr:     false,
		},
		{
			name:        "empty title",
			title:       "",
			description: "Test description",
			scope:       map[string]interface{}{"target_type": "ip"},
			rules:       map[string]interface{}{},
			wantErr:     true,
		},
		{
			name:        "title too long",
			title:       strings.Repeat("a", 101),
			description: "Test",
			scope:       map[string]interface{}{"target_type": "ip"},
			rules:       map[string]interface{}{},
			wantErr:     true,
		},
		{
			name:        "description too long",
			title:       "Test",
			description: strings.Repeat("a", 101),
			scope:       map[string]interface{}{"target_type": "ip"},
			rules:       map[string]interface{}{},
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := agent.validateGoal(tt.title, tt.description, tt.scope, tt.rules)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateGoal() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestProcessInput tests full input processing
func TestProcessInput(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{MaxDescriptionLength: 5000}
	agent := NewAgent(graphClient, llmClient, config)

	input := Input{
		Prompt:    "Perform a vulnerability scan on 192.168.1.1",
		Target:    "192.168.1.1",
		OperatorID: "operator-1",
	}

	goal, err := agent.ProcessInput(context.Background(), input)
	if err != nil {
		t.Fatalf("ProcessInput failed: %v", err)
	}

	if goal == nil {
		t.Fatal("ProcessInput returned nil goal")
	}

	if goal.Title == "" {
		t.Error("Goal title should not be empty")
	}

	if goal.OperatorID != "operator-1" {
		t.Errorf("Expected operator ID 'operator-1', got '%s'", goal.OperatorID)
	}

	if goal.Status != string(core.TaskStatusPending) {
		t.Errorf("Expected status 'pending', got '%s'", goal.Status)
	}

	if goal.ID == "" {
		t.Error("Goal ID should not be empty")
	}
}

// TestStoreGoal tests goal storage
func TestStoreGoal(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{MaxDescriptionLength: 5000}
	agent := NewAgent(graphClient, llmClient, config)

	goal := &core.Goal{
		ID:          "test-goal-id",
		OperatorID:  "operator-1",
		Title:       "Test Goal",
		Description: "Test Description",
		Status:      string(core.TaskStatusPending),
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	err := agent.StoreGoal(context.Background(), goal)
	if err != nil {
		t.Fatalf("StoreGoal failed: %v", err)
	}

	// Check that node was created
	if len(graphClient.Nodes) != 1 {
		t.Errorf("Expected 1 node, got %d", len(graphClient.Nodes))
	}

	node := graphClient.Nodes[0]
	if node.Type != string(core.NodeTypeGoal) {
		t.Errorf("Expected node type 'goal', got '%s'", node.Type)
	}

	if node.Data["title"] != "Test Goal" {
		t.Errorf("Expected title 'Test Goal', got '%v'", node.Data["title"])
	}
}

// Test helper functions
