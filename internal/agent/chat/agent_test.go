package chat

import (
	"context"
	"testing"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// MockGraphClient implements core.GraphClient for testing
type MockGraphClient struct {
	Nodes []*core.Node
	Edges []*core.Edge
}

func (m *MockGraphClient) CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*core.Node, error) {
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
	for _, n := range m.Nodes {
		if n.ID == id {
			return n, nil
		}
	}
	return nil, nil
}

func (m *MockGraphClient) UpdateNode(ctx context.Context, id string, data map[string]interface{}) (*core.Node, error) {
	for i, n := range m.Nodes {
		if n.ID == id {
			m.Nodes[i].Data = data
			return m.Nodes[i], nil
		}
	}
	return nil, nil
}

func (m *MockGraphClient) QueryNodes(ctx context.Context, filters map[string]interface{}, limit, offset int) ([]*core.Node, error) {
	var result []*core.Node
	for _, n := range m.Nodes {
		if t, ok := filters["type"].(string); ok {
			if n.Type != t {
				continue
			}
		}
		result = append(result, n)
	}
	return result, nil
}

func (m *MockGraphClient) CreateEdge(ctx context.Context, sourceID, targetID, edgeType string, properties map[string]interface{}) (*core.Edge, error) {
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
	return m.Edges, nil
}

func (m *MockGraphClient) DeleteNode(ctx context.Context, id string) error {
	return nil
}

func (m *MockGraphClient) DeleteEdge(ctx context.Context, id string) error {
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

// TestNewAgent tests creating a new Chat Agent
func TestNewAgent(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}
	
	if agent.GetType() != core.AgentTypeChat {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypeChat, agent.GetType())
	}
	
	if agent.config == nil {
		t.Error("Config should not be nil")
	}
	
	if agent.config.MaxConversations != 10 {
		t.Errorf("Expected MaxConversations 10, got %d", agent.config.MaxConversations)
	}
	
	if len(agent.conversations) != 0 {
		t.Error("Conversations map should be empty initially")
	}
}

// TestNewAgentWithConfig tests creating a Chat Agent with custom config
func TestNewAgentWithConfig(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		ConversationTimeout: 2 * time.Hour,
		MaxConversations:    20,
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	
	if agent.config.ConversationTimeout != 2*time.Hour {
		t.Errorf("Expected ConversationTimeout 2h, got %v", agent.config.ConversationTimeout)
	}
	
	if agent.config.MaxConversations != 20 {
		t.Errorf("Expected MaxConversations 20, got %d", agent.config.MaxConversations)
	}
}

// TestCreateConversation tests creating a new conversation
func TestCreateConversation(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	conv, err := agent.CreateConversation(ctx, "operator-1")
	if err != nil {
		t.Fatalf("Failed to create conversation: %v", err)
	}
	
	if conv == nil {
		t.Fatal("CreateConversation returned nil")
	}
	
	if conv.OperatorID != "operator-1" {
		t.Errorf("Expected OperatorID operator-1, got %s", conv.OperatorID)
	}
	
	if conv.ID == "" {
		t.Error("Conversation ID should not be empty")
	}
	
	if len(conv.Messages) != 0 {
		t.Error("Messages should be empty initially")
	}
	
	// Verify conversation was stored
	if len(agent.conversations) != 1 {
		t.Errorf("Expected 1 conversation, got %d", len(agent.conversations))
	}
}

// TestCreateConversationMaxLimit tests max conversations limit
func TestCreateConversationMaxLimit(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		MaxConversations: 2,
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	ctx := context.Background()
	
	// Create 2 conversations
	_, err := agent.CreateConversation(ctx, "operator-1")
	if err != nil {
		t.Fatalf("Failed to create first conversation: %v", err)
	}
	
	_, err = agent.CreateConversation(ctx, "operator-2")
	if err != nil {
		t.Fatalf("Failed to create second conversation: %v", err)
	}
	
	// Try to create a third - should fail
	_, err = agent.CreateConversation(ctx, "operator-3")
	if err == nil {
		t.Error("Expected error when exceeding max conversations")
	}
	
	if len(agent.conversations) != 2 {
		t.Errorf("Expected 2 conversations, got %d", len(agent.conversations))
	}
}

