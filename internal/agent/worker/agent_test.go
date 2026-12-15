package worker

import (
	"context"
	"fmt"
	"os"
	
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// MockGraphClient implements core.GraphClient for testing
type MockGraphClient struct {
	mu      sync.Mutex
	Nodes   []*core.Node
	Edges   []*core.Edge
	LastErr error
}

// ClaimIntentNode mirrors the Postgres atomic claim: under a lock, only
// the first caller for a still-pending, still-unassigned intent wins.
func (m *MockGraphClient) ClaimIntentNode(ctx context.Context, intentID, worker string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.Nodes {
		if n.ID != intentID || n.Type != "intent" {
			continue
		}
		assigned, _ := n.Data["assigned_worker"].(string)
		if assigned != "" || n.Data["status"] != string(core.IntentStatusPending) {
			return false, nil
		}
		n.Data["assigned_worker"] = worker
		n.Data["status"] = string(core.IntentStatusAssigned)
		return true, nil
	}
	return false, nil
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
	m.mu.Lock()
	defer m.mu.Unlock()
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
		// Filter by status if specified
		if status, ok := filters["status"].(string); ok {
			if n.Data["status"] != status {
				continue
			}
		}
		// Filter by assigned_worker if specified (nil means not assigned)
		if assigned, ok := filters["assigned_worker"]; ok {
			if assigned == nil {
				// Filter for unassigned
				if _, hasWorker := n.Data["assigned_worker"]; hasWorker {
					continue
				}
			}
		}
		// Return a copy, as the real Postgres-backed client does: each
		// caller scans its own row, so one worker reading a candidate's
		// data never races another worker mutating the stored node.
		cp := &core.Node{
			ID:        n.ID,
			Type:      n.Type,
			CreatedAt: n.CreatedAt,
			UpdatedAt: n.UpdatedAt,
			Data:      make(map[string]interface{}, len(n.Data)),
		}
		for k, v := range n.Data {
			cp.Data[k] = v
		}
		result = append(result, cp)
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
	// Create temp directory for testing
	tmpDir, err := os.MkdirTemp("", "cozen-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{
		WorkerID:     0,
		WorkDir:      tmpDir,
		ToolTimeouts: map[string]time.Duration{"default": 30 * time.Second},
		Shell:        "/bin/bash",
	}

	agent := NewAgent(graphClient, llmClient, config)

	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}

	if agent.GetType() != core.AgentTypeWorker {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypeWorker, agent.GetType())
	}

	if agent.GetID() == "" {
		t.Error("Agent ID should not be empty")
	}

	if agent.workerID != 0 {
		t.Errorf("Expected worker ID 0, got %d", agent.workerID)
	}
}

// TestCreateTaskFromIntent tests task creation from intent
func TestCreateTaskFromIntent(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	intent := &core.Intent{
		ID:   "intent-1",
		Title: "Vulnerability Scan",
		Parameters: map[string]interface{}{
			"type":       "vulnerability_scan",
			"target":     "192.168.1.1",
			"target_type": "ip",
		},
		Priority: 1,
	}

	task, err := agent.createTaskFromIntent(intent)
	if err != nil {
		t.Fatalf("createTaskFromIntent failed: %v", err)
	}

	if task == nil {
		t.Fatal("createTaskFromIntent returned nil")
	}

	if task.IntentID != intent.ID {
		t.Errorf("Expected IntentID %s, got %s", intent.ID, task.IntentID)
	}

	if task.Type != "vulnerability_scan" {
		t.Errorf("Expected Type vulnerability_scan, got %s", task.Type)
	}

	if task.Priority != 1 {
		t.Errorf("Expected Priority 1, got %d", task.Priority)
	}

	if task.Status != string(core.TaskStatusInProgress) {
		t.Errorf("Expected Status in_progress, got %s", task.Status)
	}

	// Check payload
	if payload := task.Payload; payload != nil {
		if payload["tool"] != "nmap" {
			t.Errorf("Expected tool nmap, got %v", payload["tool"])
		}
		if payload["target"] != "192.168.1.1" {
			t.Errorf("Expected target 192.168.1.1, got %v", payload["target"])
		}
	} else {
		t.Error("Payload should be a map")
	}
}

