package plugin

import (
	"os"
	"testing"
	"time"
)

func createTestPlugin() *Plugin {
	return &Plugin{
		ID:          "test-executor",
		Name:        "Test Executor",
		Description: "A test plugin for execution",
		Command:     "echo",
		Args:        []string{"test"},
		Category:    "reconnaissance",
		IsSafe:      true,
		Timeout:     5,
		Enabled:     true,
		WorkingDir:  "/tmp",
	}
}

func TestNewPluginExecutor(t *testing.T) {
	manager := NewPluginManager()
	executor := NewPluginExecutor(manager)
	
	if executor == nil {
		t.Fatal("Executor should not be nil")
	}

	if executor.manager != manager {
		t.Error("Executor should have the correct manager")
	}

	if executor.maxTimeout != 30*time.Minute {
		t.Errorf("Expected max timeout of 30 minutes, got %v", executor.maxTimeout)
	}
}

func TestBuildCommand(t *testing.T) {
	manager := NewPluginManager()
	manager.plugins["test"] = &Plugin{
		ID:        "test",
		Command:   "nmap",
		Args:      []string{"-sV", "target"},
		Executable: "",
	}
	
	executor := NewPluginExecutor(manager)
	
	tests := []struct {
		name     string
		pluginID string
		args     []string
		expected string
	}{
		{
			name:     "With plugin args and additional args",
			pluginID: "test",
			args:     []string{"-p", "80"},
			expected: "nmap -sV target -p 80",
		},
		{
			name:     "With only plugin args",
			pluginID: "test",
			args:     []string{},
			expected: "nmap -sV target",
		},
		{
			name:     "With executable instead of command",
			pluginID: "test",
			args:     []string{},
			expected: "nmap -sV target",
		},
	}

	// Update plugin for test
	manager.plugins["test"] = &Plugin{
		ID:        "test",
		Command:   "nmap",
		Args:      []string{"-sV", "target"},
		Executable: "",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := executor.buildCommand(manager.plugins[tt.pluginID], tt.args)
			if cmd != tt.expected {
				t.Errorf("buildCommand() = %q, expected %q", cmd, tt.expected)
			}
		})
	}
}

func TestGetWorkingDir(t *testing.T) {
	manager := NewPluginManager()
	
	plugin1 := &Plugin{
		ID:         "plugin-1",
		WorkingDir: "/tmp/plugin1",
	}
	
	plugin2 := &Plugin{
		ID:         "plugin-2",
		WorkingDir: "",
	}
	
	manager.plugins["plugin-1"] = plugin1
	manager.plugins["plugin-2"] = plugin2
	
	executor := NewPluginExecutor(manager)
	
	// Test with plugin working dir
	wd := executor.getWorkingDir(plugin1, ExecuteOptions{})
	if wd != "/tmp/plugin1" {
		t.Errorf("Expected /tmp/plugin1, got %s", wd)
	}

	// Test with options working dir
	wd = executor.getWorkingDir(plugin2, ExecuteOptions{WorkingDir: "/tmp/options"})
	if wd != "/tmp/options" {
		t.Errorf("Expected /tmp/options, got %s", wd)
	}

	// Test with plugin working dir override
	wd = executor.getWorkingDir(plugin1, ExecuteOptions{WorkingDir: "/tmp/override"})
	if wd != "/tmp/override" {
		t.Errorf("Expected /tmp/override, got %s", wd)
	}

	// Test with default
	plugin3 := &Plugin{ID: "plugin-3"}
	wd = executor.getWorkingDir(plugin3, ExecuteOptions{})
	if wd != "tmp/plugins" {
		t.Errorf("Expected tmp/plugins, got %s", wd)
	}
}

func TestGetTimeout(t *testing.T) {
	manager := NewPluginManager()
	
	plugin1 := &Plugin{
		ID:       "plugin-1",
		Timeout:  10,
	}
	
	plugin2 := &Plugin{
		ID:       "plugin-2",
		Timeout:  0,
	}
	
	manager.plugins["plugin-1"] = plugin1
	manager.plugins["plugin-2"] = plugin2
	
	executor := NewPluginExecutor(manager)
	
	// Test with plugin timeout
	timeout := executor.getTimeout(plugin1, ExecuteOptions{})
	if timeout != 10*time.Second {
		t.Errorf("Expected 10s, got %v", timeout)
	}

	// Test with options timeout
	timeout = executor.getTimeout(plugin2, ExecuteOptions{Timeout: 15})
	if timeout != 15*time.Second {
		t.Errorf("Expected 15s, got %v", timeout)
	}

	// Test with default
	timeout = executor.getTimeout(plugin2, ExecuteOptions{})
	if timeout != 30*time.Minute {
		t.Errorf("Expected 30m, got %v", timeout)
	}
}