// TestGetConversation tests getting a conversation
func TestGetConversation(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Create a conversation
	conv, _ := agent.CreateConversation(ctx, "operator-1")
	
	// Get the conversation
	retrieved, err := agent.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatalf("Failed to get conversation: %v", err)
	}
	
	if retrieved.ID != conv.ID {
		t.Errorf("Expected ID %s, got %s", conv.ID, retrieved.ID)
	}
	
	// Try to get non-existent conversation
	_, err = agent.GetConversation(ctx, "non-existent")
	if err == nil {
		t.Error("Expected error for non-existent conversation")
	}
}

// TestListConversations tests listing conversations
func TestListConversations(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Create conversations for different operators
	agent.CreateConversation(ctx, "operator-1")
	agent.CreateConversation(ctx, "operator-1")
	agent.CreateConversation(ctx, "operator-2")
	
	// List conversations for operator-1
	convs := agent.ListConversations(ctx, "operator-1")
	if len(convs) != 2 {
		t.Errorf("Expected 2 conversations for operator-1, got %d", len(convs))
	}
	
	// List conversations for operator-2
	convs = agent.ListConversations(ctx, "operator-2")
	if len(convs) != 1 {
		t.Errorf("Expected 1 conversation for operator-2, got %d", len(convs))
	}
}

// TestAddMessage tests adding messages to a conversation
func TestAddMessage(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Create a conversation
	conv, _ := agent.CreateConversation(ctx, "operator-1")
	
	// Add a user message
	msg, err := agent.AddMessage(ctx, conv.ID, "user", "Test message")
	if err != nil {
		t.Fatalf("Failed to add message: %v", err)
	}
	
	if msg == nil {
		t.Fatal("AddMessage returned nil")
	}
	
	if msg.Role != "user" {
		t.Errorf("Expected role user, got %s", msg.Role)
	}
	
	if msg.Content != "Test message" {
		t.Errorf("Expected content 'Test message', got %s", msg.Content)
	}
	
	// Verify message was added to conversation
	if len(conv.Messages) != 1 {
		t.Errorf("Expected 1 message, got %d", len(conv.Messages))
	}
	
	// Add an assistant message
	agent.AddMessage(ctx, conv.ID, "assistant", "Response message")
	
	// Verify both messages
	if len(conv.Messages) != 2 {
		t.Errorf("Expected 2 messages, got %d", len(conv.Messages))
	}
}

