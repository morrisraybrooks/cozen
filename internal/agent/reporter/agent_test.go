package reporter

import (
	"context"
	"encoding/json"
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

// TestNewAgent tests creating a new Reporter Agent
func TestNewAgent(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, nil)
	
	if agent == nil {
		t.Fatal("NewAgent returned nil")
	}
	
	if agent.GetType() != core.AgentTypeReporter {
		t.Errorf("Expected agent type %s, got %s", core.AgentTypeReporter, agent.GetType())
	}
	
	if agent.config == nil {
		t.Error("Config should not be nil")
	}
	
	if agent.config.OutputDir != "/tmp/cozen-reports" {
		t.Errorf("Expected OutputDir /tmp/cozen-reports, got %s", agent.config.OutputDir)
	}
	
	if len(agent.config.Formats) != 2 {
		t.Errorf("Expected 2 formats, got %d", len(agent.config.Formats))
	}
}

// TestNewAgentWithConfig tests creating a Reporter Agent with custom config
func TestNewAgentWithConfig(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	config := &Config{
		OutputDir:   "/custom/output",
		Formats:     []string{"json", "html", "markdown"},
		TemplateDir: "/custom/templates",
	}
	
	agent := NewAgent(graphClient, llmClient, config)
	
	if agent.config.OutputDir != "/custom/output" {
		t.Errorf("Expected OutputDir /custom/output, got %s", agent.config.OutputDir)
	}
	
	if len(agent.config.Formats) != 3 {
		t.Errorf("Expected 3 formats, got %d", len(agent.config.Formats))
	}
}

// TestGenerateReport tests report generation
func TestGenerateReport(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings to the graph
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":          "Critical SQL Injection",
			"severity":       "critical",
			"category":       "sql_injection",
			"description":    "SQL injection vulnerability in login form",
			"recommendation": "Use prepared statements",
			"affected_assets": []string{"192.168.1.1"},
			"cve_ids":         []string{"CVE-2021-1234"},
			"status":          "confirmed",
			"goal_id":       "goal-1",
			"discovered_by":   "goal-1",
			"discovered_at":   time.Now().Add(-1 * time.Hour).Format(time.RFC3339),
		},
		CreatedAt: time.Now().Add(-1 * time.Hour),
		UpdatedAt: time.Now().Add(-1 * time.Hour),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":          "XSS Vulnerability",
			"severity":       "high",
			"category":       "xss",
			"description":    "Cross-site scripting in search",
			"recommendation": "Sanitize input",
			"affected_assets": []string{"192.168.1.2"},
			"cve_ids":         []string{"CVE-2021-5678"},
			"status":          "confirmed",
			"goal_id":       "goal-1",
			"discovered_by":   "goal-1",
			"discovered_at":   time.Now().Add(-30 * time.Minute).Format(time.RFC3339),
		},
		CreatedAt: time.Now().Add(-30 * time.Minute),
		UpdatedAt: time.Now().Add(-30 * time.Minute),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":       "Info Disclosure",
			"severity":    "medium",
			"category":    "information_disclosure",
			"description": "Server version disclosed",
			"status":      "unconfirmed",
			"goal_id":       "goal-1",
			"discovered_by": "goal-1",
			"discovered_at": time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
		},
		CreatedAt: time.Now().Add(-15 * time.Minute),
		UpdatedAt: time.Now().Add(-15 * time.Minute),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, findingNode3}
	
	// Add goal
	goalNode := &core.Node{
		ID:   "goal-1",
		Type: "goal",
		Data: map[string]interface{}{
			"title":       "Penetration Test",
			"description": "Full assessment",
			"status":      "completed",
		},
		CreatedAt: time.Now().Add(-2 * time.Hour),
		UpdatedAt: time.Now(),
	}
	graphClient.Nodes = append(graphClient.Nodes, goalNode)
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	if err := agent.UpdateState(ctx); err != nil {
		t.Fatalf("Failed to update state: %v", err)
	}
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		GoalID:     "goal-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if report == nil {
		t.Fatal("GenerateReport returned nil")
	}
	
	if report.ID == "" {
		t.Error("Report ID should not be empty")
	}
	
	if report.GoalID != "goal-1" {
		t.Errorf("Expected GoalID goal-1, got %s", report.GoalID)
	}
	
	if report.OperatorID != "operator-1" {
		t.Errorf("Expected OperatorID operator-1, got %s", report.OperatorID)
	}
	
	if len(report.Findings) != 3 {
		t.Errorf("Expected 3 findings, got %d", len(report.Findings))
	}
	
	// Check statistics
	if report.Statistics.TotalFindings != 3 {
		t.Errorf("Expected 3 total findings, got %d", report.Statistics.TotalFindings)
	}
	
	if report.Statistics.CriticalFindings != 1 {
		t.Errorf("Expected 1 critical finding, got %d", report.Statistics.CriticalFindings)
	}
	
	if report.Statistics.HighFindings != 1 {
		t.Errorf("Expected 1 high finding, got %d", report.Statistics.HighFindings)
	}
	
	if report.Statistics.MediumFindings != 1 {
		t.Errorf("Expected 1 medium finding, got %d", report.Statistics.MediumFindings)
	}
	
	if report.ExecutiveSummary == "" {
		t.Error("Executive summary should not be empty")
	}
	
	// Check that findings are sorted by severity (critical first)
	if report.Findings[0].Severity != "critical" {
		t.Errorf("Expected first finding to be critical, got %s", report.Findings[0].Severity)
	}
	
	if report.Findings[1].Severity != "high" {
		t.Errorf("Expected second finding to be high, got %s", report.Findings[1].Severity)
	}
	
	if report.Findings[2].Severity != "medium" {
		t.Errorf("Expected third finding to be medium, got %s", report.Findings[2].Severity)
	}
}

