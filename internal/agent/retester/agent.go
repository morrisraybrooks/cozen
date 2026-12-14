// Package retester implements the Retester Agent for Cozen
// The Retester Agent automatically re-verifies discovered weaknesses
package retester

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Retester Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config        *Config
	mu            sync.RWMutex
	findings      []*core.Finding
	goals         []*core.Goal
	intents       []*core.Intent
	tasks         []*core.Task
	retestQueue   []*RetestJob
	inProgress     map[string]*RetestJob
	completed      []*RetestResult
	retestInterval time.Duration
	stopChan       core.StopSignal
}

// Config holds configuration for the Retester Agent
type Config struct {
	// RetestInterval is how often to check for findings to retest
	RetestInterval time.Duration
	// MaxConcurrentRetests is the maximum number of concurrent retests
	MaxConcurrentRetests int
	// RetestTimeout is the timeout for a single retest
	RetestTimeout time.Duration
	// WorkDir is the working directory for retest execution
	WorkDir string
	// Shell to use for command execution
	Shell string
	// LLM configuration for retest analysis
	LLMConfig LLMConfig
}

// LLMConfig holds LLM-specific configuration for the Retester Agent
type LLMConfig struct {
	Enabled        bool
	Model          string
	Provider       string
	MaxTokens      int
	Temperature    float64
	SystemPrompt   string
	UserPrompt     string
}

