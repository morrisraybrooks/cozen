// Package plugin provides a plugin system for Cozen to load and manage
// custom security tools dynamically
package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// ExecutionResult represents the result of a plugin execution
type ExecutionResult struct {
	// Execution metadata
	ID          string `json:"id"`
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	Duration    time.Duration `json:"duration"`
	
	// Exit code
	ExitCode int `json:"exit_code"`
	
	// Output
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Combined   string `json:"combined"`
	
	// Parsed output
	ParsedOutput interface{} `json:"parsed_output"`
	Findings     []Finding    `json:"findings"`
	
	// Error
	Error string `json:"error,omitempty"`
	
	// Status
	Status      string `json:"status"` // pending, running, completed, failed, timeout
	
	// Metadata
	WorkingDir string `json:"working_dir"`
	Command    string `json:"command"`
}

// Finding represents a security finding from plugin execution
type Finding struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Severity    string `json:"severity"` // info, low, medium, high, critical
	Category    string `json:"category"`
	PluginID    string `json:"plugin_id"`
	Target      string `json:"target"`
	Details     interface{} `json:"details"`
	RawOutput   string `json:"raw_output"`
	Timestamp   time.Time `json:"timestamp"`
}

// PluginExecutor executes plugins
type PluginExecutor struct {
	manager        *PluginManager
	logger         *logrus.Entry
	maxTimeout     time.Duration
	workingDir     string
	outputBuffer   int
	
	// For tracking executions
	executions     map[string]*ExecutionResult
	executionsMu  sync.RWMutex
}

// NewPluginExecutor creates a new PluginExecutor
func NewPluginExecutor(manager *PluginManager) *PluginExecutor {
	return &PluginExecutor{
		manager:       manager,
		logger:        logrus.WithField("component", "plugin_executor"),
		maxTimeout:    30 * time.Minute,
		workingDir:    "tmp/plugins",
		outputBuffer:  10 * 1024 * 1024, // 10 MB
		executions:    make(map[string]*ExecutionResult),
	}
}

// Execute executes a plugin with the given arguments
func (pe *PluginExecutor) Execute(pluginID string, args []string, options ExecuteOptions) (*ExecutionResult, error) {
	// Get the plugin
	plugin, ok := pe.manager.GetPlugin(pluginID)
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", pluginID)
	}

	if !plugin.Enabled {
		return nil, fmt.Errorf("plugin is disabled: %s", pluginID)
	}

	// Check if plugin is safe (for automated execution)
	if options.RequireSafe && !plugin.IsSafe {
		return nil, fmt.Errorf("plugin is not marked as safe: %s", pluginID)
	}

	// Create execution result
	result := &ExecutionResult{
		ID:         uuid.New().String(),
		PluginID:   pluginID,
		PluginName: plugin.Name,
		StartTime:  time.Now(),
		Status:     "pending",
		Command:    pe.buildCommand(plugin, args),
		WorkingDir: pe.getWorkingDir(plugin, options),
	}

	// Track execution
	pe.executionsMu.Lock()
	pe.executions[result.ID] = result
	pe.executionsMu.Unlock()

	// Update status
	result.Status = "running"

	// Execute with timeout
	ctx, cancel := context.WithTimeout(context.Background(), pe.getTimeout(plugin, options))
	defer cancel()

	// Execute the command
	stdout, stderr, exitCode, err := pe.executeCommand(ctx, plugin, args, options)

	// Update result
	result.EndTime = time.Now()
	result.Duration = result.EndTime.Sub(result.StartTime)
	result.ExitCode = exitCode
	result.Stdout = stdout
	result.Stderr = stderr
	result.Combined = stdout + "\n" + stderr

	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result, err
	}

	// Check for timeout
	if ctx.Err() == context.DeadlineExceeded {
		result.Status = "timeout"
		result.Error = "execution timed out"
		return result, errors.New("execution timed out")
	}

	// Parse output if parse regex is defined
	if plugin.ParseRegex != "" {
		parsed, findings := pe.parseOutput(plugin, result.Combined)
		result.ParsedOutput = parsed
		result.Findings = findings
	}

	// Determine final status
	if exitCode != 0 {
		result.Status = "failed"
	} else {
		result.Status = "completed"
	}

	// Log completion
	pe.logger.WithFields(logrus.Fields{
		"plugin_id": pluginID,
		"plugin_name": plugin.Name,
		"duration": result.Duration,
		"exit_code": exitCode,
		"status": result.Status,
	}).Info("Plugin execution completed")

	return result, nil
}

