// Package reporter implements the Reporter Agent for Cozen
// The Reporter Agent compiles vulnerability findings into comprehensive reports
package reporter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Reporter Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config     *Config
	mu         sync.RWMutex
	findings    []*core.Finding
	goals       []*core.Goal
	intents     []*core.Intent
	tasks       []*core.Task
	reports     []*Report
	reportInterval time.Duration
	stopListen core.StopSignal
}

// Config holds configuration for the Reporter Agent
type Config struct {
	// Output directory for reports
	OutputDir string
	// Report formats to generate
	Formats []string
	// Template directory for custom templates
	TemplateDir string
	// LLM configuration for report summarization
	LLMConfig LLMConfig
	// ReportInterval is how often to compile reports for finished goals
	ReportInterval time.Duration
}

// LLMConfig holds LLM-specific configuration for the Reporter Agent
type LLMConfig struct {
	Enabled        bool
	Model          string
	Provider       string
	MaxTokens      int
	Temperature    float64
	SystemPrompt   string
	UserPrompt     string
}

// Report represents a compiled vulnerability report
type Report struct {
	ID             string                 `json:"id"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description,omitempty"`
	GeneratedAt    time.Time              `json:"generated_at"`
	GeneratedBy    string                 `json:"generated_by"`
	GoalID         string                 `json:"goal_id,omitempty"`
	OperatorID     string                 `json:"operator_id"`
	StartTime      time.Time              `json:"start_time"`
	EndTime        time.Time              `json:"end_time"`
	Duration       time.Duration          `json:"duration"`
	Findings       []*FindingSummary      `json:"findings"`
	Statistics     ReportStatistics       `json:"statistics"`
	Recommendations []string               `json:"recommendations,omitempty"`
	ExecutiveSummary string               `json:"executive_summary,omitempty"`
	Metadata       map[string]interface{} `json:"metadata,omitempty"`
}

// FindingSummary represents a finding in a report
type FindingSummary struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Severity       string    `json:"severity"`
	Category       string    `json:"category,omitempty"`
	Description    string    `json:"description,omitempty"`
	Recommendation string    `json:"recommendation,omitempty"`
	AffectedAssets []string  `json:"affected_assets,omitempty"`
	CVEIDs         []string  `json:"cve_ids,omitempty"`
	ProofOfConcept string    `json:"proof_of_concept,omitempty"`
	Status         string    `json:"status"`
	DiscoveredAt   time.Time `json:"discovered_at"`
	Priority       int       `json:"priority,omitempty"`
}

// ReportStatistics represents statistics for a report
type ReportStatistics struct {
	TotalFindings     int    `json:"total_findings"`
	CriticalFindings  int    `json:"critical_findings"`
	HighFindings       int    `json:"high_findings"`
	MediumFindings     int    `json:"medium_findings"`
	LowFindings        int    `json:"low_findings"`
	InfoFindings       int    `json:"info_findings"`
	ConfirmedFindings  int    `json:"confirmed_findings"`
	UnconfirmedFindings int `json:"unconfirmed_findings"`
	FalsePositives     int    `json:"false_positives"`
	TotalIntents       int    `json:"total_intents"`
	CompletedIntents   int    `json:"completed_intents"`
	TotalTasks         int    `json:"total_tasks"`
	CompletedTasks     int    `json:"completed_tasks"`
}

// ReportFormat represents a report in a specific format
type ReportFormat struct {
	Format string `json:"format"`
	Data   []byte `json:"data"`
	Path   string `json:"path,omitempty"`
}

// ReportRequest represents a request to generate a report
type ReportRequest struct {
	ID          string                 `json:"id"`
	GoalID      string                 `json:"goal_id,omitempty"`
	Format      string                 `json:"format"`
	Filters     map[string]interface{} `json:"filters,omitempty"`
	Template    string                 `json:"template,omitempty"`
	OperatorID  string                 `json:"operator_id"`
	RequestedAt time.Time              `json:"requested_at"`
}

// NewAgent creates a new Reporter Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}
	
	// Apply defaults for zero/empty values
	if config.OutputDir == "" {
		config.OutputDir = "/tmp/cozen-reports"
	}
	if config.Formats == nil || len(config.Formats) == 0 {
		config.Formats = []string{"json", "html"}
	}
	if config.TemplateDir == "" {
		config.TemplateDir = "templates"
	}
	if config.ReportInterval <= 0 {
		config.ReportInterval = 10 * time.Second
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypeReporter, graphClient, llmClient, map[string]interface{}{
			"output_dir":    config.OutputDir,
			"formats":        config.Formats,
			"template_dir":   config.TemplateDir,
		}),
		config:         config,
		reportInterval: config.ReportInterval,
		findings: make([]*core.Finding, 0),
		goals:    make([]*core.Goal, 0),
		intents:  make([]*core.Intent, 0),
		tasks:    make([]*core.Task, 0),
		reports:  make([]*Report, 0),
	}

	// Ensure output directory exists
	if err := os.MkdirAll(config.OutputDir, 0755); err != nil {
		logrus.WithError(err).Warn("Failed to create output directory")
	}

	return agent
}