// RetestJob represents a job to retest a finding
type RetestJob struct {
	ID           string                 `json:"id"`
	FindingID    string                 `json:"finding_id"`
	Finding      *core.Finding          `json:"finding"`
	OriginalTask *core.Task             `json:"original_task,omitempty"`
	Priority     int                    `json:"priority"`
	Status       string                 `json:"status"` // pending, in_progress, completed, failed
	CreatedAt    time.Time              `json:"created_at"`
	StartedAt    *time.Time             `json:"started_at,omitempty"`
	CompletedAt  *time.Time             `json:"completed_at,omitempty"`
	RetryCount   int                    `json:"retry_count"`
	MaxRetries   int                    `json:"max_retries"`
	Error        string                 `json:"error,omitempty"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

// RetestResult represents the result of a retest
type RetestResult struct {
	ID          string                 `json:"id"`
	JobID       string                 `json:"job_id"`
	FindingID   string                 `json:"finding_id"`
	Status      string                 `json:"status"` // confirmed, fixed, false_positive
	Command     string                 `json:"command"`
	ExitCode    int                    `json:"exit_code"`
	Stdout      string                 `json:"stdout,omitempty"`
	Stderr      string                 `json:"stderr,omitempty"`
	Duration    time.Duration          `json:"duration"`
	RetestedAt  time.Time              `json:"retested_at"`
	Confidence  float64                `json:"confidence"` // 0.0 to 1.0
	Notes       string                 `json:"notes,omitempty"`
	Metadata    map[string]interface{} `json:"metadata,omitempty"`
}

// RetestStrategy defines how and when to retest findings
type RetestStrategy struct {
	// Frequency: how often to retest (e.g., "daily", "weekly", "on_patch")
	Frequency string `json:"frequency"`
	// PriorityThreshold: only retest findings above this priority
	PriorityThreshold int `json:"priority_threshold"`
	// SeverityThreshold: only retest findings at or above this severity
	SeverityThreshold string `json:"severity_threshold"`
	// MaxRetries: maximum number of retries per finding
	MaxRetries int `json:"max_retries"`
	// RetryInterval: time between retries
	RetryInterval time.Duration `json:"retry_interval"`
}

// NewAgent creates a new Retester Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}
	
	// Apply defaults for zero values
	if config.RetestInterval <= 0 {
		config.RetestInterval = 24 * time.Hour
	}
	if config.MaxConcurrentRetests <= 0 {
		config.MaxConcurrentRetests = 5
	}
	if config.RetestTimeout <= 0 {
		config.RetestTimeout = 30 * time.Minute
	}
	if config.WorkDir == "" {
		config.WorkDir = "/tmp/cozen-retests"
	}
	if config.Shell == "" {
		config.Shell = "/bin/bash"
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypeRetester, graphClient, llmClient, map[string]interface{}{
			"retest_interval":    config.RetestInterval,
			"max_concurrent":     config.MaxConcurrentRetests,
			"retest_timeout":    config.RetestTimeout,
			"work_dir":           config.WorkDir,
			"shell":              config.Shell,
		}),
		config:        config,
		findings:      make([]*core.Finding, 0),
		goals:         make([]*core.Goal, 0),
		intents:       make([]*core.Intent, 0),
		tasks:         make([]*core.Task, 0),
		retestQueue:   make([]*RetestJob, 0),
		inProgress:    make(map[string]*RetestJob),
		completed:     make([]*RetestResult, 0),
		retestInterval: config.RetestInterval,
	}

	// Ensure work directory exists
	if err := os.MkdirAll(config.WorkDir, 0755); err != nil {
		logrus.WithError(err).Warn("Failed to create work directory")
	}

	return agent
}

// Start starts the Retester Agent's main processing loop
func (a *Agent) Start(ctx context.Context) error {
	a.SetStatus(core.AgentStatusRunning)
	a.Logger.Info("Retester Agent started")

	// Arm gives each run a fresh stop channel, so a stopped agent can be
	// started again. The old code reused a closed channel.
	a.stopChan.Arm()

	// Start the retest worker pool
	for i := 0; i < a.config.MaxConcurrentRetests; i++ {
		go a.retestWorker(ctx, i)
	}

	// Start the scheduler to check for findings to retest
	go a.scheduler(ctx)

	// Call parent Start to handle incoming messages
	return a.BaseAgent.Start(ctx)
}

// Stop stops the Retester Agent
func (a *Agent) Stop(ctx context.Context) error {
	// Fire is safe to call twice; close() panicked and killed the process.
	a.stopChan.Fire()
	a.Logger.Info("Retester Agent stopped")

	// Stop the base message loop too. Without this the agent reported
	// "idle" while its BaseAgent goroutine kept running.
	return a.BaseAgent.Stop(ctx)
}

// scheduler periodically checks for findings to retest
func (a *Agent) scheduler(ctx context.Context) {
	ticker := time.NewTicker(a.retestInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-a.stopChan.Chan():
			return
		case <-ticker.C:
			a.Logger.Debug("Running retest scheduler")
			
			// Update our state
			if err := a.UpdateState(ctx); err != nil {
				a.Logger.WithError(err).Warn("Failed to update state in scheduler")
				continue
			}
			
			// Find findings that need retesting
			jobs := a.findFindingsToRetest()
			
			// Add to queue
			a.addToQueue(jobs)
			
			// Log queue status
			a.Logger.WithFields(logrus.Fields{
				"queue_size":    len(a.retestQueue),
				"in_progress":   len(a.inProgress),
				"completed":     len(a.completed),
			}).Debug("Retest queue status")
		}
	}
}

// findFindingsToRetest identifies findings that should be retested
func (a *Agent) findFindingsToRetest() []*RetestJob {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var jobs []*RetestJob
	
	// Track which findings are already in queue or being retested
	inQueueOrProgress := make(map[string]bool)
	for _, job := range a.retestQueue {
		inQueueOrProgress[job.FindingID] = true
	}
	for _, job := range a.inProgress {
		inQueueOrProgress[job.FindingID] = true
	}
	
	// Find confirmed or unconfirmed findings that need retesting
	for _, finding := range a.findings {
		// Skip if already in queue or being retested
		if inQueueOrProgress[finding.ID] {
			continue
		}
		
		// Only retest confirmed or unconfirmed findings
		if finding.Status == "fixed" || finding.Status == "false_positive" {
			continue
		}
		
		// Create a retest job
		job := &RetestJob{
			ID:        uuid.New().String(),
			FindingID: finding.ID,
			Finding:   finding,
			Priority:  severityToPriority(finding.Severity),
			Status:    "pending",
			CreatedAt: time.Now(),
			MaxRetries: 3,
			Metadata:  make(map[string]interface{}),
		}
		
		jobs = append(jobs, job)
	}
	
	return jobs
}

// addToQueue adds jobs to the retest queue
func (a *Agent) addToQueue(jobs []*RetestJob) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Sort by priority (higher priority first)
	sortJobsByPriority(jobs)
	
	// Add to queue
	a.retestQueue = append(a.retestQueue, jobs...)
	
	// Log
	for _, job := range jobs {
		a.Logger.WithFields(logrus.Fields{
			"job_id":     job.ID,
			"finding_id": job.FindingID,
			"severity":   job.Finding.Severity,
			"priority":   job.Priority,
		}).Info("Added finding to retest queue")
	}
}

// sortJobsByPriority sorts jobs by priority (higher first)
func sortJobsByPriority(jobs []*RetestJob) {
	// Simple bubble sort for small lists
	n := len(jobs)
	for i := 0; i < n-1; i++ {
		for j := 0; j < n-i-1; j++ {
			if jobs[j].Priority < jobs[j+1].Priority {
				jobs[j], jobs[j+1] = jobs[j+1], jobs[j]
			}
		}
	}
}

// retestWorker processes retest jobs from the queue
func (a *Agent) retestWorker(ctx context.Context, workerID int) {
	a.Logger.WithField("worker_id", workerID).Debug("Retest worker started")

	for {
		select {
		case <-ctx.Done():
			return
		case <-a.stopChan.Chan():
			return
		default:
			// Get next job from queue
			job := a.getNextJob()
			if job == nil {
				// No jobs available, wait a bit
				time.Sleep(1 * time.Second)
				continue
			}
			
			// Process the job
			a.processJob(ctx, job, workerID)
		}
	}
}

// getNextJob retrieves and removes the next job from the queue
func (a *Agent) getNextJob() *RetestJob {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.retestQueue) == 0 {
		return nil
	}

	// Get the highest priority job
	job := a.retestQueue[0]
	a.retestQueue = a.retestQueue[1:]
	
	// Mark as in progress
	job.Status = "in_progress"
	job.StartedAt = &time.Time{}
	*job.StartedAt = time.Now()
	a.inProgress[job.ID] = job
	
	return job
}

// processJob processes a retest job
func (a *Agent) processJob(ctx context.Context, job *RetestJob, workerID int) {
	// Defer cleanup
	defer func() {
		a.mu.Lock()
		delete(a.inProgress, job.ID)
		a.mu.Unlock()
	}()

	// Find the original task that discovered this finding
	originalTask := a.findOriginalTask(job.FindingID)
	
	// Reconstruct the command from the original task
	command, err := a.reconstructCommand(job.Finding, originalTask)
	if err != nil {
		job.Error = err.Error()
		job.Status = "failed"
		a.Logger.WithError(err).WithFields(logrus.Fields{
			"job_id":   job.ID,
			"finding_id": job.FindingID,
		}).Error("Failed to reconstruct command for retest")
		return
	}

	// Execute the retest
	result, err := a.executeRetest(ctx, job, command)
	if err != nil {
		job.Error = err.Error()
		job.RetryCount++
		
		// Check if we should retry
		if job.RetryCount < job.MaxRetries {
			// Re-queue the job
			a.Logger.WithFields(logrus.Fields{
				"job_id":   job.ID,
				"retry":    job.RetryCount + 1,
				"max":      job.MaxRetries,
			}).Warn("Retest failed, retrying")
			
			a.mu.Lock()
			job.Status = "pending"
			a.retestQueue = append(a.retestQueue, job)
			a.mu.Unlock()
			return
		}
		
		job.Status = "failed"
		a.Logger.WithError(err).WithFields(logrus.Fields{
			"job_id":   job.ID,
			"finding_id": job.FindingID,
		}).Error("Retest failed permanently")
		
		// Update finding status to false_positive if retest consistently fails
		if err := a.updateFindingStatus(ctx, job.FindingID, "false_positive"); err != nil {
			a.Logger.WithError(err).Warn("Failed to update finding status")
		}
		
		return
	}

	// Process the result
	result.JobID = job.ID
	result.FindingID = job.FindingID
	result.RetestedAt = time.Now()
	
	// Determine status based on result
	if result.ExitCode == 0 {
		// Finding is still present
		result.Status = "confirmed"
		result.Confidence = 0.95
		result.Notes = "Vulnerability confirmed on retest"
		
		// Update finding status
		if err := a.updateFindingStatus(ctx, job.FindingID, "confirmed"); err != nil {
			a.Logger.WithError(err).Warn("Failed to update finding status")
		}
	} else {
		// Finding might be fixed
		result.Status = "fixed"
		result.Confidence = 0.75
		result.Notes = "Vulnerability no longer detected"
		
		// Update finding status
		if err := a.updateFindingStatus(ctx, job.FindingID, "fixed"); err != nil {
			a.Logger.WithError(err).Warn("Failed to update finding status")
		}
	}

	// Store result
	a.mu.Lock()
	a.completed = append(a.completed, result)
	a.mu.Unlock()
	
	job.Status = "completed"
	job.CompletedAt = &time.Time{}
	*job.CompletedAt = time.Now()
	
	a.Logger.WithFields(logrus.Fields{
		"job_id":      job.ID,
		"finding_id":  job.FindingID,
		"status":      result.Status,
		"command":     command,
		"exit_code":   result.ExitCode,
		"duration":    result.Duration,
	}).Info("Retest completed")

	// Notify other agents
	if err := a.notifyResult(ctx, result); err != nil {
		a.Logger.WithError(err).Warn("Failed to notify about retest result")
	}
}

// findOriginalTask finds the original task that discovered a finding
func (a *Agent) findOriginalTask(findingID string) *core.Task {
	a.mu.RLock()
	defer a.mu.RUnlock()

	for _, task := range a.tasks {
		// Check if this task's result contains the finding ID
		if task.Result != nil {
			if resultFindingID, ok := task.Result["finding_id"].(string); ok {
				if resultFindingID == findingID {
					return task
				}
			}
		}
	}
	
	return nil
}

// reconstructCommand reconstructs the test command from a finding
func (a *Agent) reconstructCommand(finding *core.Finding, task *core.Task) (string, error) {
	// If we have the original task, use its command
	if task != nil {
		if task.Payload != nil {
			if command, ok := task.Payload["command"].(string); ok {
				return command, nil
			}
		}
	}

	// Otherwise, build command based on finding category
	switch finding.Category {
	case "sql_injection":
		// For SQL injection, we might use sqlmap or a curl command with payload
		if len(finding.AffectedAssets) > 0 {
			return fmt.Sprintf("sqlmap -u http://%s --batch --level=1", finding.AffectedAssets[0]), nil
		}
		return "sqlmap --batch", nil
		
	case "xss":
		// For XSS, use a curl command with XSS payload
		if len(finding.AffectedAssets) > 0 {
			return fmt.Sprintf("curl -s 'http://%s/vulnerable?param=<script>alert(1)</script>'", finding.AffectedAssets[0]), nil
		}
		return "curl -s 'http://localhost/<script>alert(1)</script>'", nil
		
	case "misconfiguration":
		// For misconfigurations, use nmap or nikto
		if len(finding.AffectedAssets) > 0 {
			return fmt.Sprintf("nmap -sV -sC %s", finding.AffectedAssets[0]), nil
		}
		return "nmap -sV -sC localhost", nil
		
	case "outdated_software":
		// For outdated software, use a version check
		if len(finding.AffectedAssets) > 0 {
			return fmt.Sprintf("nmap -sV %s", finding.AffectedAssets[0]), nil
		}
		return "nmap -sV localhost", nil
		
	default:
		// Generic command - use nmap
		if len(finding.AffectedAssets) > 0 {
			return fmt.Sprintf("nmap -sV -sC %s", finding.AffectedAssets[0]), nil
		}
		return "nmap -sV localhost", nil
	}
}

// executeRetest executes a retest command
func (a *Agent) executeRetest(ctx context.Context, job *RetestJob, command string) (*RetestResult, error) {
	// Create a working directory for this retest
	workDir, err := a.createRetestDirectory(job.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to create work directory: %w", err)
	}
	
	// Set up timeout context
	timeoutCtx, cancel := context.WithTimeout(ctx, a.config.RetestTimeout)
	defer cancel()
	
	// Execute the command
	cmd := exec.CommandContext(timeoutCtx, a.config.Shell, "-c", command)
	cmd.Dir = workDir
	cmd.Env = a.getIsolatedEnvironment()
	
	// Capture output
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	
	startTime := time.Now()
	err = cmd.Run()
	duration := time.Since(startTime)
	
	// Build result
	result := &RetestResult{
		ID:         uuid.New().String(),
		Command:    command,
		ExitCode:   cmd.ProcessState.ExitCode(),
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		Duration:   duration,
		RetestedAt: time.Now(),
		Metadata:   make(map[string]interface{}),
	}
	
	// Check for timeout
	if err != nil {
		if timeoutCtx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("retest timed out after %v", a.config.RetestTimeout)
		}
		return nil, fmt.Errorf("command failed: %w", err)
	}
	
	return result, nil
}

// createRetestDirectory creates a working directory for a retest
func (a *Agent) createRetestDirectory(jobID string) (string, error) {
	dir := filepath.Join(a.config.WorkDir, "retest-"+jobID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

// getIsolatedEnvironment returns a clean environment for retest execution
func (a *Agent) getIsolatedEnvironment() []string {
	// Start with a clean environment
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=/tmp",
		"USER=cozen",
		"SHELL=" + a.config.Shell,
		"LC_ALL=C",
		"LANG=C",
	}
	
	// Add current environment variables that are safe
	// (In production, this would be more restrictive)
	return env
}

// updateFindingStatus updates a finding's status in the knowledge graph
func (a *Agent) updateFindingStatus(ctx context.Context, findingID, status string) error {
	// Get the finding node
	node, err := a.GraphClient.GetNode(ctx, findingID)
	if err != nil {
		return err
	}
	
	if node == nil {
		return fmt.Errorf("finding not found: %s", findingID)
	}
	
	// Update the status
	node.Data["status"] = status
	node.Data["updated_at"] = time.Now().Format(time.RFC3339)
	
	// If status is fixed or false_positive, set verified_at
	if status == "fixed" || status == "false_positive" {
		node.Data["verified_at"] = time.Now().Format(time.RFC3339)
	}
	
	_, err = a.GraphClient.UpdateNode(ctx, findingID, node.Data)
	return err
}

// notifyResult notifies other agents about retest results
func (a *Agent) notifyResult(ctx context.Context, result *RetestResult) error {
	
	a.Logger.WithFields(logrus.Fields{
		"result_id":  result.ID,
		"finding_id": result.FindingID,
		"status":     result.Status,
	}).Debug("Notifying about retest result")
	
	return nil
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

	a.Logger.Debug("Updated Retester Agent state")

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

// GetQueueStatus returns the current queue status
func (a *Agent) GetQueueStatus() (int, int, int) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return len(a.retestQueue), len(a.inProgress), len(a.completed)
}

// GetRetestHistory returns the history of retest results
func (a *Agent) GetRetestHistory(findingID string) []*RetestResult {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var history []*RetestResult
	for _, result := range a.completed {
		if result.FindingID == findingID {
			history = append(history, result)
		}
	}
	return history
}

// RetestFinding manually triggers a retest of a specific finding
func (a *Agent) RetestFinding(ctx context.Context, findingID string, priority int) (*RetestJob, error) {
	// Find the finding
	var finding *core.Finding
	for _, f := range a.findings {
		if f.ID == findingID {
			finding = f
			break
		}
	}
	
	if finding == nil {
		return nil, fmt.Errorf("finding not found: %s", findingID)
	}

	// Create a retest job
	job := &RetestJob{
		ID:        uuid.New().String(),
		FindingID: findingID,
		Finding:   finding,
		Priority:  priority,
		Status:    "pending",
		CreatedAt: time.Now(),
		MaxRetries: 3,
		Metadata:  make(map[string]interface{}),
	}

	// Add to queue
	a.addToQueue([]*RetestJob{job})

	return job, nil
}

// RetestAll manually triggers retest of all confirmed findings
func (a *Agent) RetestAll(ctx context.Context) (int, error) {
	// Update state
	if err := a.UpdateState(ctx); err != nil {
		return 0, err
	}

	// Find all confirmed or unconfirmed findings
	var jobs []*RetestJob
	for _, finding := range a.findings {
		if finding.Status == "confirmed" || finding.Status == "unconfirmed" {
			job := &RetestJob{
				ID:        uuid.New().String(),
				FindingID: finding.ID,
				Finding:   finding,
				Priority:  severityToPriority(finding.Severity),
				Status:    "pending",
				CreatedAt: time.Now(),
				MaxRetries: 3,
				Metadata:  make(map[string]interface{}),
			}
			jobs = append(jobs, job)
		}
	}

	// Add to queue
	a.addToQueue(jobs)

	return len(jobs), nil
}

// OnMessage handles incoming messages from other agents
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	switch msg.Type {
	case "finding_discovered":
		return a.handleFindingDiscovered(ctx, msg)
	case "finding_retested":
		return a.handleRetestResult(ctx, msg)
	case "intent_completed":
		return a.handleIntentUpdate(ctx, msg)
	case "task_update":
		return a.handleTaskUpdate(ctx, msg)
	case "goal_completed":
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

	// Create a retest job for the new finding
	if finding, ok := msg.Payload.(*core.Finding); ok {
		job := &RetestJob{
			ID:        uuid.New().String(),
			FindingID: finding.ID,
			Finding:   finding,
			Priority:  severityToPriority(finding.Severity),
			Status:    "pending",
			CreatedAt: time.Now(),
			MaxRetries: 3,
			Metadata:  make(map[string]interface{}),
		}
		
		a.addToQueue([]*RetestJob{job})
		
		a.Logger.WithFields(logrus.Fields{
			"finding_id": finding.ID,
			"severity":   finding.Severity,
		}).Info("Queued new finding for retest")
	}

	return nil
}

// handleRetestResult handles retest result messages
func (a *Agent) handleRetestResult(ctx context.Context, msg core.Message) error {
	// This would handle retest results from other retester agents
	// For now, just log
	a.Logger.Debug("Received retest result")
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

func severityToPriority(severity string) int {
	switch severity {
	case "critical":
		return 10
	case "high":
		return 8
	case "medium":
		return 5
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