// TestGenerateReportAllFindings tests report generation with all findings
func TestGenerateReportAllFindings(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Issue 1",
			"severity": "critical",
			"status":   "confirmed",
		},
		CreatedAt: time.Now().Add(-1 * time.Hour),
		UpdatedAt: time.Now().Add(-1 * time.Hour),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Issue 2",
			"severity": "high",
			"status":   "unconfirmed",
		},
		CreatedAt: time.Now().Add(-30 * time.Minute),
		UpdatedAt: time.Now().Add(-30 * time.Minute),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report without goal filter (all findings)
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if len(report.Findings) != 2 {
		t.Errorf("Expected 2 findings, got %d", len(report.Findings))
	}
}

// TestGenerateReportWithFilters tests report generation with filters
func TestGenerateReportWithFilters(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different severities
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Critical Issue",
			"severity": "critical",
			"category": "sql_injection",
			"status":   "confirmed",
		},
		CreatedAt: time.Now().Add(-1 * time.Hour),
		UpdatedAt: time.Now().Add(-1 * time.Hour),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "High Issue",
			"severity": "high",
			"category": "xss",
			"status":   "confirmed",
		},
		CreatedAt: time.Now().Add(-30 * time.Minute),
		UpdatedAt: time.Now().Add(-30 * time.Minute),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Low Issue",
			"severity": "low",
			"category": "misconfiguration",
			"status":   "confirmed",
		},
		CreatedAt: time.Now().Add(-15 * time.Minute),
		UpdatedAt: time.Now().Add(-15 * time.Minute),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, findingNode3}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report with severity filter
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
		Filters: map[string]interface{}{
			"severity": "critical",
		},
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if len(report.Findings) != 1 {
		t.Errorf("Expected 1 finding with critical severity, got %d", len(report.Findings))
	}
	
	if report.Findings[0].Severity != "critical" {
		t.Errorf("Expected critical severity, got %s", report.Findings[0].Severity)
	}
	
	// Test category filter
	req.Filters = map[string]interface{}{
		"category": "xss",
	}
	
	report, err = agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if len(report.Findings) != 1 {
		t.Errorf("Expected 1 finding with xss category, got %d", len(report.Findings))
	}
	
	if report.Findings[0].Category != "xss" {
		t.Errorf("Expected xss category, got %s", report.Findings[0].Category)
	}
}

// TestGenerateJSON tests JSON report generation
func TestGenerateJSON(t *testing.T) {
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
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Generate JSON
	jsonData, err := agent.generateJSON(report)
	if err != nil {
		t.Fatalf("Failed to generate JSON: %v", err)
	}
	
	if len(jsonData) == 0 {
		t.Error("JSON data should not be empty")
	}
	
	// Check that it's valid JSON by trying to unmarshal
	var result map[string]interface{}
	if err := json.Unmarshal(jsonData, &result); err != nil {
		t.Errorf("Generated JSON is invalid: %v", err)
	}
	
	// Check for expected fields
	if result["id"] == nil {
		t.Error("JSON should contain id field")
	}
	
	if result["title"] == nil {
		t.Error("JSON should contain title field")
	}
	
	if result["findings"] == nil {
		t.Error("JSON should contain findings field")
	}
}

