package retester

import (
	"context"
	"strings"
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

// TestNewAgent tests creating a new Retester Agent
func TestNewAgent(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}
	
	if agent.GetType() != core.AgentTypeRetester {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypeRetester, agent.GetType())
	}
	
	if agent.config == nil {
		t.Error("Config should not be nil")
	}
	
	if agent.config.RetestInterval != 24*time.Hour {
		t.Errorf("Expected RetestInterval 24h, got %v", agent.config.RetestInterval)
	}
	
	if agent.config.MaxConcurrentRetests != 5 {
		t.Errorf("Expected MaxConcurrentRetests 5, got %d", agent.config.MaxConcurrentRetests)
	}
	
	if len(agent.retestQueue) != 0 {
		t.Error("Retest queue should be empty initially")
	}
}

// TestNewAgentWithConfig tests creating a Retester Agent with custom config
func TestNewAgentWithConfig(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		RetestInterval:    12 * time.Hour,
		MaxConcurrentRetests: 10,
		RetestTimeout:      15 * time.Minute,
		WorkDir:           "/custom/retests",
		Shell:             "/bin/zsh",
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	
	if agent.config.RetestInterval != 12*time.Hour {
		t.Errorf("Expected RetestInterval 12h, got %v", agent.config.RetestInterval)
	}
	
	if agent.config.MaxConcurrentRetests != 10 {
		t.Errorf("Expected MaxConcurrentRetests 10, got %d", agent.config.MaxConcurrentRetests)
	}
	
	if agent.config.RetestTimeout != 15*time.Minute {
		t.Errorf("Expected RetestTimeout 15m, got %v", agent.config.RetestTimeout)
	}
}

// TestSeverityToPriority tests severity to priority conversion
func TestSeverityToPriority(t *testing.T) {
	tests := []struct {
		severity string
		expected int
	}{
		{"critical", 10},
		{"high", 8},
		{"medium", 5},
		{"low", 2},
		{"info", 1},
		{"", 1},
	}
	
	for _, test := range tests {
		result := severityToPriority(test.severity)
		if result != test.expected {
			t.Errorf("severityToPriority(%s) = %d, expected %d", test.severity, result, test.expected)
		}
	}
}

// TestUpdateState tests updating agent state
func TestUpdateState(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Critical Issue",
			"severity": "critical",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "High Issue",
			"severity": "high",
			"status":   "unconfirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	// Add a task
	taskNode := &core.Node{
		ID:   "task-1",
		Type: "task",
		Data: map[string]interface{}{
			"intent_id":   "intent-1",
			"type":        "nmap",
			"status":      "completed",
			"payload":     map[string]interface{}{"command": "nmap -sV localhost"},
			"result":      map[string]interface{}{"finding_id": "finding-1"},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, taskNode}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	err := agent.UpdateState(ctx)
	if err != nil {
		t.Fatalf("Failed to update state: %v", err)
	}
	
	if len(agent.findings) != 2 {
		t.Errorf("Expected 2 findings, got %d", len(agent.findings))
	}
	
	if len(agent.tasks) != 1 {
		t.Errorf("Expected 1 task, got %d", len(agent.tasks))
	}
}

// TestFindFindingsToRetest tests finding findings that need retesting
func TestFindFindingsToRetest(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different statuses
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Confirmed Issue",
			"severity": "critical",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Unconfirmed Issue",
			"severity": "high",
			"status":   "unconfirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Fixed Issue",
			"severity": "medium",
			"status":   "fixed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode4 := &core.Node{
		ID:   "finding-4",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "False Positive",
			"severity": "low",
			"status":   "false_positive",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, findingNode3, findingNode4}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Find findings to retest
	jobs := agent.findFindingsToRetest()
	
	// Should only return confirmed and unconfirmed findings
	if len(jobs) != 2 {
		t.Errorf("Expected 2 findings to retest, got %d", len(jobs))
	}
	
	// Check that the jobs are for the right findings
	findingIDs := make(map[string]bool)
	for _, job := range jobs {
		findingIDs[job.FindingID] = true
	}
	
	if !findingIDs["finding-1"] {
		t.Error("Expected finding-1 to be in retest queue")
	}
	
	if !findingIDs["finding-2"] {
		t.Error("Expected finding-2 to be in retest queue")
	}
	
	if findingIDs["finding-3"] {
		t.Error("Fixed findings should not be retested")
	}
	
	if findingIDs["finding-4"] {
		t.Error("False positive findings should not be retested")
	}
	
	// Check priorities
	for _, job := range jobs {
		if job.FindingID == "finding-1" && job.Priority != 10 {
			t.Errorf("Expected priority 10 for critical finding, got %d", job.Priority)
		}
		if job.FindingID == "finding-2" && job.Priority != 8 {
			t.Errorf("Expected priority 8 for high finding, got %d", job.Priority)
		}
	}
}