// TestGetSystemSummary tests getting system summary
func TestGetSystemSummary(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	// State lives in the graph; the summary counts from there.
	graphClient.Nodes = []*core.Node{
		{ID: "goal-1", Type: "goal", Data: map[string]interface{}{"title": "Test Goal", "status": "in_progress"}},
		{ID: "goal-2", Type: "goal", Data: map[string]interface{}{"title": "Completed Goal", "status": "completed"}},
		{ID: "intent-1", Type: "intent", Data: map[string]interface{}{"goal_id": "goal-1", "status": "pending"}},
		{ID: "intent-2", Type: "intent", Data: map[string]interface{}{"goal_id": "goal-1", "status": "assigned"}},
		{ID: "intent-3", Type: "intent", Data: map[string]interface{}{"goal_id": "goal-1", "status": "completed"}},
		{ID: "task-1", Type: "task", Data: map[string]interface{}{"intent_id": "intent-2", "status": "running"}},
		{ID: "finding-1", Type: "finding", Data: map[string]interface{}{"title": "Critical Issue", "severity": "critical", "category": "vulnerability"}},
		{ID: "finding-2", Type: "finding", Data: map[string]interface{}{"title": "High Issue", "severity": "high", "category": "vulnerability"}},
		{ID: "finding-3", Type: "finding", Data: map[string]interface{}{"title": "Medium Issue", "severity": "medium", "category": "vulnerability"}},
		{ID: "finding-4", Type: "finding", Data: map[string]interface{}{"title": "Low Issue", "severity": "low", "category": "information"}},
	}
	
	ctx := context.Background()
	summary, err := agent.GetSystemSummary(ctx)
	if err != nil {
		t.Fatalf("Failed to get system summary: %v", err)
	}
	
	if summary.ActiveGoals != 1 {
		t.Errorf("Expected 1 active goal, got %d", summary.ActiveGoals)
	}
	
	if summary.CompletedGoals != 1 {
		t.Errorf("Expected 1 completed goal, got %d", summary.CompletedGoals)
	}
	
	if summary.PendingIntents != 1 {
		t.Errorf("Expected 1 pending intent, got %d", summary.PendingIntents)
	}
	
	if summary.AssignedIntents != 1 {
		t.Errorf("Expected 1 assigned intent, got %d", summary.AssignedIntents)
	}
	
	if summary.CompletedIntents != 1 {
		t.Errorf("Expected 1 completed intent, got %d", summary.CompletedIntents)
	}
	
	if summary.RunningTasks != 1 {
		t.Errorf("Expected 1 running task, got %d", summary.RunningTasks)
	}
	
	if summary.TotalFindings != 4 {
		t.Errorf("Expected 4 total findings, got %d", summary.TotalFindings)
	}
	
	if summary.CriticalFindings != 1 {
		t.Errorf("Expected 1 critical finding, got %d", summary.CriticalFindings)
	}
	
	if summary.HighFindings != 1 {
		t.Errorf("Expected 1 high finding, got %d", summary.HighFindings)
	}
	
	if summary.MediumFindings != 1 {
		t.Errorf("Expected 1 medium finding, got %d", summary.MediumFindings)
	}
	
	if summary.LowFindings != 1 {
		t.Errorf("Expected 1 low finding, got %d", summary.LowFindings)
	}
}

// TestInjectHint tests injecting a hint
func TestInjectHint(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Inject a hint
	hint, err := agent.InjectHint(ctx, "operator-1", "goal-1", "goal", "Try nmap -A", 5)
	if err != nil {
		t.Fatalf("Failed to inject hint: %v", err)
	}
	
	if hint == nil {
		t.Fatal("InjectHint returned nil")
	}
	
	if hint.TargetID != "goal-1" {
		t.Errorf("Expected TargetID goal-1, got %s", hint.TargetID)
	}
	
	if hint.TargetType != "goal" {
		t.Errorf("Expected TargetType goal, got %s", hint.TargetType)
	}
	
	if hint.Priority != 5 {
		t.Errorf("Expected Priority 5, got %d", hint.Priority)
	}
	
	if hint.Content != "Try nmap -A" {
		t.Errorf("Expected Content 'Try nmap -A', got %s", hint.Content)
	}
	
	// Verify hint was stored in graph
	if len(graphClient.Nodes) != 1 {
		t.Errorf("Expected 1 node in graph, got %d", len(graphClient.Nodes))
	}
}

// TestInjectHintInvalidPriority tests invalid priority
func TestInjectHintInvalidPriority(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Try with priority 0
	_, err := agent.InjectHint(ctx, "operator-1", "goal-1", "goal", "Hint", 0)
	if err == nil {
		t.Error("Expected error for priority 0")
	}
	
	// Try with priority 11
	_, err = agent.InjectHint(ctx, "operator-1", "goal-1", "goal", "Hint", 11)
	if err == nil {
		t.Error("Expected error for priority 11")
	}
}