// TestGenerateMarkdown tests Markdown report generation
func TestGenerateMarkdown(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add a finding
	findingNode := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":       "Test Finding",
			"severity":    "high",
			"category":    "xss",
			"description": "Test description",
			"status":       "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	graphClient.Nodes = []*core.Node{findingNode}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "markdown",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Generate Markdown
	mdData, err := agent.generateMarkdown(report)
	if err != nil {
		t.Fatalf("Failed to generate Markdown: %v", err)
	}
	
	if len(mdData) == 0 {
		t.Error("Markdown data should not be empty")
	}
	
	// Check for expected content
	mdStr := string(mdData)
	if !strings.Contains(mdStr, "# ") {
		t.Error("Markdown should contain title")
	}
	
	if !strings.Contains(mdStr, "Test Finding") {
		t.Error("Markdown should contain finding title")
	}
	
	if !strings.Contains(mdStr, "## Findings") {
		t.Error("Markdown should contain Findings section")
	}
}

// TestGenerateCSV tests CSV report generation
func TestGenerateCSV(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add a finding
	findingNode := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Test Finding",
			"severity": "high",
			"category": "xss",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	graphClient.Nodes = []*core.Node{findingNode}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "csv",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Generate CSV
	csvData, err := agent.generateCSV(report)
	if err != nil {
		t.Fatalf("Failed to generate CSV: %v", err)
	}
	
	if len(csvData) == 0 {
		t.Error("CSV data should not be empty")
	}
	
	// Check for header
	csvStr := string(csvData)
	if !strings.Contains(csvStr, "ID,Title,Severity") {
		t.Error("CSV should contain header")
	}
	
	// Check for finding data
	if !strings.Contains(csvStr, "finding-1") {
		t.Error("CSV should contain finding ID")
	}
	
	if !strings.Contains(csvStr, "Test Finding") {
		t.Error("CSV should contain finding title")
	}
}

// TestGenerateHTML tests HTML report generation
func TestGenerateHTML(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add a finding
	findingNode := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":       "Test Finding",
			"severity":    "high",
			"category":    "xss",
			"description": "Test description",
			"status":       "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	graphClient.Nodes = []*core.Node{findingNode}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "html",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Generate HTML
	htmlData, err := agent.generateHTML(report)
	if err != nil {
		t.Fatalf("Failed to generate HTML: %v", err)
	}
	
	if len(htmlData) == 0 {
		t.Error("HTML data should not be empty")
	}
	
	// Check for expected content
	htmlStr := string(htmlData)
	if !strings.Contains(htmlStr, "<!DOCTYPE html>") {
		t.Error("HTML should contain DOCTYPE")
	}
	
	if !strings.Contains(htmlStr, "Test Finding") {
		t.Error("HTML should contain finding title")
	}
	
	if !strings.Contains(htmlStr, "severity-high") {
		t.Error("HTML should contain severity class")
	}
}

// TestCalculateStatistics tests statistics calculation
func TestCalculateStatistics(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different severities and statuses
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Critical",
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
			"title":    "High",
			"severity": "high",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Medium",
			"severity": "medium",
			"status":   "unconfirmed",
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
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Calculate statistics
	stats := agent.calculateStatistics(agent.findings)
	
	if stats.TotalFindings != 4 {
		t.Errorf("Expected 4 total findings, got %d", stats.TotalFindings)
	}
	
	if stats.CriticalFindings != 1 {
		t.Errorf("Expected 1 critical finding, got %d", stats.CriticalFindings)
	}
	
	if stats.HighFindings != 1 {
		t.Errorf("Expected 1 high finding, got %d", stats.HighFindings)
	}
	
	if stats.MediumFindings != 1 {
		t.Errorf("Expected 1 medium finding, got %d", stats.MediumFindings)
	}
	
	if stats.LowFindings != 1 {
		t.Errorf("Expected 1 low finding, got %d", stats.LowFindings)
	}
	
	if stats.ConfirmedFindings != 2 {
		t.Errorf("Expected 2 confirmed findings, got %d", stats.ConfirmedFindings)
	}
	
	if stats.UnconfirmedFindings != 1 {
		t.Errorf("Expected 1 unconfirmed finding, got %d", stats.UnconfirmedFindings)
	}
	
	if stats.FalsePositives != 1 {
		t.Errorf("Expected 1 false positive, got %d", stats.FalsePositives)
	}
}