// Start starts the Reporter Agent's main processing loop
func (a *Agent) Start(ctx context.Context) error {
	a.SetStatus(core.AgentStatusRunning)
	a.Logger.Info("Reporter Agent started")

	// Start listening for new findings
	// Arm gives each run a fresh stop channel, so a stopped agent
	// can be started again. The old code reused a closed channel.
	stopChan := a.stopListen.Arm()

	go a.listenForFindings(ctx, stopChan)

	// Call parent Start to handle incoming messages
	return a.BaseAgent.Start(ctx)
}

// listenForFindings periodically compiles reports for goals that have
// finished since the last pass. The old version blocked forever and did
// nothing, so no report was ever produced.
func (a *Agent) listenForFindings(ctx context.Context, stopChan <-chan struct{}) {
	ticker := time.NewTicker(a.reportInterval)
	defer ticker.Stop()

	// Do one pass promptly rather than waiting a full interval.
	a.generateReportsForCompletedGoals(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-stopChan:
			return
		case <-ticker.C:
			a.generateReportsForCompletedGoals(ctx)
		}
	}
}

// Stop stops the Reporter Agent
func (a *Agent) Stop(ctx context.Context) error {
	// Fire is safe to call twice; close() panicked and killed the
	// whole process.
	a.stopListen.Fire()
	return a.BaseAgent.Stop(ctx)
}

// UpdateState updates the agent's state with new information from the graph
func (a *Agent) UpdateState(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Load findings
	findings, err := a.loadFindings(ctx)
	if err != nil {
		return fmt.Errorf("failed to load findings: %w", err)
	}
	a.findings = findings

	// Load goals
	goals, err := a.loadGoals(ctx)
	if err != nil {
		return fmt.Errorf("failed to load goals: %w", err)
	}
	a.goals = goals

	// Load intents
	intents, err := a.loadIntents(ctx)
	if err != nil {
		return fmt.Errorf("failed to load intents: %w", err)
	}
	a.intents = intents

	// Load tasks
	tasks, err := a.loadTasks(ctx)
	if err != nil {
		return fmt.Errorf("failed to load tasks: %w", err)
	}
	a.tasks = tasks

	a.Logger.Debug("Updated Reporter Agent state")

	return nil
}

// loadFindings loads findings from the graph
func (a *Agent) loadFindings(ctx context.Context) ([]*core.Finding, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "finding",
	}, 1000, 0)
	if err != nil {
		return nil, err
	}

	findings := make([]*core.Finding, 0, len(nodes))
	for _, node := range nodes {
		finding := &core.Finding{
			ID:             node.ID,
			Title:          extractString(node.Data, "title"),
			Severity:       extractString(node.Data, "severity"),
			Status:         extractString(node.Data, "status"),
			Category:       extractString(node.Data, "category"),
			Description:    extractString(node.Data, "description"),
			Recommendation: extractString(node.Data, "recommendation"),
			AffectedAssets: extractStringSlice(node.Data, "affected_assets"),
			CVEIDs:         extractStringSlice(node.Data, "cve_ids"),
			ProofOfConcept: extractString(node.Data, "proof_of_concept"),
			GoalID:         extractString(node.Data, "goal_id"),
			DiscoveredBy:   extractString(node.Data, "discovered_by"),
			DiscoveredAt:   extractTime(node.Data, "discovered_at"),
			VerifiedAt:     extractTimePtr(node.Data, "verified_at"),
			CreatedAt:      node.CreatedAt,
			UpdatedAt:      node.UpdatedAt,
		}

		// Extract metadata
		if metadata, ok := node.Data["metadata"].(map[string]interface{}); ok {
			finding.Metadata = metadata
		}

		findings = append(findings, finding)
	}

	return findings, nil
}