// TestReconstructCommand tests command reconstruction
func TestReconstructCommand(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	
	// Test with task payload
	task := &core.Task{
		ID:   "task-1",
		Type: "nmap",
		Payload: map[string]interface{}{
			"command": "nmap -sV -p 80,443 localhost",
		},
	}
	
	finding := &core.Finding{
		ID:       "finding-1",
		Title:    "Open Ports",
		Severity: "medium",
		Category: "misconfiguration",
	}
	
	cmd, err := agent.reconstructCommand(finding, task)
	if err != nil {
		t.Fatalf("Failed to reconstruct command: %v", err)
	}
	
	if cmd != "nmap -sV -p 80,443 localhost" {
		t.Errorf("Expected 'nmap -sV -p 80,443 localhost', got '%s'", cmd)
	}
	
	// Test with nil task (should use category)
	cmd, err = agent.reconstructCommand(finding, nil)
	if err != nil {
		t.Fatalf("Failed to reconstruct command without task: %v", err)
	}
	
	if !strings.Contains(cmd, "nmap") {
		t.Errorf("Expected command to contain 'nmap', got '%s'", cmd)
	}
	
	// Test with SQL injection category
	finding2 := &core.Finding{
		ID:       "finding-2",
		Title:    "SQL Injection",
		Severity: "critical",
		Category: "sql_injection",
		AffectedAssets: []string{"192.168.1.1"},
	}
	
	cmd, err = agent.reconstructCommand(finding2, nil)
	if err != nil {
		t.Fatalf("Failed to reconstruct command for SQL injection: %v", err)
	}
	
	if !strings.Contains(cmd, "sqlmap") {
		t.Errorf("Expected command to contain 'sqlmap', got '%s'", cmd)
	}
	
	if !strings.Contains(cmd, "192.168.1.1") {
		t.Errorf("Expected command to contain target IP, got '%s'", cmd)
	}
	
	// Test with XSS category
	finding3 := &core.Finding{
		ID:       "finding-3",
		Title:    "XSS",
		Severity: "high",
		Category: "xss",
		AffectedAssets: []string{"192.168.1.2"},
	}
	
	cmd, err = agent.reconstructCommand(finding3, nil)
	if err != nil {
		t.Fatalf("Failed to reconstruct command for XSS: %v", err)
	}
	
	if !strings.Contains(cmd, "curl") {
		t.Errorf("Expected command to contain 'curl', got '%s'", cmd)
	}
	
	if !strings.Contains(cmd, "<script>") {
		t.Errorf("Expected command to contain XSS payload, got '%s'", cmd)
	}
}