// TestGenerateExecutiveSummary tests executive summary generation
func TestGenerateExecutiveSummary(t *testing.T) {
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
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if report.ExecutiveSummary == "" {
		t.Error("Executive summary should not be empty")
	}
	
	// Check that it contains expected content
	if !strings.Contains(report.ExecutiveSummary, "2 vulnerabilities") {
		t.Error("Executive summary should mention number of vulnerabilities")
	}
	
	if !strings.Contains(report.ExecutiveSummary, "Critical") {
		t.Error("Executive summary should mention critical severity")
	}
	
	if !strings.Contains(report.ExecutiveSummary, "High") {
		t.Error("Executive summary should mention high severity")
	}
}

// TestGenerateRecommendations tests recommendations generation
func TestGenerateRecommendations(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different categories
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "SQL Injection",
			"severity": "critical",
			"category": "sql_injection",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "XSS",
			"severity": "high",
			"category": "xss",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	if len(report.Recommendations) == 0 {
		t.Error("Recommendations should not be empty")
	}
	
	// Check that recommendations contain expected content
	foundInjection := false
	for _, rec := range report.Recommendations {
		if strings.Contains(rec, "injection") || strings.Contains(rec, "Sanitize") {
			foundInjection = true
			break
		}
	}
	
	if !foundInjection {
		t.Error("Recommendations should contain injection-related advice")
	}
}