// loadGoals loads goals from the graph
func (a *Agent) loadGoals(ctx context.Context) ([]*core.Goal, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "goal",
	}, 100, 0)
	if err != nil {
		return nil, err
	}

	goals := make([]*core.Goal, 0, len(nodes))
	for _, node := range nodes {
		goal := &core.Goal{
			ID:           node.ID,
			OperatorID:    extractString(node.Data, "operator_id"),
			Title:        extractString(node.Data, "title"),
			Description:   extractString(node.Data, "description"),
			Status:       extractString(node.Data, "status"),
			CreatedAt:    node.CreatedAt,
			UpdatedAt:    node.UpdatedAt,
			CompletedAt:  extractTimePtr(node.Data, "completed_at"),
		}

		// Extract scope boundaries
		if scope, ok := node.Data["scope_boundaries"].(map[string]interface{}); ok {
			goal.ScopeBoundaries = scope
		}

		// Extract rules
		if rules, ok := node.Data["rules"].(map[string]interface{}); ok {
			goal.Rules = rules
		}

		goals = append(goals, goal)
	}

	return goals, nil
}

// loadIntents loads intents from the graph
func (a *Agent) loadIntents(ctx context.Context) ([]*core.Intent, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "intent",
	}, 1000, 0)
	if err != nil {
		return nil, err
	}

	intents := make([]*core.Intent, 0, len(nodes))
	for _, node := range nodes {
		intent := &core.Intent{
			ID:           node.ID,
			GoalID:       extractString(node.Data, "goal_id"),
			Title:        extractString(node.Data, "title"),
			Description:  extractString(node.Data, "description"),
			Priority:     extractInt(node.Data, "priority"),
			Status:       extractString(node.Data, "status"),
			AssignedWorker: extractString(node.Data, "assigned_worker"),
			Parameters:   extractMap(node.Data, "parameters"),
			CreatedAt:    node.CreatedAt,
			UpdatedAt:    node.UpdatedAt,
		}

		intents = append(intents, intent)
	}

	return intents, nil
}

// loadTasks loads tasks from the graph
func (a *Agent) loadTasks(ctx context.Context) ([]*core.Task, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "task",
	}, 1000, 0)
	if err != nil {
		return nil, err
	}

	tasks := make([]*core.Task, 0, len(nodes))
	for _, node := range nodes {
		task := &core.Task{
			ID:        node.ID,
			IntentID:  extractString(node.Data, "intent_id"),
			AgentID:   extractString(node.Data, "agent_id"),
			Type:      extractString(node.Data, "type"),
			Priority:  extractInt(node.Data, "priority"),
			Status:    extractString(node.Data, "status"),
			Payload:   extractMap(node.Data, "payload"),
			Result:    extractMap(node.Data, "result"),
			Errors:    extractStringSlice(node.Data, "errors"),
			StartedAt: extractTimePtr(node.Data, "started_at"),
			CompletedAt: extractTimePtr(node.Data, "completed_at"),
			CreatedAt: node.CreatedAt,
			UpdatedAt: node.UpdatedAt,
		}

		tasks = append(tasks, task)
	}

	return tasks, nil
}

// GenerateReport generates a comprehensive vulnerability report
func (a *Agent) GenerateReport(ctx context.Context, req *ReportRequest) (*Report, error) {
	// Update state to get latest data (this acquires a write lock)
	if err := a.UpdateState(ctx); err != nil {
		return nil, fmt.Errorf("failed to update state: %w", err)
	}

	// Now acquire read lock to access the data
	a.mu.RLock()
	defer a.mu.RUnlock()

	// Determine which findings to include
	var findings []*core.Finding
	if req.GoalID != "" {
		// Filter findings by goal
		for _, f := range a.findings {
			if f.GoalID == req.GoalID {
				findings = append(findings, f)
			}
		}
	} else {
		findings = a.findings
	}

	// Apply filters
	findings = a.applyFilters(findings, req.Filters)

	// Sort findings by severity
	sort.Slice(findings, func(i, j int) bool {
		return severityWeight(findings[i].Severity) > severityWeight(findings[j].Severity)
	})

	// Create report
	report := &Report{
		ID:           uuid.New().String(),
		Title:        fmt.Sprintf("Penetration Testing Report - %s", time.Now().Format("2006-01-02")),
		Description:  "Comprehensive vulnerability assessment report",
		GeneratedAt:  time.Now(),
		GeneratedBy:  string(core.AgentTypeReporter),
		GoalID:       req.GoalID,
		OperatorID:   req.OperatorID,
		StartTime:    a.getStartTime(),
		EndTime:      time.Now(),
		Duration:     time.Now().Sub(a.getStartTime()),
		Findings:     make([]*FindingSummary, 0, len(findings)),
		Statistics:   a.calculateStatistics(findings),
		Metadata:     make(map[string]interface{}),
	}

	// Convert findings to summaries
	for _, f := range findings {
		summary := &FindingSummary{
			ID:             f.ID,
			Title:          f.Title,
			Severity:       f.Severity,
			Category:       f.Category,
			Description:    f.Description,
			Recommendation: f.Recommendation,
			AffectedAssets: f.AffectedAssets,
			CVEIDs:         f.CVEIDs,
			ProofOfConcept: f.ProofOfConcept,
			Status:         f.Status,
			DiscoveredAt:   f.DiscoveredAt,
		}
		report.Findings = append(report.Findings, summary)
	}

	// Generate executive summary
	report.ExecutiveSummary = a.generateExecutiveSummary(report)

	// Generate recommendations
	report.Recommendations = a.generateRecommendations(report)

	// Store report
	a.reports = append(a.reports, report)

	// Store report in graph. This must not be swallowed: if the report is
	// not persisted, the dedup check can never see it and the reporter will
	// recompile the same goal every cycle (which is exactly what a missing
	// 'report' enum value once caused).
	if err := a.storeReport(ctx, report); err != nil {
		return nil, fmt.Errorf("failed to store report: %w", err)
	}

	// Generate requested formats
	if req.Format != "" {
		if err := a.GenerateReportFormats(ctx, report, []string{req.Format}); err != nil {
			a.Logger.WithError(err).Warn("Failed to generate report format")
		}
	} else {
		// Generate all configured formats
		if err := a.GenerateReportFormats(ctx, report, a.config.Formats); err != nil {
			a.Logger.WithError(err).Warn("Failed to generate report formats")
		}
	}

	a.Logger.WithFields(logrus.Fields{
		"report_id":   report.ID,
		"goal_id":     req.GoalID,
		"findings":    len(report.Findings),
		"format":      req.Format,
	}).Info("Report generated")

	return report, nil
}