// ExecuteAsync executes a plugin asynchronously
func (pe *PluginExecutor) ExecuteAsync(pluginID string, args []string, options ExecuteOptions) (*ExecutionResult, error) {
	// Get the plugin first to validate it
	plugin, ok := pe.manager.GetPlugin(pluginID)
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", pluginID)
	}

	if !plugin.Enabled {
		return nil, fmt.Errorf("plugin is disabled: %s", pluginID)
	}

	// Check if plugin is safe (for automated execution)
	if options.RequireSafe && !plugin.IsSafe {
		return nil, fmt.Errorf("plugin is not marked as safe: %s", pluginID)
	}

	result := &ExecutionResult{
		ID:         uuid.New().String(),
		PluginID:   pluginID,
		PluginName: plugin.Name,
		StartTime:  time.Now(),
		Status:     "pending",
		Command:    pe.buildCommand(plugin, args),
		WorkingDir: pe.getWorkingDir(plugin, options),
	}

	// Track execution
	pe.executionsMu.Lock()
	pe.executions[result.ID] = result
	pe.executionsMu.Unlock()

	// Execute in goroutine
	go func() {
		// Update status
		pe.executionsMu.Lock()
		if existing, ok := pe.executions[result.ID]; ok {
			existing.Status = "running"
		}
		pe.executionsMu.Unlock()

		// Execute the command
		ctx, cancel := context.WithTimeout(context.Background(), pe.getTimeout(plugin, options))
		defer cancel()

		stdout, stderr, exitCode, err := pe.executeCommand(ctx, plugin, args, options)

		// Update result
		result.EndTime = time.Now()
		result.Duration = result.EndTime.Sub(result.StartTime)
		result.ExitCode = exitCode
		result.Stdout = stdout
		result.Stderr = stderr
		result.Combined = stdout + "\n" + stderr

		if err != nil {
			result.Status = "failed"
			result.Error = err.Error()
		} else if ctx.Err() == context.DeadlineExceeded {
			result.Status = "timeout"
			result.Error = "execution timed out"
		} else if exitCode != 0 {
			result.Status = "failed"
		} else {
			result.Status = "completed"
		}

		// Parse output if parse regex is defined
		if plugin.ParseRegex != "" {
			parsed, findings := pe.parseOutput(plugin, result.Combined)
			result.ParsedOutput = parsed
			result.Findings = findings
		}

		// Log completion
		pe.logger.WithFields(logrus.Fields{
			"plugin_id": pluginID,
			"plugin_name": plugin.Name,
			"duration": result.Duration,
			"exit_code": exitCode,
			"status": result.Status,
		}).Info("Plugin execution completed")

		// Update the stored result
		pe.executionsMu.Lock()
		pe.executions[result.ID] = result
		pe.executionsMu.Unlock()
	}()

	return result, nil
}

// ExecuteOptions contains options for plugin execution
type ExecuteOptions struct {
	// Working directory override
	WorkingDir string
	// Environment variables
	Env map[string]string
	// Timeout override (0 = use plugin default)
	Timeout int
	// Whether to require the plugin to be marked as safe
	RequireSafe bool
	// Input data
	Input string
	// Target
	Target string
	// Arguments override
	Args []string
}