// TestApplyFilters tests filter application
func TestApplyFilters(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings with different severities
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Critical",
			"severity": "critical",
			"category": "sql_injection",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode2 := &core.Node{
		ID:   "finding-2",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "High",
			"severity": "high",
			"category": "xss",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Test severity filter
	filtered := agent.applyFilters(agent.findings, map[string]interface{}{
		"severity": "critical",
	})
	
	if len(filtered) != 1 {
		t.Errorf("Expected 1 finding with critical severity, got %d", len(filtered))
	}
	
	// Test category filter
	filtered = agent.applyFilters(agent.findings, map[string]interface{}{
		"category": "xss",
	})
	
	if len(filtered) != 1 {
		t.Errorf("Expected 1 finding with xss category, got %d", len(filtered))
	}
	
	// Test status filter
	filtered = agent.applyFilters(agent.findings, map[string]interface{}{
		"status": "confirmed",
	})
	
	if len(filtered) != 2 {
		t.Errorf("Expected 2 findings with confirmed status, got %d", len(filtered))
	}
	
	// Test empty filter
	filtered = agent.applyFilters(agent.findings, map[string]interface{}{})
	
	if len(filtered) != 2 {
		t.Errorf("Expected 2 findings with empty filter, got %d", len(filtered))
	}
}

// TestListReports tests listing reports
func TestListReports(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Generate a report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	_, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// List reports
	reports, err := agent.ListReports(ctx)
	if err != nil {
		t.Fatalf("Failed to list reports: %v", err)
	}
	
	if len(reports) != 1 {
		t.Errorf("Expected 1 report, got %d", len(reports))
	}
}

// TestGetReport tests getting a specific report
func TestGetReport(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Generate a report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Get the report
	retrieved, err := agent.GetReport(ctx, report.ID)
	if err != nil {
		t.Fatalf("Failed to get report: %v", err)
	}
	
	if retrieved.ID != report.ID {
		t.Errorf("Expected report ID %s, got %s", report.ID, retrieved.ID)
	}
	
	// Try to get non-existent report
	_, err = agent.GetReport(ctx, "non-existent")
	if err == nil {
		t.Error("Expected error for non-existent report")
	}
}

// TestDeleteReport tests deleting a report
func TestDeleteReport(t *testing.T) {
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Generate a report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Verify report exists
	reports, _ := agent.ListReports(ctx)
	if len(reports) != 1 {
		t.Error("Report should exist")
	}
	
	// Delete the report
	err = agent.DeleteReport(ctx, report.ID)
	if err != nil {
		t.Fatalf("Failed to delete report: %v", err)
	}
	
	// Verify report is deleted
	reports, _ = agent.ListReports(ctx)
	if len(reports) != 0 {
		t.Error("Report should be deleted")
	}
	
	// Try to delete non-existent report
	err = agent.DeleteReport(ctx, "non-existent")
	if err == nil {
		t.Error("Expected error for non-existent report")
	}
}

// TestSeverityWeight tests severity weight function
func TestSeverityWeight(t *testing.T) {
	// This is a helper function, but we can test it indirectly
	// through the sorting in GenerateReport
	graphClient := &MockGraphClient{}
	llmClient := &MockLLMClient{}
	
	// Add findings in reverse order
	findingNode1 := &core.Node{
		ID:   "finding-1",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Low Issue",
			"severity": "low",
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
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	findingNode3 := &core.Node{
		ID:   "finding-3",
		Type: "finding",
		Data: map[string]interface{}{
			"title":    "Critical Issue",
			"severity": "critical",
			"status":   "confirmed",
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	
	graphClient.Nodes = []*core.Node{findingNode1, findingNode2, findingNode3}
	
	agent := NewAgent(graphClient, llmClient, &Config{OutputDir: "/tmp/test-reports"})
	ctx := context.Background()
	
	// Update state
	agent.UpdateState(ctx)
	
	// Generate report
	req := &ReportRequest{
		ID:         "req-1",
		Format:     "json",
		OperatorID: "operator-1",
		RequestedAt: time.Now(),
	}
	
	report, err := agent.GenerateReport(ctx, req)
	if err != nil {
		t.Fatalf("Failed to generate report: %v", err)
	}
	
	// Check that findings are sorted by severity (critical first)
	if len(report.Findings) != 3 {
		t.Fatalf("Expected 3 findings, got %d", len(report.Findings))
	}
	
	if report.Findings[0].Severity != "critical" {
		t.Errorf("Expected first finding to be critical, got %s", report.Findings[0].Severity)
	}
	
	if report.Findings[1].Severity != "high" {
		t.Errorf("Expected second finding to be high, got %s", report.Findings[1].Severity)
	}
	
	if report.Findings[2].Severity != "low" {
		t.Errorf("Expected third finding to be low, got %s", report.Findings[2].Severity)
	}
}

// TestGenerateReportsForCompletedGoals covers the autoreporter: a completed
// goal with findings gets exactly one report, and a second pass does not
// create a duplicate.
func TestGenerateReportsForCompletedGoals(t *testing.T) {
	graph := &MockGraphClient{Nodes: []*core.Node{
		{ID: "goal-1", Type: "goal", Data: map[string]interface{}{
			"title": "Scan the ODROID", "status": "completed",
		}},
		{ID: "f1", Type: "finding", Data: map[string]interface{}{
			"title": "Open port 22/tcp (ssh)", "severity": "info",
			"category": "open-port", "goal_id": "goal-1", "status": "open",
			"discovered_at": time.Now().Format(time.RFC3339),
		}},
		{ID: "f2", Type: "finding", Data: map[string]interface{}{
			"title": "Vulnerability: http-vuln", "severity": "high",
			"category": "vulnerability", "goal_id": "goal-1", "status": "open",
			"cve_ids": []string{"CVE-2017-5638"},
			"discovered_at": time.Now().Format(time.RFC3339),
		}},
	}}
	agent := NewAgent(graph, &MockLLMClient{}, &Config{OutputDir: t.TempDir()})

	agent.generateReportsForCompletedGoals(context.Background())

	count := func() int {
		n := 0
		for _, nd := range graph.Nodes {
			if nd.Type == "report" && nd.Data["goal_id"] == "goal-1" {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("expected 1 report after first pass, got %d", count())
	}

	// Second pass must not duplicate.
	agent.generateReportsForCompletedGoals(context.Background())
	if count() != 1 {
		t.Fatalf("expected still 1 report after second pass, got %d", count())
	}

	// The report must carry the findings it compiled.
	var report *core.Node
	for _, nd := range graph.Nodes {
		if nd.Type == "report" {
			report = nd
		}
	}
	if report == nil {
		t.Fatal("no report node stored")
	}
	if tf := report.Data["total_findings"]; tf != 2 {
		t.Fatalf("report total_findings = %v, want 2", tf)
	}
}