// TestMapIntentToCommand tests intent to command mapping
func TestMapIntentToCommand(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	tests := []struct {
		name       string
		intentType string
		target     string
		targetType string
		wantTool   string
		wantPrefix string // Command should start with this
	}{
		{
			name:       "vulnerability_scan_ip",
			intentType: "vulnerability_scan",
			target:     "192.168.1.1",
			targetType: "ip",
			wantTool:   "nmap",
			wantPrefix: "nmap -sV --script vuln --top-ports 1000",
		},
		{
			name:       "network_enumeration_domain",
			intentType: "network_enumeration",
			target:     "example.com",
			targetType: "domain",
			wantTool:   "nmap",
			wantPrefix: "nmap -sS -sV -O",
		},
		{
			name:       "service_enumeration_ip",
			intentType: "service_enumeration",
			target:     "10.0.0.1",
			targetType: "ip",
			wantTool:   "nmap",
			wantPrefix: "nmap -sV -p-",
		},
		{
			name:       "web_testing_url",
			intentType: "web_testing",
			target:     "https://example.com",
			targetType: "url",
			wantTool:   "nikto",
			wantPrefix: "nikto -h",
		},
		{
			name:       "general_assessment_domain",
			intentType: "general_assessment",
			target:     "example.com",
			targetType: "domain",
			wantTool:   "nmap",
			wantPrefix: "nmap -sS -sV -O -A",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool, command, err := agent.mapIntentToCommand(tt.intentType, tt.target, tt.targetType)
			if err != nil {
				t.Fatalf("mapIntentToCommand failed: %v", err)
			}

			if tool != tt.wantTool {
				t.Errorf("Expected tool %s, got %s", tt.wantTool, tool)
			}

			if len(command) < len(tt.wantPrefix) || command[:len(tt.wantPrefix)] != tt.wantPrefix {
				t.Errorf("Expected command to start with %s, got %s", tt.wantPrefix, command)
			}
		})
	}
}

// TestExecuteTask tests task execution
func TestExecuteTask(t *testing.T) {
	// Create temp directory for testing
	tmpDir, err := os.MkdirTemp("", "cozen-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{
		WorkDir: tmpDir,
		Shell:   "/bin/bash",
		ToolTimeouts: map[string]time.Duration{
			"default": 5 * time.Second,
			"echo":    1 * time.Second,
		},
	}
	agent := NewAgent(graphClient, llmClient, config)

	// Test echo command
	task := &core.Task{
		ID:      "task-1",
		Type:    "test",
		Payload: map[string]interface{}{
			"tool":    "echo",
			"command": "echo hello",
		},
		Status: string(core.TaskStatusInProgress),
	}

	// Create a context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := agent.executeTask(ctx, task)
	if err != nil {
		t.Fatalf("executeTask failed: %v", err)
	}

	if result == nil {
		t.Fatal("executeTask returned nil result")
	}

	if result.ToolName != "echo" {
		t.Errorf("Expected ToolName echo, got %s", result.ToolName)
	}

	if result.ExitCode != 0 {
		t.Errorf("Expected ExitCode 0, got %d", result.ExitCode)
	}

	if result.Stdout != "hello\n" {
		t.Errorf("Expected Stdout 'hello\\n', got %s", result.Stdout)
	}

	if result.Duration <= 0 {
		t.Error("Expected Duration > 0")
	}
}