// buildCommand builds the command to execute
func (pe *PluginExecutor) buildCommand(plugin *Plugin, args []string) string {
	var cmdParts []string
	
	if plugin.Executable != "" {
		cmdParts = append(cmdParts, plugin.Executable)
	} else if plugin.Command != "" {
		cmdParts = append(cmdParts, plugin.Command)
	}
	
	// Add plugin's default args
	cmdParts = append(cmdParts, plugin.Args...)
	
	// Add caller's args
	cmdParts = append(cmdParts, args...)
	
	return strings.Join(cmdParts, " ")
}

// getWorkingDir returns the working directory for execution
func (pe *PluginExecutor) getWorkingDir(plugin *Plugin, options ExecuteOptions) string {
	if options.WorkingDir != "" {
		return options.WorkingDir
	}
	
	if plugin.WorkingDir != "" {
		return plugin.WorkingDir
	}
	
	return pe.workingDir
}

// getTimeout returns the timeout for execution
func (pe *PluginExecutor) getTimeout(plugin *Plugin, options ExecuteOptions) time.Duration {
	if options.Timeout > 0 {
		return time.Duration(options.Timeout) * time.Second
	}
	
	if plugin.Timeout > 0 {
		return time.Duration(plugin.Timeout) * time.Second
	}
	
	return pe.maxTimeout
}

// executeCommand executes the command with context for timeout
func (pe *PluginExecutor) executeCommand(ctx context.Context, plugin *Plugin, args []string, options ExecuteOptions) (string, string, int, error) {
	cmd := pe.buildCommand(plugin, args)
	
	// Create command
	var stdoutBuf, stderrBuf bytes.Buffer
	
	cmdExec := exec.CommandContext(ctx, "sh", "-c", cmd)
	
	// Set working directory
	cmdExec.Dir = pe.getWorkingDir(plugin, options)
	
	// Set environment
	if len(options.Env) > 0 {
		cmdExec.Env = os.Environ()
		for k, v := range options.Env {
			cmdExec.Env = append(cmdExec.Env, fmt.Sprintf("%s=%s", k, v))
		}
	}
	
	// Set output
	cmdExec.Stdout = &stdoutBuf
	cmdExec.Stderr = &stderrBuf
	
	// Start process
	if err := cmdExec.Start(); err != nil {
		return "", "", 0, fmt.Errorf("failed to start process: %w", err)
	}
	
	// Wait for process to complete
	err := cmdExec.Wait()
	
	// Get exit code
	var exitCode int
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			// Check if context was cancelled
			if ctx.Err() == context.DeadlineExceeded {
				// Kill the process
				if cmdExec.Process != nil {
					cmdExec.Process.Kill()
				}
				return stdoutBuf.String(), stderrBuf.String(), -1, errors.New("execution timed out")
			}
			return stdoutBuf.String(), stderrBuf.String(), -1, err
		}
	} else {
		exitCode = 0
	}
	
	return stdoutBuf.String(), stderrBuf.String(), exitCode, nil
}

// executeCommandSimple executes a simple command without context
func (pe *PluginExecutor) executeCommandSimple(plugin *Plugin, args []string) (string, string, int, error) {
	ctx := context.Background()
	return pe.executeCommand(ctx, plugin, args, ExecuteOptions{})
}

// parseOutput parses plugin output using the configured regex
func (pe *PluginExecutor) parseOutput(plugin *Plugin, output string) (interface{}, []Finding) {
	// Try to parse as JSON if output format is JSON
	if plugin.OutputFormat == "json" {
		var parsed interface{}
		if err := json.Unmarshal([]byte(output), &parsed); err == nil {
			// Try to extract findings from JSON
			findings := pe.extractFindingsFromJSON(parsed)
			return parsed, findings
		}
	}

	// Use regex if configured
	if plugin.ParseRegex != "" {
		re, err := regexp.Compile(plugin.ParseRegex)
		if err == nil {
			matches := re.FindAllStringSubmatch(output, -1)
			findings := pe.parseRegexMatches(matches, plugin)
			return matches, findings
		}
	}

	return nil, []Finding{}
}