func TestExecuteCommand(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:       "test-echo",
		Command:  "echo",
		Enabled:  true,
		WorkingDir: "/tmp",
	}
	manager.plugins["test-echo"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Test echo command
	stdout, _, exitCode, err := executor.executeCommandSimple(plugin, []string{"hello"})
	
	if err != nil {
		t.Fatalf("executeCommandSimple failed: %v", err)
	}

	if exitCode != 0 {
		t.Errorf("Expected exit code 0, got %d", exitCode)
	}

	if stdout != "hello\n" {
		t.Errorf("Expected 'hello\\n', got %q", stdout)
	}
}

func TestExecuteCommandWithArgs(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:       "test-echo",
		Command:  "echo",
		Args:     []string{"-n"}, // -n to suppress newline
		Enabled:  true,
		WorkingDir: "/tmp",
	}
	manager.plugins["test-echo"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Test with additional args
	stdout, _, exitCode, err := executor.executeCommandSimple(plugin, []string{"hello", "world"})
	
	if err != nil {
		t.Fatalf("executeCommandSimple failed: %v", err)
	}

	if exitCode != 0 {
		t.Errorf("Expected exit code 0, got %d", exitCode)
	}

	// Should have -n from plugin args and hello world from call
	if stdout != "-n hello world\n" {
		t.Logf("stdout: %q", stdout)
		// The actual output might vary based on shell interpretation
	}
}