// GenerateReportFormats generates report in multiple formats
func (a *Agent) GenerateReportFormats(ctx context.Context, report *Report, formats []string) error {
	for _, format := range formats {
		var data []byte
		var err error

		switch format {
		case "json":
			data, err = a.generateJSON(report)
		case "html":
			data, err = a.generateHTML(report)
		case "markdown":
			data, err = a.generateMarkdown(report)
		case "csv":
			data, err = a.generateCSV(report)
		default:
			continue
		}

		if err != nil {
			return fmt.Errorf("failed to generate %s format: %w", format, err)
		}

		// Save to file
		filename := fmt.Sprintf("report_%s_%s.%s", report.ID[:8], time.Now().Format("20060102_150405"), format)
		filepath := filepath.Join(a.config.OutputDir, filename)

		if err := os.WriteFile(filepath, data, 0644); err != nil {
			return fmt.Errorf("failed to write %s report: %w", format, err)
		}

		a.Logger.WithField("file", filepath).Info("Report saved")
	}

	return nil
}

// generateJSON generates a JSON report
func (a *Agent) generateJSON(report *Report) ([]byte, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal report to JSON: %w", err)
	}
	return data, nil
}

// generateHTML generates an HTML report
func (a *Agent) generateHTML(report *Report) ([]byte, error) {
	const htmlTemplate = `<!DOCTYPE html>
<html>
<head>
    <title>{{.Title}}</title>
    <style>
        body { font-family: Arial, sans-serif; margin: 20px; }
        h1 { color: #333; }
        .summary { background: #f5f5f5; padding: 15px; margin: 20px 0; border-radius: 5px; }
        .finding { margin: 20px 0; padding: 15px; border-left: 4px solid #ccc; }
        .finding.critical { border-left-color: #d32f2f; background: #ffebee; }
        .finding.high { border-left-color: #f57c00; background: #fff3e0; }
        .finding.medium { border-left-color: #fbc02d; background: #fff9c4; }
        .finding.low { border-left-color: #388e3c; background: #e8f5e9; }
        .finding.info { border-left-color: #1976d2; background: #e3f2fd; }
        .severity-badge { padding: 3px 8px; border-radius: 3px; color: white; font-size: 12px; }
        .severity-critical { background: #d32f2f; }
        .severity-high { background: #f57c00; }
        .severity-medium { background: #fbc02d; color: #333; }
        .severity-low { background: #388e3c; }
        .severity-info { background: #1976d2; }
        table { width: 100%; border-collapse: collapse; margin: 10px 0; }
        th, td { padding: 8px; text-align: left; border-bottom: 1px solid #ddd; }
        th { background: #f5f5f5; }
    </style>
</head>
<body>
    <h1>{{.Title}}</h1>
    <p><strong>Generated:</strong> {{.GeneratedAt.Format "2006-01-02 15:04:05"}}<br/>
    <strong>Duration:</strong> {{.Duration}}<br/>
    <strong>Operator:</strong> {{.OperatorID}}</p>

    <div class="summary">
        <h2>Executive Summary</h2>
        <p>{{.ExecutiveSummary}}</p>
        
        <h3>Statistics</h3>
        <table>
            <tr><th>Total Findings</th><td>{{.Statistics.TotalFindings}}</td></tr>
            <tr><th>Critical</th><td>{{.Statistics.CriticalFindings}}</td></tr>
            <tr><th>High</th><td>{{.Statistics.HighFindings}}</td></tr>
            <tr><th>Medium</th><td>{{.Statistics.MediumFindings}}</td></tr>
            <tr><th>Low</th><td>{{.Statistics.LowFindings}}</td></tr>
            <tr><th>Info</th><td>{{.Statistics.InfoFindings}}</td></tr>
        </table>
    </div>

    <h2>Findings</h2>
    {{range .Findings}}
    <div class="finding {{.Severity}}">
        <h3>
            <span class="severity-badge severity-{{.Severity}}">{{.Severity | upper}}</span>
            {{.Title}}
        </h3>
        <p><strong>Category:</strong> {{.Category}}<br/>
        <strong>Assets:</strong> {{join .AffectedAssets ", "}}<br/>
        <strong>CVE IDs:</strong> {{join .CVEIDs ", "}}</p>
        <p>{{.Description}}</p>
        {{if .Recommendation}}
        <p><strong>Recommendation:</strong> {{.Recommendation}}</p>
        {{end}}
        {{if .ProofOfConcept}}
        <p><strong>Proof of Concept:</strong><pre>{{.ProofOfConcept}}</pre></p>
        {{end}}
    </div>
    {{end}}

    {{if .Recommendations}}
    <div class="summary">
        <h2>Recommendations</h2>
        <ul>
        {{range .Recommendations}}
            <li>{{.}}</li>
        {{end}}
        </ul>
    </div>
    {{end}}
</body>
</html>`

	tmpl, err := template.New("report").Funcs(template.FuncMap{
		"upper": strings.ToUpper,
		"join": func(s []string, sep string) string {
			return strings.Join(s, sep)
		},
	}).Parse(htmlTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, report); err != nil {
		return nil, fmt.Errorf("failed to execute HTML template: %w", err)
	}

	return buf.Bytes(), nil
}