// TestReprioritize tests reprioritizing an intent
func TestReprioritize(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	// Add an intent to active intents
	agent.activeIntents = map[string]*core.Intent{
		"intent-1": {ID: "intent-1", GoalID: "goal-1", Title: "Intent 1", Priority: 5, Status: "pending"},
	}
	
	ctx := context.Background()
	
	// Reprioritize the intent
	rep, err := agent.Reprioritize(ctx, "operator-1", "intent-1", "intent", 10, "Urgent")
	if err != nil {
		t.Fatalf("Failed to reprioritize: %v", err)
	}
	
	if rep == nil {
		t.Fatal("Reprioritize returned nil")
	}
	
	if rep.NewPriority != 10 {
		t.Errorf("Expected NewPriority 10, got %d", rep.NewPriority)
	}
	
	if rep.Reason != "Urgent" {
		t.Errorf("Expected Reason 'Urgent', got %s", rep.Reason)
	}
	
	// Verify intent priority was updated
	if agent.activeIntents["intent-1"].Priority != 10 {
		t.Errorf("Expected intent priority 10, got %d", agent.activeIntents["intent-1"].Priority)
	}
}

// TestReprioritizeInvalidPriority tests invalid priority for reprioritization
func TestReprioritizeInvalidPriority(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Try with priority 0
	_, err := agent.Reprioritize(ctx, "operator-1", "intent-1", "intent", 0, "Test")
	if err == nil {
		t.Error("Expected error for priority 0")
	}
	
	// Try with priority 11
	_, err = agent.Reprioritize(ctx, "operator-1", "intent-1", "intent", 11, "Test")
	if err == nil {
		t.Error("Expected error for priority 11")
	}
}

// TestReprioritizeInvalidTargetType tests invalid target type
func TestReprioritizeInvalidTargetType(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	_, err := agent.Reprioritize(ctx, "operator-1", "goal-1", "invalid", 5, "Test")
	if err == nil {
		t.Error("Expected error for invalid target type")
	}
}

// TestGetGoalProgress tests getting progress for a goal
func TestGetGoalProgress(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	// Add a goal and intents
	agent.activeGoals = map[string]*core.Goal{
		"goal-1": {ID: "goal-1", Title: "Test Goal", Status: "in_progress"},
	}
	
	agent.activeIntents = map[string]*core.Intent{
		"intent-1": {ID: "intent-1", GoalID: "goal-1", Title: "Intent 1", Status: "completed"},
		"intent-2": {ID: "intent-2", GoalID: "goal-1", Title: "Intent 2", Status: "pending"},
		"intent-3": {ID: "intent-3", GoalID: "goal-2", Title: "Intent 3", Status: "assigned"}, // Different goal
	}
	
	ctx := context.Background()
	
	updates, err := agent.GetGoalProgress(ctx, "goal-1")
	if err != nil {
		t.Fatalf("Failed to get goal progress: %v", err)
	}
	
	if len(updates) != 3 {
		t.Errorf("Expected 3 updates (1 goal + 2 intents), got %d", len(updates))
	}
	
	// Check that goal progress is calculated correctly
	// 2 intents for goal-1, 1 completed = 50%
	var goalUpdate *ProgressUpdate
	for _, u := range updates {
		if u.Type == "goal" {
			goalUpdate = u
			break
		}
	}
	
	if goalUpdate == nil {
		t.Fatal("Expected goal update in results")
	}
	
	if goalUpdate.Progress != 50 {
		t.Errorf("Expected progress 50, got %f", goalUpdate.Progress)
	}
}