// extractFindingsFromJSON extracts findings from JSON output
func (pe *PluginExecutor) extractFindingsFromJSON(data interface{}) []Finding {
	var findings []Finding
	
	// Try to handle different JSON structures
	switch v := data.(type) {
	case map[string]interface{}:
		// Check for findings array
		if findingsData, ok := v["findings"]; ok {
			if findingsArray, ok := findingsData.([]interface{}); ok {
				for _, f := range findingsArray {
					if findingMap, ok := f.(map[string]interface{}); ok {
						finding := pe.parseFinding(findingMap)
						findings = append(findings, finding)
					}
				}
			}
		}
		// Check for results array
		if results, ok := v["results"]; ok {
			if resultsArray, ok := results.([]interface{}); ok {
				for _, r := range resultsArray {
					if resultMap, ok := r.(map[string]interface{}); ok {
						finding := pe.parseFinding(resultMap)
						findings = append(findings, finding)
					}
				}
			}
		}
		// Check for vulnerabilities array
		if vulns, ok := v["vulnerabilities"]; ok {
			if vulnsArray, ok := vulns.([]interface{}); ok {
				for _, v := range vulnsArray {
					if vulnMap, ok := v.(map[string]interface{}); ok {
						finding := pe.parseFinding(vulnMap)
						findings = append(findings, finding)
					}
				}
			}
		}
		// Single finding
		finding := pe.parseFinding(v)
		if finding.Title != "" || finding.Description != "" {
			findings = append(findings, finding)
		}
		
	case []interface{}:
		for _, item := range v {
			if itemMap, ok := item.(map[string]interface{}); ok {
				finding := pe.parseFinding(itemMap)
				findings = append(findings, finding)
			}
		}
	}

	return findings
}

// parseFinding parses a finding from a map
func (pe *PluginExecutor) parseFinding(data map[string]interface{}) Finding {
	finding := Finding{
		ID:        uuid.New().String(),
		Timestamp: time.Now(),
	}

	if id, ok := data["id"].(string); ok {
		finding.ID = id
	}
	
	if title, ok := data["title"].(string); ok {
		finding.Title = title
	}
	
	if desc, ok := data["description"].(string); ok {
		finding.Description = desc
	}
	
	// Handle severity in different formats
	if severity, ok := data["severity"].(string); ok {
		finding.Severity = severity
	}
	if severity, ok := data["level"].(string); ok {
		finding.Severity = severity
	}
	if severity, ok := data["risk"].(string); ok {
		finding.Severity = severity
	}
	
	if category, ok := data["category"].(string); ok {
		finding.Category = category
	}
	
	if pluginID, ok := data["plugin_id"].(string); ok {
		finding.PluginID = pluginID
	}
	
	if target, ok := data["target"].(string); ok {
		finding.Target = target
	}
	
	// Store raw output
	if raw, ok := data["output"].(string); ok {
		finding.RawOutput = raw
	}
	
	// Store details as-is
	finding.Details = data

	return finding
}

// parseRegexMatches parses regex matches into findings
func (pe *PluginExecutor) parseRegexMatches(matches [][]string, plugin *Plugin) []Finding {
	var findings []Finding
	
	for _, match := range matches {
		if len(match) < 1 {
			continue
		}
		
		finding := Finding{
			ID:        uuid.New().String(),
			PluginID:  plugin.ID,
			Timestamp: time.Now(),
			Title:     plugin.Name + " Finding",
			RawOutput: match[0],
		}
		
		// If we have capture groups, use them
		if len(match) > 1 {
			finding.Title = match[1]
		}
		if len(match) > 2 {
			finding.Description = match[2]
		}
		if len(match) > 3 {
			finding.Severity = match[3]
		}
		
		findings = append(findings, finding)
	}
	
	return findings
}