// generateMarkdown generates a Markdown report
func (a *Agent) generateMarkdown(report *Report) ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteString(fmt.Sprintf("# %s\n\n", report.Title))
	buf.WriteString(fmt.Sprintf("**Generated:** %s\n", report.GeneratedAt.Format("2006-01-02 15:04:05")))
	buf.WriteString(fmt.Sprintf("**Duration:** %s\n", report.Duration))
	buf.WriteString(fmt.Sprintf("**Operator:** %s\n\n", report.OperatorID))

	buf.WriteString("## Executive Summary\n\n")
	buf.WriteString(fmt.Sprintf("%s\n\n", report.ExecutiveSummary))

	buf.WriteString("## Statistics\n\n")
	buf.WriteString(fmt.Sprintf("- Total Findings: %d\n", report.Statistics.TotalFindings))
	buf.WriteString(fmt.Sprintf("- Critical: %d\n", report.Statistics.CriticalFindings))
	buf.WriteString(fmt.Sprintf("- High: %d\n", report.Statistics.HighFindings))
	buf.WriteString(fmt.Sprintf("- Medium: %d\n", report.Statistics.MediumFindings))
	buf.WriteString(fmt.Sprintf("- Low: %d\n", report.Statistics.LowFindings))
	buf.WriteString(fmt.Sprintf("- Info: %d\n\n", report.Statistics.InfoFindings))

	buf.WriteString("## Findings\n\n")
	for _, f := range report.Findings {
		buf.WriteString(fmt.Sprintf("### [%s] %s\n", strings.ToUpper(f.Severity), f.Title))
		buf.WriteString(fmt.Sprintf("**Category:** %s\n", f.Category))
		buf.WriteString(fmt.Sprintf("**Assets:** %s\n", strings.Join(f.AffectedAssets, ", ")))
		if len(f.CVEIDs) > 0 {
			buf.WriteString(fmt.Sprintf("**CVE IDs:** %s\n", strings.Join(f.CVEIDs, ", ")))
		}
		buf.WriteString(fmt.Sprintf("**Description:** %s\n", f.Description))
		if f.Recommendation != "" {
			buf.WriteString(fmt.Sprintf("**Recommendation:** %s\n", f.Recommendation))
		}
		if f.ProofOfConcept != "" {
			buf.WriteString(fmt.Sprintf("**Proof of Concept:**\n```\n%s\n```\n", f.ProofOfConcept))
		}
		buf.WriteString("\n")
	}

	if len(report.Recommendations) > 0 {
		buf.WriteString("## Recommendations\n\n")
		for i, rec := range report.Recommendations {
			buf.WriteString(fmt.Sprintf("%d. %s\n", i+1, rec))
		}
		buf.WriteString("\n")
	}

	return buf.Bytes(), nil
}