// TestGetFindings tests getting findings with filters
func TestGetFindings(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	// Findings live in the graph now, not an in-memory cache.
	graphClient.Nodes = []*core.Node{
		{ID: "finding-1", Type: "finding", Data: map[string]interface{}{"title": "Critical Issue", "severity": "critical", "category": "vulnerability", "affected_assets": []string{"192.168.1.1"}}},
		{ID: "finding-2", Type: "finding", Data: map[string]interface{}{"title": "High Issue", "severity": "high", "category": "vulnerability", "affected_assets": []string{"192.168.1.2"}}},
		{ID: "finding-3", Type: "finding", Data: map[string]interface{}{"title": "Medium Issue", "severity": "medium", "category": "information", "affected_assets": []string{"192.168.1.1"}}},
	}
	
	ctx := context.Background()
	
	// Get all findings
	findings, err := agent.GetFindings(ctx, map[string]string{})
	if err != nil {
		t.Fatalf("Failed to get findings: %v", err)
	}
	
	if len(findings) != 3 {
		t.Errorf("Expected 3 findings, got %d", len(findings))
	}
	
	// Filter by severity
	findings, err = agent.GetFindings(ctx, map[string]string{"severity": "critical"})
	if err != nil {
		t.Fatalf("Failed to get findings by severity: %v", err)
	}
	
	if len(findings) != 1 {
		t.Errorf("Expected 1 critical finding, got %d", len(findings))
	}
	
	// Filter by type
	findings, err = agent.GetFindings(ctx, map[string]string{"type": "vulnerability"})
	if err != nil {
		t.Fatalf("Failed to get findings by type: %v", err)
	}
	
	if len(findings) != 2 {
		t.Errorf("Expected 2 vulnerability findings, got %d", len(findings))
	}
	
	// Filter by target
	findings, err = agent.GetFindings(ctx, map[string]string{"target": "192.168.1.1"})
	if err != nil {
		t.Fatalf("Failed to get findings by target: %v", err)
	}
	
	if len(findings) != 2 {
		t.Errorf("Expected 2 findings for target 192.168.1.1, got %d", len(findings))
	}
}

// TestGetConversationHistory tests getting conversation history
func TestGetConversationHistory(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Create a conversation
	conv, _ := agent.CreateConversation(ctx, "operator-1")
	
	// Add messages
	agent.AddMessage(ctx, conv.ID, "user", "Message 1")
	agent.AddMessage(ctx, conv.ID, "assistant", "Response 1")
	agent.AddMessage(ctx, conv.ID, "user", "Message 2")
	agent.AddMessage(ctx, conv.ID, "assistant", "Response 2")
	
	// Get full history
	history, err := agent.GetConversationHistory(ctx, conv.ID, 0)
	if err != nil {
		t.Fatalf("Failed to get conversation history: %v", err)
	}
	
	if len(history) != 4 {
		t.Errorf("Expected 4 messages, got %d", len(history))
	}
	
	// Get last 2 messages
	history, err = agent.GetConversationHistory(ctx, conv.ID, 2)
	if err != nil {
		t.Fatalf("Failed to get conversation history with limit: %v", err)
	}
	
	if len(history) != 2 {
		t.Errorf("Expected 2 messages, got %d", len(history))
	}
	
	// Verify we got the last 2 messages (in chronological order)
	if history[0].Content != "Message 2" {
		t.Errorf("Expected first of last 2 messages 'Message 2', got %s", history[0].Content)
	}
	if history[1].Content != "Response 2" {
		t.Errorf("Expected second of last 2 messages 'Response 2', got %s", history[1].Content)
	}
}

// TestSendNotification tests sending notifications
func TestSendNotification(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	// Send notification should not fail
	err := agent.SendNotification(ctx, "operator-1", "Test message", "info")
	if err != nil {
		t.Fatalf("Failed to send notification: %v", err)
	}
}

// TestUpdateState tests updating state from graph
func TestUpdateState(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add nodes to graph
	graphClient.Nodes = []*core.Node{
		{
			ID:   "goal-1",
			Type: "goal",
			Data: map[string]interface{}{
				"title":       "Test Goal",
				"description": "Test Description",
				"status":      "in_progress",
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:   "intent-1",
			Type: "intent",
			Data: map[string]interface{}{
				"goal_id":      "goal-1",
				"title":        "Test Intent",
				"description":  "Test Description",
				"priority":     5,
				"status":       "pending",
				"assigned_worker": "",
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}
	
	agent := NewAgent(graphClient, llmClient, nil)
	ctx := context.Background()
	
	err := agent.UpdateState(ctx)
	if err != nil {
		t.Fatalf("Failed to update state: %v", err)
	}
	
	// Verify state was updated
	if len(agent.activeGoals) != 1 {
		t.Errorf("Expected 1 active goal, got %d", len(agent.activeGoals))
	}
	
	if len(agent.activeIntents) != 1 {
		t.Errorf("Expected 1 active intent, got %d", len(agent.activeIntents))
	}
}