// TestFindOriginalTask tests finding the original task for a finding
func TestFindOriginalTask(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add tasks
	taskNode1 := &core.Node{
		ID:   "task-1",
		Type: "task",
		Data: map[string]interface{}{
			"intent_id": "intent-1",
			"type":      "nmap",
			"status":    "completed",
			"result": map[string]interface{}{
				"finding_id": "finding-1",
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	taskNode2 := &core.Node{
		ID:   "task-2",
		Type: "task",
		Data: map[string]interface{}{
			"intent_id": "intent-2",
			"type":      "nikto",
			"status":    "completed",
			"result": map[string]interface{}{
				"finding_id": "finding-2",
			},
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{taskNode1, taskNode2}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Find original task for finding-1
	task := agent.findOriginalTask("finding-1")
	if task == nil {
		t.Error("Expected to find task for finding-1")
	}
	
	if task.ID != "task-1" {
		t.Errorf("Expected task-1, got %s", task.ID)
	}
	
	// Find original task for finding-2
	task = agent.findOriginalTask("finding-2")
	if task == nil {
		t.Error("Expected to find task for finding-2")
	}
	
	if task.ID != "task-2" {
		t.Errorf("Expected task-2, got %s", task.ID)
	}
	
	// Try to find task for non-existent finding
	task = agent.findOriginalTask("finding-3")
	if task != nil {
		t.Error("Expected nil for non-existent finding")
	}
}

// TestSortJobsByPriority tests job sorting
func TestSortJobsByPriority(t *testing.T) {
	jobs := []*RetestJob{
		{ID: "job-1", Priority: 5},
		{ID: "job-2", Priority: 10},
		{ID: "job-3", Priority: 2},
		{ID: "job-4", Priority: 8},
	}
	
	sortJobsByPriority(jobs)
	
	// Check order
	if jobs[0].Priority != 10 {
		t.Errorf("Expected first job to have priority 10, got %d", jobs[0].Priority)
	}
	
	if jobs[1].Priority != 8 {
		t.Errorf("Expected second job to have priority 8, got %d", jobs[1].Priority)
	}
	
	if jobs[2].Priority != 5 {
		t.Errorf("Expected third job to have priority 5, got %d", jobs[2].Priority)
	}
	
	if jobs[3].Priority != 2 {
		t.Errorf("Expected fourth job to have priority 2, got %d", jobs[3].Priority)
	}
}

// TestGetQueueStatus tests queue status
func TestGetQueueStatus(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	
	// Initially all should be 0
	queue, inProgress, completed := agent.GetQueueStatus()
	if queue != 0 || inProgress != 0 || completed != 0 {
		t.Error("Expected all queue status values to be 0 initially")
	}
	
	// Add a job to queue
	finding := &core.Finding{
		ID:       "finding-1",
		Title:    "Test",
		Severity: "high",
		Status:   "confirmed",
	}
	
	job := &RetestJob{
		ID:        "job-1",
		FindingID: "finding-1",
		Finding:   finding,
		Priority:  8,
		Status:    "pending",
		CreatedAt: time.Now(),
		MaxRetries: 3,
		Metadata:  make(map[string]interface{}),
	}
	
	agent.mu.Lock()
	agent.retestQueue = append(agent.retestQueue, job)
	agent.mu.Unlock()
	
	queue, inProgress, completed = agent.GetQueueStatus()
	if queue != 1 {
		t.Errorf("Expected queue size 1, got %d", queue)
	}
	
	// Add a job in progress
	job2 := &RetestJob{
		ID:        "job-2",
		FindingID: "finding-2",
		Finding:   finding,
		Priority:  5,
		Status:    "in_progress",
		CreatedAt: time.Now(),
		MaxRetries: 3,
		Metadata:  make(map[string]interface{}),
	}
	
	agent.mu.Lock()
	agent.inProgress[job2.ID] = job2
	agent.mu.Unlock()
	
	queue, inProgress, completed = agent.GetQueueStatus()
	if queue != 1 || inProgress != 1 {
		t.Errorf("Expected queue=1, in_progress=1, got queue=%d, in_progress=%d", queue, inProgress)
	}
	
	// Add a completed result
	result := &RetestResult{
		ID:       "result-1",
		JobID:    "job-3",
		FindingID: "finding-3",
		Status:   "confirmed",
		Duration: 5 * time.Second,
	}
	
	agent.mu.Lock()
	agent.completed = append(agent.completed, result)
	agent.mu.Unlock()
	
	queue, inProgress, completed = agent.GetQueueStatus()
	if queue != 1 || inProgress != 1 || completed != 1 {
		t.Errorf("Expected queue=1, in_progress=1, completed=1, got queue=%d, in_progress=%d, completed=%d",
			queue, inProgress, completed)
	}
}

// TestGetRetestHistory tests retest history retrieval
func TestGetRetestHistory(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	
	// Add completed results for a finding
	result1 := &RetestResult{
		ID:       "result-1",
		JobID:    "job-1",
		FindingID: "finding-1",
		Status:   "confirmed",
		Duration: 5 * time.Second,
	}
	
	result2 := &RetestResult{
		ID:       "result-2",
		JobID:    "job-2",
		FindingID: "finding-1",
		Status:   "confirmed",
		Duration: 3 * time.Second,
	}
	
	result3 := &RetestResult{
		ID:       "result-3",
		JobID:    "job-3",
		FindingID: "finding-2",
		Status:   "fixed",
		Duration: 2 * time.Second,
	}
	
	agent.mu.Lock()
	agent.completed = []*RetestResult{result1, result2, result3}
	agent.mu.Unlock()
	
	// Get history for finding-1
	history := agent.GetRetestHistory("finding-1")
	if len(history) != 2 {
		t.Errorf("Expected 2 results for finding-1, got %d", len(history))
	}
	
	// Get history for finding-2
	history = agent.GetRetestHistory("finding-2")
	if len(history) != 1 {
		t.Errorf("Expected 1 result for finding-2, got %d", len(history))
	}
	
	// Get history for non-existent finding
	history = agent.GetRetestHistory("finding-3")
	if len(history) != 0 {
		t.Errorf("Expected 0 results for finding-3, got %d", len(history))
	}
}

// TestRetestFinding tests manually triggering a retest
func TestRetestFinding(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add a finding
	findingNode := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Test Finding",
			"severity": "high",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Trigger retest
	job, err := agent.RetestFinding(ctx, "finding-1", 10)
	if err != nil {
		t.Fatalf("Failed to trigger retest: %v", err)
	}
	
	if job == nil {
		t.Fatal("RetestFinding returned nil")
	}
	
	if job.FindingID != "finding-1" {
		t.Errorf("Expected FindingID finding-1, got %s", job.FindingID)
	}
	
	if job.Priority != 10 {
		t.Errorf("Expected Priority 10, got %d", job.Priority)
	}
	
	if job.Status != "pending" {
		t.Errorf("Expected Status pending, got %s", job.Status)
	}
	
	// Check queue
	queue, _, _ := agent.GetQueueStatus()
	if queue != 1 {
		t.Errorf("Expected queue size 1, got %d", queue)
	}
	
	// Try to retest non-existent finding
	_, err = agent.RetestFinding(ctx, "finding-2", 5)
	if err == nil {
		t.Error("Expected error for non-existent finding")
	}
}

// TestRetestAll tests manually triggering retest of all findings
func TestRetestAll(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different statuses
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Confirmed Issue",
			"severity": "critical",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Unconfirmed Issue",
			"severity": "high",
			"status":   "unconfirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Fixed Issue",
			"severity": "medium",
			"status":   "fixed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, findingNode3}
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	// Retest all
	count, err := agent.RetestAll(ctx)
	if err != nil {
		t.Fatalf("Failed to retest all: %v", err)
	}
	
	// Should only retest confirmed and unconfirmed findings (not fixed)
	if count != 2 {
		t.Errorf("Expected 2 findings to retest, got %d", count)
	}
	
	// Check queue
	queue, _, _ := agent.GetQueueStatus()
	if queue != 2 {
		t.Errorf("Expected queue size 2, got %d", queue)
	}
}

// TestUpdateFindingStatus tests updating finding status
func TestUpdateFindingStatus(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add a finding
	findingNode := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Test Finding",
			"severity": "high",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = append(graphClient.Nodes, findingNode)
	
	agent := NewAgent(graphClient, llmClient, &Config{WorkDir: "/tmp/test-retests"})
	ctx := context.Background()
	
	// Update status to fixed
	err := agent.updateFindingStatus(ctx, "finding-1", "fixed")
	if err != nil {
		t.Fatalf("Failed to update finding status: %v", err)
	}
	
	// Check that the node was updated
	updatedNode, err := graphClient.GetNode(ctx, "finding-1")
	if err != nil {
		t.Fatalf("Failed to get updated node: %v", err)
	}
	
	if updatedNode == nil {
		t.Fatal("Updated node not found")
	}
	
	if status, ok := updatedNode.Data["status"].(string); ok {
		if status != "fixed" {
			t.Errorf("Expected status fixed, got %s", status)
		}
	} else {
		t.Error("Status field not found or not a string")
	}
	
	// Check that verified_at was set
	if _, ok := updatedNode.Data["verified_at"]; !ok {
		t.Error("Expected verified_at to be set")
	}
	
	// Try to update non-existent finding
	err = agent.updateFindingStatus(ctx, "finding-2", "fixed")
	if err == nil {
		t.Error("Expected error for non-existent finding")
	}
}

// TestGetIsolatedEnvironment tests environment isolation
func TestGetIsolatedEnvironment(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		WorkDir: "/tmp/test-retests",
		Shell:   "/bin/bash",
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	
	env := agent.getIsolatedEnvironment()
	
	if len(env) == 0 {
		t.Error("Environment should not be empty")
	}
	
	// Check for basic environment variables
	found := false
	for _, e := range env {
		if strings.Contains(e, "PATH=") {
			found = true
			break
		}
	}
	
	if !found {
		t.Error("Expected PATH to be in environment")
	}
	
	found = false
	for _, e := range env {
		if strings.Contains(e, "SHELL=") {
			found = true
			break
		}
	}
	
	if !found {
		t.Error("Expected SHELL to be in environment")
	}
}

// TestCreateRetestDirectory tests directory creation
func TestCreateRetestDirectory(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		WorkDir: "/tmp/test-retests",
		Shell:   "/bin/bash",
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	
	// Create a directory
	jobID := "job-123"
	dir, err := agent.createRetestDirectory(jobID)
	if err != nil {
		t.Fatalf("Failed to create retest directory: %v", err)
	}
	
	if dir == "" {
		t.Error("Directory path should not be empty")
	}
	
	if !strings.Contains(dir, jobID) {
		t.Errorf("Expected directory to contain job ID, got %s", dir)
	}
}