// generateCSV generates a CSV report
func (a *Agent) generateCSV(report *Report) ([]byte, error) {
	var buf bytes.Buffer

	// Header
	buf.WriteString("ID,Title,Severity,Category,Description,Affected Assets,CVE IDs,Status,Discovered At\n")

	// Data rows
	for _, f := range report.Findings {
		assets := strings.Join(f.AffectedAssets, ";")
		cves := strings.Join(f.CVEIDs, ";")
		buf.WriteString(fmt.Sprintf("%s,\"%s\",%s,%s,\"%s\",\"%s\",\"%s\",%s,\"%s\"\n",
			f.ID,
			strings.ReplaceAll(f.Title, "\"", "\"\""),
			f.Severity,
			f.Category,
			strings.ReplaceAll(f.Description, "\"", "\"\""),
			assets,
			cves,
			f.Status,
			f.DiscoveredAt.Format("2006-01-02 15:04:05"),
		))
	}

	return buf.Bytes(), nil
}

// generateExecutiveSummary generates an executive summary for the report
func (a *Agent) generateExecutiveSummary(report *Report) string {
	var summary strings.Builder

	stats := report.Statistics
	total := stats.TotalFindings

	summary.WriteString("This penetration testing report summarizes the findings from the authorized security assessment. ")

	if total == 0 {
		summary.WriteString("No vulnerabilities were discovered during the assessment.")
		return summary.String()
	}

	summary.WriteString(fmt.Sprintf("A total of %d vulnerabilities were discovered, categorized as follows: ", total))

	if stats.CriticalFindings > 0 {
		summary.WriteString(fmt.Sprintf("%d Critical, ", stats.CriticalFindings))
	}
	if stats.HighFindings > 0 {
		summary.WriteString(fmt.Sprintf("%d High, ", stats.HighFindings))
	}
	if stats.MediumFindings > 0 {
		summary.WriteString(fmt.Sprintf("%d Medium, ", stats.MediumFindings))
	}
	if stats.LowFindings > 0 {
		summary.WriteString(fmt.Sprintf("%d Low, ", stats.LowFindings))
	}
	if stats.InfoFindings > 0 {
		summary.WriteString(fmt.Sprintf("and %d Informational ", stats.InfoFindings))
	}

	summary.WriteString("issues. Immediate attention is recommended for Critical and High severity findings.")

	if stats.CompletedIntents > 0 {
		summary.WriteString(fmt.Sprintf(" The assessment completed %d out of %d intents.",
			stats.CompletedIntents, stats.TotalIntents))
	}

	return summary.String()
}

// generateRecommendations generates recommendations for the report
func (a *Agent) generateRecommendations(report *Report) []string {
	var recommendations []string

	// Group findings by category
	categoryFindings := make(map[string][]*FindingSummary)
	for _, f := range report.Findings {
		category := f.Category
		if category == "" {
			category = "General"
		}
		categoryFindings[category] = append(categoryFindings[category], f)
	}

	// Generate recommendations for each category
	for category, findings := range categoryFindings {
		if len(findings) == 0 {
			continue
		}

		// Count by severity
		severityCounts := make(map[string]int)
		for _, f := range findings {
			severityCounts[f.Severity]++
		}

		// Generate recommendation based on findings
		var rec string
		if category == "authentication" || category == "authorization" {
			rec = fmt.Sprintf("Review and strengthen authentication and authorization mechanisms. %d findings in this category.", len(findings))
		} else if category == "information_disclosure" {
			rec = fmt.Sprintf("Implement proper access controls and encryption to prevent information disclosure. %d findings in this category.", len(findings))
		} else if category == "sql_injection" || category == "xss" || category == "command_injection" {
			rec = fmt.Sprintf("Sanitize all user inputs and implement output encoding. %d injection vulnerabilities found.", len(findings))
		} else if category == "misconfiguration" {
			rec = fmt.Sprintf("Review and harden server configurations. %d misconfigurations found.", len(findings))
		} else if category == "outdated_software" {
			rec = fmt.Sprintf("Update all software to the latest secure versions. %d outdated components found.", len(findings))
		} else {
			rec = fmt.Sprintf("Address %d findings in the %s category.", len(findings), category)
		}

		// Add severity context
		if severityCounts["critical"] > 0 {
			rec += fmt.Sprintf(" (%d Critical)", severityCounts["critical"])
		}
		if severityCounts["high"] > 0 {
			rec += fmt.Sprintf(" (%d High)", severityCounts["high"])
		}

		recommendations = append(recommendations, rec)
	}

	// Add general recommendations
	if report.Statistics.TotalFindings > 10 {
		recommendations = append(recommendations, "Implement a vulnerability management program to systematically address findings.")
	}

	if report.Statistics.CriticalFindings > 0 {
		recommendations = append(recommendations, "Critical findings should be patched or mitigated immediately.")
	}

	if report.Statistics.HighFindings > 0 {
		recommendations = append(recommendations, "High severity findings should be addressed within 30 days.")
	}

	return recommendations
}