// GetExecution returns an execution result by ID
func (pe *PluginExecutor) GetExecution(id string) (*ExecutionResult, bool) {
	pe.executionsMu.RLock()
	defer pe.executionsMu.RUnlock()
	
	result, ok := pe.executions[id]
	return result, ok
}

// GetAllExecutions returns all current executions
func (pe *PluginExecutor) GetAllExecutions() []*ExecutionResult {
	pe.executionsMu.RLock()
	defer pe.executionsMu.RUnlock()
	
	executions := make([]*ExecutionResult, 0, len(pe.executions))
	for _, result := range pe.executions {
		executions = append(executions, result)
	}
	return executions
}

// CancelExecution cancels an ongoing execution
func (pe *PluginExecutor) CancelExecution(id string) error {
	pe.executionsMu.RLock()
	result, ok := pe.executions[id]
	pe.executionsMu.RUnlock()
	
	if !ok {
		return fmt.Errorf("execution not found: %s", id)
	}

	if result.Status != "running" {
		return fmt.Errorf("execution is not running: %s", id)
	}

	// Note: Actually cancelling the process would require tracking the process
	// For now, we'll just update the status
	result.Status = "cancelled"
	
	return nil
}

// GetStats returns executor statistics
func (pe *PluginExecutor) GetStats() map[string]interface{} {
	pe.executionsMu.RLock()
	defer pe.executionsMu.RUnlock()
	
	statusCount := make(map[string]int)
	for _, result := range pe.executions {
		statusCount[result.Status]++
	}

	return map[string]interface{}{
		"total_executions":   len(pe.executions),
		"running_executions": statusCount["running"],
		"pending_executions": statusCount["pending"],
		"completed_executions": statusCount["completed"],
		"failed_executions": statusCount["failed"],
		"timeout_executions": statusCount["timeout"],
		"max_timeout":        pe.maxTimeout.String(),
		"working_dir":        pe.workingDir,
		"output_buffer":     pe.outputBuffer,
	}
}

// Cleanup removes old execution data
func (pe *PluginExecutor) Cleanup() {
	pe.executionsMu.Lock()
	defer pe.executionsMu.Unlock()
	
	// Remove executions older than 1 hour
	now := time.Now()
	for id, result := range pe.executions {
		if now.Sub(result.StartTime) > time.Hour {
			delete(pe.executions, id)
		}
	}
}

// Setup periodic cleanup
func (pe *PluginExecutor) StartCleanup() {
	ticker := time.NewTicker(1 * time.Hour)
	go func() {
		for range ticker.C {
			pe.Cleanup()
		}
	}()
}

// ExecutedCommand represents a command that was executed
// Used for audit logging
type ExecutedCommand struct {
	ID          string    `json:"id"`
	PluginID    string    `json:"plugin_id"`
	Command     string    `json:"command"`
	Args        []string  `json:"args"`
	WorkingDir  string    `json:"working_dir"`
	StartTime   time.Time `json:"start_time"`
	EndTime     time.Time `json:"end_time"`
	ExitCode    int       `json:"exit_code"`
	Output      string    `json:"output"`
	Error       string    `json:"error,omitempty"`
	User        string    `json:"user"`
	SessionID   string    `json:"session_id"`
}

// SaveExecution saves an execution to a log
func (pe *PluginExecutor) SaveExecution(result *ExecutionResult, user, sessionID string) error {
	// This would typically save to a database or file
	// For now, we'll just log it
	pe.logger.WithFields(logrus.Fields{
		"execution_id": result.ID,
		"plugin_id":    result.PluginID,
		"duration":     result.Duration,
		"exit_code":    result.ExitCode,
		"status":       result.Status,
		"user":         user,
		"session_id":   sessionID,
	}).Info("Execution saved")
	
	return nil
}