// TestStoreTask tests task storage
func TestStoreTask(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// First, create an intent node
	intentNode := &core.Node{
		ID:   "intent-1",
		Type: "intent",
		Data: map[string]interface{}{
			"goal_id": "goal-1",
			"title":   "Test Intent",
			"status":  "assigned",
		},
	}
	graphClient.Nodes = append(graphClient.Nodes, intentNode)

	// Create a task
	task := &core.Task{
		ID:       "task-1",
		IntentID: "intent-1",
		AgentID:  "worker-0",
		Type:     "test",
		Priority: 1,
		Status:   string(core.TaskStatusInProgress),
		Payload: map[string]interface{}{
			"tool":    "echo",
			"command": "echo test",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	// Store the task
	err := agent.storeTask(context.Background(), task)
	if err != nil {
		t.Fatalf("storeTask failed: %v", err)
	}

	// Should have created task node
	if len(graphClient.Nodes) < 2 {
		t.Error("Expected task node to be created")
	}

	// Should have created edge
	if len(graphClient.Edges) < 1 {
		t.Error("Expected edge to be created")
	}

	// The edge target must be the id the graph actually assigned the task
	// node (storeTask also updates task.ID to it), not the local "task-1"
	// that was never stored. See TestStoreTask_EdgeTargetsStoredNode.
	if len(graphClient.Edges) > 0 {
		edge := graphClient.Edges[0]
		if edge.SourceID != "intent-1" {
			t.Errorf("Expected source ID intent-1, got %s", edge.SourceID)
		}
		if edge.TargetID != task.ID {
			t.Errorf("edge target %q does not match stored task node %q", edge.TargetID, task.ID)
		}
	}
}

// TestUpdateTaskResult tests task result update
func TestUpdateTaskResult(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	// Create a task node
	taskNode := &core.Node{
		ID:   "task-1",
		Type: "task",
		Data: map[string]interface{}{
			"intent_id": "intent-1",
			"status":    "in_progress",
		},
	}
	graphClient.Nodes = append(graphClient.Nodes, taskNode)

	// Create task
	task := &core.Task{
		ID:      "task-1",
		Status:  string(core.TaskStatusInProgress),
		Payload: map[string]interface{}{},
	}

	// Create result
	result := &core.ToolResult{
		ToolName:    "echo",
		Command:     "echo test",
		ExitCode:    0,
		Stdout:      "test\n",
		Stderr:      "",
		Duration:    100 * time.Millisecond,
		StartedAt:   time.Now(),
		CompletedAt: time.Now(),
		Error:       "",
	}

	// Update task with result
	err := agent.updateTaskResult(context.Background(), task, result)
	if err != nil {
		t.Fatalf("updateTaskResult failed: %v", err)
	}

	// Verify node was updated
	if len(graphClient.Nodes) != 1 {
		t.Error("Expected 1 node")
	}

	updatedNode := graphClient.Nodes[0]
	if updatedNode.Data["status"] != "completed" {
		t.Errorf("Expected status completed, got %v", updatedNode.Data["status"])
	}

	if resultData, ok := updatedNode.Data["result"].(map[string]interface{}); ok {
		if resultData["tool_name"] != "echo" {
			t.Errorf("Expected tool_name echo, got %v", resultData["tool_name"])
		}
		if resultData["exit_code"] != float64(0) && resultData["exit_code"] != 0 {
			t.Errorf("Expected exit_code 0, got %v", resultData["exit_code"])
		}
	} else {
		t.Error("Result should be a map")
	}
}

// TestCreateTaskDirectory tests task directory creation
func TestCreateTaskDirectory(t *testing.T) {
	// Create temp directory for testing
	tmpDir, err := os.MkdirTemp("", "cozen-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{
		WorkDir: tmpDir,
	}
	agent := NewAgent(graphClient, llmClient, config)

	// Create task directory
	taskID := "test-task-123"
	taskDir, err := agent.createTaskDirectory(taskID)
	if err != nil {
		t.Fatalf("createTaskDirectory failed: %v", err)
	}

	// Verify directory was created
	if !strings.Contains(taskDir, taskID) {
		t.Errorf("Expected taskDir to contain %s, got %s", taskID, taskDir)
	}

	// Verify directory exists
	info, err := os.Stat(taskDir)
	if err != nil {
		t.Errorf("Task directory should exist: %v", err)
	}

	if !info.IsDir() {
		t.Error("Task directory should be a directory")
	}

	// Verify permissions
	if info.Mode().Perm() != 0700 {
		t.Errorf("Expected permissions 0700, got %o", info.Mode().Perm())
	}
}

// TestGetIsolatedEnvironment tests environment isolation
func TestGetIsolatedEnvironment(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	config := &Config{}
	agent := NewAgent(graphClient, llmClient, config)

	env := agent.getIsolatedEnvironment()

	// Check for required environment variables
	requiredVars := map[string]string{
		"PATH":   "=",
		"HOME":   "=",
		"SHELL":  "=",
		"USER":   "=",
		"LC_ALL": "=",
		"LANG":   "=",
	}

	for varName := range requiredVars {
		found := false
		for _, e := range env {
			if strings.HasPrefix(e, varName+"=") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("Expected environment variable %s to be set", varName)
		}
	}

	// Check that PATH is set to a safe value
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			path := strings.TrimPrefix(e, "PATH=")
			if !strings.Contains(path, "/usr/bin") && !strings.Contains(path, "/bin") {
				t.Errorf("Expected PATH to contain /usr/bin or /bin, got %s", path)
			}
			break
		}
	}
}