// calculateStatistics calculates statistics for the report
func (a *Agent) calculateStatistics(findings []*core.Finding) ReportStatistics {
	stats := ReportStatistics{}

	for _, f := range findings {
		stats.TotalFindings++

		switch f.Severity {
		case "critical":
			stats.CriticalFindings++
		case "high":
			stats.HighFindings++
		case "medium":
			stats.MediumFindings++
		case "low":
			stats.LowFindings++
		default:
			stats.InfoFindings++
		}

		switch f.Status {
		case "confirmed":
			stats.ConfirmedFindings++
		case "unconfirmed":
			stats.UnconfirmedFindings++
		case "false_positive":
			stats.FalsePositives++
		}
	}

	// Count intents
	for _, i := range a.intents {
		stats.TotalIntents++
		if i.Status == "completed" {
			stats.CompletedIntents++
		}
	}

	// Count tasks
	for _, t := range a.tasks {
		stats.TotalTasks++
		if t.Status == "completed" {
			stats.CompletedTasks++
		}
	}

	return stats
}

// applyFilters applies filters to findings
func (a *Agent) applyFilters(findings []*core.Finding, filters map[string]interface{}) []*core.Finding {
	if len(filters) == 0 {
		return findings
	}

	var result []*core.Finding
	for _, f := range findings {
		include := true

		// Filter by severity
		if severity, ok := filters["severity"].(string); ok {
			if f.Severity != severity {
				include = false
			}
		}

		// Filter by category
		if category, ok := filters["category"].(string); ok {
			if f.Category != category {
				include = false
			}
		}

		// Filter by status
		if status, ok := filters["status"].(string); ok {
			if f.Status != status {
				include = false
			}
		}

		// Filter by asset
		if asset, ok := filters["asset"].(string); ok {
			found := false
			for _, a := range f.AffectedAssets {
				if a == asset {
					found = true
					break
				}
			}
			if !found {
				include = false
			}
		}

		if include {
			result = append(result, f)
		}
	}

	return result
}

// getStartTime returns the earliest start time from goals
func (a *Agent) getStartTime() time.Time {
	var earliest time.Time
	for _, g := range a.goals {
		if g.CreatedAt.Before(earliest) || earliest.IsZero() {
			earliest = g.CreatedAt
		}
	}
	if !earliest.IsZero() {
		return earliest
	}
	return time.Now().Add(-1 * time.Hour)
}

// storeReport stores a report in the knowledge graph
func (a *Agent) storeReport(ctx context.Context, report *Report) error {
	data := map[string]interface{}{
		"report_id":        report.ID,
		"title":             report.Title,
		"description":       report.Description,
		"generated_at":      report.GeneratedAt.Format(time.RFC3339),
		"generated_by":      report.GeneratedBy,
		"goal_id":           report.GoalID,
		"operator_id":       report.OperatorID,
		"start_time":        report.StartTime.Format(time.RFC3339),
		"end_time":          report.EndTime.Format(time.RFC3339),
		"duration_seconds":  int64(report.Duration.Seconds()),
		"total_findings":    report.Statistics.TotalFindings,
		"critical_findings": report.Statistics.CriticalFindings,
		"high_findings":     report.Statistics.HighFindings,
		"medium_findings":   report.Statistics.MediumFindings,
		"low_findings":      report.Statistics.LowFindings,
		"executive_summary": report.ExecutiveSummary,
		"recommendations":   report.Recommendations,
	}

	// Store the findings themselves so the console can show detail, not just
	// counts.
	findings := make([]map[string]interface{}, 0, len(report.Findings))
	for _, f := range report.Findings {
		findings = append(findings, map[string]interface{}{
			"title":           f.Title,
			"severity":        f.Severity,
			"category":        f.Category,
			"description":     f.Description,
			"recommendation":  f.Recommendation,
			"affected_assets": f.AffectedAssets,
			"cve_ids":         f.CVEIDs,
			"status":          f.Status,
		})
	}
	data["findings"] = findings

	_, err := a.GraphClient.CreateNode(ctx, "report", data)
	return err
}

// hasReportForGoal reports whether a report node already exists for goalID.
func (a *Agent) hasReportForGoal(ctx context.Context, goalID string) bool {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type":    "report",
		"goal_id": goalID,
	}, 1, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to check for existing report")
		return false
	}
	return len(nodes) > 0
}