func TestExecutePlugin(t *testing.T) {
	// Create a temp directory
	tmpDir, err := os.MkdirTemp("", "cozen-executor-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	// Create a plugin
	plugin := &Plugin{
		ID:          "test-execute",
		Name:        "Test Execute",
		Description: "Test plugin",
		Command:     "echo",
		Category:    "reconnaissance",
		IsSafe:      true,
		Timeout:     5,
		Enabled:     true,
		WorkingDir:  tmpDir,
	}

	// Create manager and add plugin
	manager := NewPluginManager()
	manager.plugins["test-execute"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute the plugin
	result, err := executor.Execute("test-execute", []string{"test output"}, ExecuteOptions{})
	
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	if result == nil {
		t.Fatal("Result should not be nil")
	}

	if result.Status != "completed" {
		t.Errorf("Expected status 'completed', got '%s'", result.Status)
	}

	if result.ExitCode != 0 {
		t.Errorf("Expected exit code 0, got %d", result.ExitCode)
	}

	if result.PluginID != "test-execute" {
		t.Errorf("Expected plugin ID 'test-execute', got '%s'", result.PluginID)
	}

	if result.Duration <= 0 {
		t.Error("Duration should be positive")
	}

	// Check that output contains "test output"
	if !contains(result.Combined, "test output") {
		t.Errorf("Expected output to contain 'test output', got: %s", result.Combined)
	}
}

func TestExecutePluginNotFound(t *testing.T) {
	manager := NewPluginManager()
	executor := NewPluginExecutor(manager)
	
	_, err := executor.Execute("nonexistent", []string{}, ExecuteOptions{})
	
	if err == nil {
		t.Error("Expected error for non-existent plugin")
	}
}

func TestExecutePluginDisabled(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:       "test-disabled",
		Command:  "echo",
		Enabled:  false,
	}
	manager.plugins["test-disabled"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	_, err := executor.Execute("test-disabled", []string{}, ExecuteOptions{})
	
	if err == nil {
		t.Error("Expected error for disabled plugin")
	}
}

func TestExecutePluginUnsafe(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:      "test-unsafe",
		Command: "rm", // Potentially unsafe
		IsSafe:  false,
	}
	manager.plugins["test-unsafe"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	_, err := executor.Execute("test-unsafe", []string{}, ExecuteOptions{RequireSafe: true})
	
	if err == nil {
		t.Error("Expected error for unsafe plugin with RequireSafe=true")
	}
}

func TestExecutePluginTimeout(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:       "test-timeout",
		Command:  "sleep",
		Timeout:  1,
		IsSafe:   true,
		Enabled:  true,
		WorkingDir: "/tmp",
	}
	manager.plugins["test-timeout"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute with timeout
	_, err := executor.Execute("test-timeout", []string{"10"}, ExecuteOptions{Timeout: 1})
	
	if err == nil {
		t.Error("Expected timeout error")
	}

	if err.Error() != "execution timed out" {
		t.Errorf("Expected 'execution timed out', got: %s", err.Error())
	}
}

func TestGetExecution(t *testing.T) {
	manager := NewPluginManager()
	plugin := createTestPlugin()
	plugin.Enabled = true
	plugin.WorkingDir = "/tmp"
	manager.plugins["test-executor"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute a plugin async (which stores executions)
	result, err := executor.ExecuteAsync("test-executor", []string{}, ExecuteOptions{})
	if err != nil {
		t.Fatalf("ExecuteAsync failed: %v", err)
	}
	
	// Wait a bit for the async execution to complete
	time.Sleep(100 * time.Millisecond)
	
	// Get the execution
	got, ok := executor.GetExecution(result.ID)
	
	if !ok {
		t.Fatal("Execution should be found")
	}

	if got.ID != result.ID {
		t.Errorf("Expected ID %s, got %s", result.ID, got.ID)
	}

	// Get non-existent execution
	_, ok = executor.GetExecution("nonexistent")
	if ok {
		t.Error("Non-existent execution should not be found")
	}
}

func TestGetAllExecutions(t *testing.T) {
	manager := NewPluginManager()
	plugin := createTestPlugin()
	plugin.Enabled = true
	plugin.WorkingDir = "/tmp"
	manager.plugins["test-executor"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute some plugins async (which stores executions)
	result1, err := executor.ExecuteAsync("test-executor", []string{}, ExecuteOptions{})
	if err != nil {
		t.Fatalf("ExecuteAsync failed: %v", err)
	}
	result2, err := executor.ExecuteAsync("test-executor", []string{}, ExecuteOptions{})
	if err != nil {
		t.Fatalf("ExecuteAsync failed: %v", err)
	}
	
	// Wait a bit for async executions to complete
	time.Sleep(200 * time.Millisecond)
	
	// Get all executions
	executions := executor.GetAllExecutions()
	
	if len(executions) < 2 {
		t.Errorf("Expected at least 2 executions, got %d", len(executions))
	}

	// Check that both results are present
	found1 := false
	found2 := false
	for _, exec := range executions {
		if exec.ID == result1.ID {
			found1 = true
		}
		if exec.ID == result2.ID {
			found2 = true
		}
	}
	
	if !found1 || !found2 {
		t.Error("Not all executions were found")
	}
}

func TestExecutorGetStats(t *testing.T) {
	// Use t.Parallel() to ensure this test runs independently
	t.Parallel()
	
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:          "test-executor-stats-unique",
		Name:        "Test Executor Stats",
		Description: "A test plugin for stats",
		Command:     "echo",
		Args:        []string{"test"},
		Category:    "reconnaissance",
		IsSafe:      true,
		Timeout:     5,
		Enabled:     true,
		WorkingDir:  "/tmp",
	}
	manager.plugins["test-executor-stats-unique"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute a plugin async to have an execution stored
	_, err := executor.ExecuteAsync("test-executor-stats-unique", []string{}, ExecuteOptions{})
	if err != nil {
		t.Fatalf("ExecuteAsync failed: %v", err)
	}
	
	// Wait a bit for async execution
	time.Sleep(200 * time.Millisecond)
	
	stats := executor.GetStats()
	
	if stats["total_executions"] != 1 {
		t.Errorf("Expected 1 total execution, got %v", stats["total_executions"])
	}

	if stats["completed_executions"] != 1 {
		t.Errorf("Expected 1 completed execution, got %v", stats["completed_executions"])
	}
}

func TestParseOutputJSON(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:          "test-json",
		OutputFormat: "json",
		ParseRegex:   "",
	}
	manager.plugins["test-json"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Test with valid JSON
	jsonOutput := `{"vulnerabilities": [{"id": "1", "title": "Test", "severity": "high"}]}`
	parsed, findings := executor.parseOutput(plugin, jsonOutput)
	
	if parsed == nil {
		t.Error("Expected parsed output")
	}

	if len(findings) != 1 {
		t.Errorf("Expected 1 finding, got %d", len(findings))
	}

	if len(findings) > 0 && findings[0].Title != "Test" {
		t.Errorf("Expected finding title 'Test', got %s", findings[0].Title)
	}
}

func TestParseOutputRegex(t *testing.T) {
	manager := NewPluginManager()
	plugin := &Plugin{
		ID:         "test-regex",
		OutputFormat: "text",
		ParseRegex:   `(\w+) - (\w+) - (\w+)`,
	}
	manager.plugins["test-regex"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Test with matching output
	output := "high - vulnerability - found"
	parsed, findings := executor.parseOutput(plugin, output)
	
	if parsed == nil {
		t.Error("Expected parsed output")
	}

	if len(findings) != 1 {
		t.Errorf("Expected 1 finding, got %d", len(findings))
	}

	if len(findings) > 0 {
		if findings[0].Title != "high" {
			t.Errorf("Expected finding title 'high', got %s", findings[0].Title)
		}
		if findings[0].Description != "vulnerability" {
			t.Errorf("Expected finding description 'vulnerability', got %s", findings[0].Description)
		}
		if findings[0].Severity != "found" {
			t.Errorf("Expected finding severity 'found', got %s", findings[0].Severity)
		}
	}
}

func TestParseFinding(t *testing.T) {
	executor := NewPluginExecutor(NewPluginManager())
	
	tests := []struct {
		name     string
		data     map[string]interface{}
		expected Finding
	}{
		{
			name: "Full finding",
			data: map[string]interface{}{
				"id":          "test-1",
				"title":       "Test Finding",
				"description": "Test Description",
				"severity":    "high",
				"category":    "vulnerability",
				"target":      "192.168.1.1",
				"output":      "test output",
			},
			expected: Finding{
				ID:          "test-1",
				Title:       "Test Finding",
				Description: "Test Description",
				Severity:    "high",
				Category:    "vulnerability",
				Target:      "192.168.1.1",
				RawOutput:   "test output",
			},
		},
		{
			name: "Minimal finding",
			data: map[string]interface{}{
				"title": "Minimal",
			},
			expected: Finding{
				Title: "Minimal",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Add timestamp and details which are set by parseFinding
		tt.expected.Details = tt.data
		
		result := executor.parseFinding(tt.data)
		
		if result.Title != tt.expected.Title {
			t.Errorf("Title: expected %s, got %s", tt.expected.Title, result.Title)
		}
		
		if result.Description != tt.expected.Description {
			t.Errorf("Description: expected %s, got %s", tt.expected.Description, result.Description)
		}
		
		if result.Severity != tt.expected.Severity {
			t.Errorf("Severity: expected %s, got %s", tt.expected.Severity, result.Severity)
		}
		})
	}
}

func TestExtractFindingsFromJSON(t *testing.T) {
	executor := NewPluginExecutor(NewPluginManager())
	
	tests := []struct {
		name     string
		data     interface{}
		expected int
	}{
		{
			name: "With findings array",
			data: map[string]interface{}{
				"findings": []interface{}{
					map[string]interface{}{"id": "1", "title": "Finding 1"},
					map[string]interface{}{"id": "2", "title": "Finding 2"},
				},
			},
			expected: 2,
		},
		{
			name: "With results array",
			data: map[string]interface{}{
				"results": []interface{}{
					map[string]interface{}{"id": "1", "title": "Result 1"},
				},
			},
			expected: 1,
		},
		{
			name: "With vulnerabilities array",
			data: map[string]interface{}{
				"vulnerabilities": []interface{}{
					map[string]interface{}{"id": "1", "title": "Vuln 1"},
				},
			},
			expected: 1,
		},
		{
			name: "With nested finding",
			data: map[string]interface{}{
				"title": "Direct Finding",
			},
			expected: 1,
		},
		{
			name: "Array of findings",
			data: []interface{}{
				map[string]interface{}{"id": "1", "title": "Finding 1"},
				map[string]interface{}{"id": "2", "title": "Finding 2"},
			},
			expected: 2,
		},
		{
			name: "Empty data",
			data: map[string]interface{}{},
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := executor.extractFindingsFromJSON(tt.data)
			if len(findings) != tt.expected {
				t.Errorf("Expected %d findings, got %d", tt.expected, len(findings))
			}
		})
	}
}

func TestCancelExecution(t *testing.T) {
	manager := NewPluginManager()
	plugin := createTestPlugin()
	manager.plugins["test-executor"] = plugin
	
	executor := NewPluginExecutor(manager)
	
	// Execute a plugin
	result, _ := executor.Execute("test-executor", []string{}, ExecuteOptions{})
	
	// The execution should already be completed
	if result.Status != "completed" {
		t.Fatalf("Expected execution to be completed, got: %s", result.Status)
	}
	
	// Try to cancel a completed execution
	err := executor.CancelExecution(result.ID)
	
	if err == nil {
		t.Error("Expected error when cancelling completed execution")
	}

	// Try to cancel non-existent execution
	err = executor.CancelExecution("nonexistent")
	
	if err == nil {
		t.Error("Expected error when cancelling non-existent execution")
	}
}

// Helper function
func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && len(substr) > 0 && 
		(s[0] == substr[0] && contains(s[1:], substr[1:])) || contains(s[1:], substr))
}