// TestExtractHelpers tests helper functions
func TestExtractHelpers(t *testing.T) {
	m := map[string]interface{}{
		"string": "value",
		"int":    float64(42),
		"map":    map[string]interface{}{"key": "value"},
		"nil":    nil,
	}

	// Test extractString
	if extractString(m, "string") != "value" {
		t.Error("extractString failed for string")
	}
	if extractString(m, "missing") != "" {
		t.Error("extractString should return empty for missing key")
	}
	if extractString(m, "int") != "" {
		t.Error("extractString should return empty for non-string")
	}
	if extractString(nil, "key") != "" {
		t.Error("extractString should return empty for nil map")
	}

	// Test extractInt
	if extractInt(m, "int") != 42 {
		t.Error("extractInt failed for int")
	}
	if extractInt(m, "missing") != 0 {
		t.Error("extractInt should return 0 for missing key")
	}
	if extractInt(m, "string") != 0 {
		t.Error("extractInt should return 0 for non-int")
	}
	if extractInt(nil, "key") != 0 {
		t.Error("extractInt should return 0 for nil map")
	}

	// Test extractMap
	if extractMap(m, "map") == nil {
		t.Error("extractMap failed for map")
	}
	if extractMap(m, "missing") != nil {
		t.Error("extractMap should return nil for missing key")
	}
	if extractMap(nil, "key") != nil {
		t.Error("extractMap should return nil for nil map")
	}
}

// TestErrorToString tests error to string conversion
func TestErrorToString(t *testing.T) {
	// Test nil error
	if errorToString(nil) != "" {
		t.Error("errorToString should return empty for nil error")
	}

	// Test non-nil error
	testErr := fmt.Errorf("test error")
	if errorToString(testErr) != "test error" {
		t.Errorf("Expected 'test error', got '%s'", errorToString(testErr))
	}
}

// TestClaimIntent_NoDuplicateClaims is the regression test for the
// duplicate-worker bug: with one pending intent and many workers all
// claiming at once, exactly one worker must win it.
func TestClaimIntent_NoDuplicateClaims(t *testing.T) {
	graph := &MockGraphClient{
		Nodes: []*core.Node{
			{
				ID:   "intent-1",
				Type: "intent",
				Data: map[string]interface{}{
					"status": string(core.IntentStatusPending),
					"title":  "Vulnerability Scan",
				},
				CreatedAt: time.Now(),
			},
		},
	}
	llm := &MockLLMClient{}

	const workers = 8
	var wg sync.WaitGroup
	var winMu sync.Mutex
	wins := 0

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			agent := NewAgent(graph, llm, &Config{WorkerID: id})
			intent, err := agent.ClaimIntent(context.Background())
			if err != nil {
				t.Errorf("worker %d: unexpected error: %v", id, err)
				return
			}
			if intent != nil {
				winMu.Lock()
				wins++
				winMu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if wins != 1 {
		t.Fatalf("expected exactly 1 worker to claim the intent, got %d", wins)
	}
}

// TestStoreTask_EdgeTargetsStoredNode is the regression test for the edge
// foreign-key bug: storeTask must build the intent->task edge against the
// id the graph actually assigned the task node, not the worker's local
// pre-generated id (which was never stored).
func TestStoreTask_EdgeTargetsStoredNode(t *testing.T) {
	graph := &MockGraphClient{
		Nodes: []*core.Node{
			{ID: "intent-real", Type: "intent", Data: map[string]interface{}{"status": "assigned"}},
		},
	}
	agent := NewAgent(graph, &MockLLMClient{}, &Config{WorkerID: 0})

	task := &core.Task{
		ID:        "local-task-id",
		IntentID:  "intent-real",
		Type:      "vulnerability_scan",
		Status:    string(core.TaskStatusInProgress),
		Payload:   map[string]interface{}{"tool": "nmap"},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := agent.storeTask(context.Background(), task); err != nil {
		t.Fatalf("storeTask: %v", err)
	}

	// Find the task node the graph actually stored.
	var storedTaskID string
	for _, n := range graph.Nodes {
		if n.Type == string(core.NodeTypeTask) {
			storedTaskID = n.ID
		}
	}
	if storedTaskID == "" {
		t.Fatal("no task node was stored")
	}

	// Exactly one intent->task edge, and its target must be a node that exists.
	if len(graph.Edges) != 1 {
		t.Fatalf("expected 1 edge, got %d", len(graph.Edges))
	}
	edge := graph.Edges[0]
	if edge.TargetID != storedTaskID {
		t.Fatalf("edge target %q does not match stored task node %q (FK would fail)", edge.TargetID, storedTaskID)
	}
	if _, err := graph.GetNode(context.Background(), edge.TargetID); err != nil {
		t.Fatalf("edge target node not found: %v", err)
	}
	// And task.ID must have been updated so later result writes hit the real node.
	if task.ID != storedTaskID {
		t.Fatalf("task.ID %q was not updated to stored id %q", task.ID, storedTaskID)
	}
}