// generateReportsForCompletedGoals finds completed goals that have no report
// yet and compiles one for each. This is what "keeps the operator in the
// loop": as soon as a goal finishes, a report appears.
func (a *Agent) generateReportsForCompletedGoals(ctx context.Context) {
	goals, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": string(core.NodeTypeGoal)}, 1000, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to load goals for reporting")
		return
	}
	for _, g := range goals {
		status := extractString(g.Data, "status")
		if status != "completed" && status != "failed" {
			continue
		}
		if a.hasReportForGoal(ctx, g.ID) {
			continue
		}
		operator := extractString(g.Data, "operator_id")
		report, err := a.GenerateReport(ctx, &ReportRequest{GoalID: g.ID, OperatorID: operator})
		if err != nil {
			a.Logger.WithError(err).WithField("goal_id", g.ID).Warn("Failed to generate report")
			continue
		}
		a.Logger.WithFields(logrus.Fields{
			"goal_id":        g.ID,
			"report_id":      report.ID,
			"total_findings": report.Statistics.TotalFindings,
		}).Info("Report generated")
	}
}

// ListReports returns a list of all generated reports
func (a *Agent) ListReports(ctx context.Context) ([]*Report, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.reports, nil
}

// GetReport retrieves a specific report by ID
func (a *Agent) GetReport(ctx context.Context, reportID string) (*Report, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	for _, r := range a.reports {
		if r.ID == reportID {
			return r, nil
		}
	}
	return nil, fmt.Errorf("report not found: %s", reportID)
}

// DeleteReport deletes a report
func (a *Agent) DeleteReport(ctx context.Context, reportID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	for i, r := range a.reports {
		if r.ID == reportID {
			a.reports = append(a.reports[:i], a.reports[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("report not found: %s", reportID)
}

// OnMessage handles incoming messages from other agents
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	switch msg.Type {
	case string(core.MessageTypeFindingDiscovered):
		return a.handleFindingDiscovered(ctx, msg)
	case string(core.MessageTypeIntentCompleted):
		return a.handleIntentUpdate(ctx, msg)
	case string(core.MessageTypeTaskUpdate):
		return a.handleTaskUpdate(ctx, msg)
	case string(core.MessageTypeGoalCompleted):
		return a.handleGoalUpdate(ctx, msg)
	}

	return nil
}

// handleFindingDiscovered handles new finding messages
func (a *Agent) handleFindingDiscovered(ctx context.Context, msg core.Message) error {
	// Update our state to include the new finding
	if err := a.UpdateState(ctx); err != nil {
		return err
	}

	// If we have auto-reporting enabled, we could generate a report here
	a.Logger.Debug("Finding discovered - updating report data")

	return nil
}

// handleIntentUpdate handles intent update messages
func (a *Agent) handleIntentUpdate(ctx context.Context, msg core.Message) error {
	if err := a.UpdateState(ctx); err != nil {
		return err
	}
	a.Logger.Debug("Intent update received")
	return nil
}

// handleTaskUpdate handles task update messages
func (a *Agent) handleTaskUpdate(ctx context.Context, msg core.Message) error {
	if err := a.UpdateState(ctx); err != nil {
		return err
	}
	a.Logger.Debug("Task update received")
	return nil
}

// handleGoalUpdate handles goal update messages
func (a *Agent) handleGoalUpdate(ctx context.Context, msg core.Message) error {
	if err := a.UpdateState(ctx); err != nil {
		return err
	}
	a.Logger.Debug("Goal update received")
	return nil
}

// Helper functions

func severityWeight(severity string) int {
	switch severity {
	case "critical":
		return 5
	case "high":
		return 4
	case "medium":
		return 3
	case "low":
		return 2
	default:
		return 1
	}
}

func extractString(data map[string]interface{}, key string) string {
	if v, ok := data[key].(string); ok {
		return v
	}
	return ""
}

func extractInt(data map[string]interface{}, key string) int {
	if v, ok := data[key]; ok {
		switch val := v.(type) {
		case int:
			return val
		case int64:
			return int(val)
		case float64:
			return int(val)
		}
	}
	return 0
}

func extractMap(data map[string]interface{}, key string) map[string]interface{} {
	if v, ok := data[key].(map[string]interface{}); ok {
		return v
	}
	return nil
}

func extractStringSlice(data map[string]interface{}, key string) []string {
	if v, ok := data[key].([]interface{}); ok {
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				result = append(result, s)
			}
		}
		return result
	}
	return nil
}

func extractTime(data map[string]interface{}, key string) time.Time {
	if v, ok := data[key].(string); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

func extractTimePtr(data map[string]interface{}, key string) *time.Time {
	if v, ok := data[key].(string); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return &t
		}
	}
	return nil
}
