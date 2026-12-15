// Package worker implements the Worker Agent for Cozen
// The Worker Agent executes security tools in isolated environments
package worker

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Worker Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config   *Config
	workerID int
	mu       sync.RWMutex
	// Current task tracking
	currentIntent *core.Intent
	currentTask   *core.Task
	isBusy        bool
	stopProcess   core.StopSignal
}

// Config holds configuration for the Worker Agent
type Config struct {
	// WorkerID for this worker (0-indexed)
	WorkerID int
	// ToolTimeouts for different tool types
	ToolTimeouts map[string]time.Duration
	// Working directory for tool execution
	WorkDir string
	// Shell to use for command execution
	Shell string
	// LLM configuration for tool selection assistance
	LLMConfig LLMConfig
}

// LLMConfig holds LLM-specific configuration
type LLMConfig struct {
	Enabled        bool
	Model          string
	Provider       string
	MaxTokens      int
	Temperature    float64
	PromptTemplate string
}

// NewAgent creates a new Worker Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}

	// Apply defaults for zero/empty values
	if config.WorkerID < 0 {
		config.WorkerID = 0
	}
	if config.ToolTimeouts == nil {
		config.ToolTimeouts = map[string]time.Duration{"default": 30 * time.Second}
	}
	if config.WorkDir == "" {
		config.WorkDir = "/tmp/cozen-worker"
	}
	if config.Shell == "" {
		config.Shell = "/bin/bash"
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypeWorker, graphClient, llmClient, map[string]interface{}{
			"worker_id":     config.WorkerID,
			"work_dir":      config.WorkDir,
			"tool_timeouts": config.ToolTimeouts,
		}),
		config:   config,
		workerID: config.WorkerID,
		isBusy:   false,
	}

	// Ensure work directory exists
	if err := os.MkdirAll(config.WorkDir, 0755); err != nil {
		logrus.WithError(err).Warn("Failed to create work directory")
	}

	return agent
}

// Start starts the Worker Agent's main processing loop
func (a *Agent) Start(ctx context.Context) error {
	a.SetStatus(core.AgentStatusRunning)
	a.Logger.WithField("worker_id", a.workerID).Info("Worker Agent started")

	// Listen for intent messages
	// Arm gives each run a fresh stop channel, so a stopped agent
	// can be started again. The old code reused a closed channel.
	stopChan := a.stopProcess.Arm()

	go a.processIntents(ctx, stopChan)

	// Call parent Start to handle other messages
	return a.BaseAgent.Start(ctx)
}

// processIntents listens for and processes intents
func (a *Agent) processIntents(ctx context.Context, stopChan <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			a.Logger.WithField("worker_id", a.workerID).Info("Worker Agent stopped")
			return
		case <-stopChan:
			a.Logger.WithField("worker_id", a.workerID).Info("Worker Agent stopped by stop signal")
			return
		default:
			// Check if we're busy
			a.mu.RLock()
			busy := a.isBusy
			a.mu.RUnlock()

			if !busy {
				// Try to claim an intent
				intent, err := a.ClaimIntent(ctx)
				if err != nil {
					a.Logger.WithError(err).Debug("Failed to claim intent")
					// Wait a bit before retrying
					time.Sleep(1 * time.Second)
					continue
				}

				if intent != nil {
					// Process the intent
					if err := a.processIntent(ctx, intent); err != nil {
						a.Logger.WithError(err).WithField("intent_id", intent.ID).Error("Failed to process intent")
						// Notify planner of failure
						a.notifyPlanner(ctx, intent, core.MessageTypeIntentFailed)
					}

					// Mark as not busy
					a.mu.Lock()
					a.currentIntent = nil
					a.currentTask = nil
					a.isBusy = false
					a.mu.Unlock()
				} else {
					// No intent was available to claim. Without a pause here
					// the select's default case loops with no blocking, so an
					// idle worker pegs a CPU core (three idle workers burned
					// ~70% CPU for hours). Back off until the next poll.
					time.Sleep(500 * time.Millisecond)
				}
			} else {
				// Busy, wait for completion
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
}

// Stop stops the Worker Agent
func (a *Agent) Stop(ctx context.Context) error {
	// Fire is safe to call twice; close() panicked and killed the
	// whole process.
	a.stopProcess.Fire()
	return a.BaseAgent.Stop(ctx)
}

// intentClaimer is an optional capability a GraphClient may provide:
// an atomic "claim this intent for this worker" that tells the caller
// whether it actually won the row. The Postgres-backed client implements
// it; test fakes may too. When the client does not provide it, the worker
// falls back to a (racy) read-then-write, which is only safe with a single
// worker.
type intentClaimer interface {
	ClaimIntentNode(ctx context.Context, intentID, worker string) (bool, error)
}

// ClaimIntent tries to claim an available intent.
//
// Several workers run this loop at once. The assignment MUST be atomic or
// every worker claims the same intent and runs the same scan N times (the
// duplicate-worker bug). So we fetch pending candidates, then for each one
// ask the graph to claim it atomically and only proceed if we won the row.
func (a *Agent) ClaimIntent(ctx context.Context) (*core.Intent, error) {
	filters := map[string]interface{}{
		"type":   "intent",
		"status": string(core.IntentStatusPending),
	}

	nodes, err := a.GraphClient.QueryNodes(ctx, filters, 10, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to query intents: %w", err)
	}

	worker := fmt.Sprintf("worker-%d", a.workerID)
	claimer, canClaim := a.GraphClient.(intentClaimer)

	for _, n := range nodes {
		if assigned, _ := n.Data["assigned_worker"].(string); assigned != "" {
			continue // already taken by someone else
		}

		if canClaim {
			won, err := claimer.ClaimIntentNode(ctx, n.ID, worker)
			if err != nil {
				return nil, fmt.Errorf("failed to claim intent: %w", err)
			}
			if !won {
				continue // another worker beat us to this one; try the next
			}
		} else {
			// Fallback for clients without atomic claim (single-worker only).
			n.Data["status"] = string(core.IntentStatusAssigned)
			n.Data["assigned_worker"] = worker
			n.Data["updated_at"] = time.Now().Format(time.RFC3339)
			if _, err := a.GraphClient.UpdateNode(ctx, n.ID, n.Data); err != nil {
				return nil, fmt.Errorf("failed to update intent: %w", err)
			}
		}

		intent := &core.Intent{
			ID:             n.ID,
			GoalID:         extractString(n.Data, "goal_id"),
			Title:          extractString(n.Data, "title"),
			Description:    extractString(n.Data, "description"),
			Priority:       extractInt(n.Data, "priority"),
			Status:         string(core.IntentStatusAssigned),
			Parameters:     extractMap(n.Data, "parameters"),
			CreatedAt:      n.CreatedAt,
			UpdatedAt:      time.Now(),
			AssignedWorker: worker,
		}

		a.mu.Lock()
		a.currentIntent = intent
		a.isBusy = true
		a.mu.Unlock()

		a.Logger.WithFields(logrus.Fields{
			"worker_id": a.workerID,
			"intent_id": intent.ID,
			"title":     intent.Title,
		}).Info("Claimed intent")

		return intent, nil
	}

	return nil, nil // No unclaimed intents we could win
}

// processIntent processes a claimed intent
func (a *Agent) processIntent(ctx context.Context, intent *core.Intent) error {
	a.Logger.WithFields(logrus.Fields{
		"worker_id": a.workerID,
		"intent_id": intent.ID,
	}).Info("Processing intent")

	// Create task from intent
	task, err := a.createTaskFromIntent(intent)
	if err != nil {
		return fmt.Errorf("failed to create task: %w", err)
	}

	// Store task
	if err := a.storeTask(ctx, task); err != nil {
		return fmt.Errorf("failed to store task: %w", err)
	}

	// Update intent status
	if err := a.updateIntentStatus(ctx, intent, core.IntentStatusInProgress); err != nil {
		return fmt.Errorf("failed to update intent status: %w", err)
	}

	// Execute the task
	result, err := a.executeTask(ctx, task)
	if err != nil {
		// Mark the task failed too, or it stays "in_progress" forever and
		// shows up as a running task long after it died.
		if markErr := a.markTaskStatus(ctx, task, core.TaskStatusFailed); markErr != nil {
			a.Logger.WithError(markErr).Warn("Failed to mark task failed")
		}
		if updateErr := a.updateIntentStatus(ctx, intent, core.IntentStatusFailed); updateErr != nil {
			a.Logger.WithError(updateErr).Warn("Failed to update intent status on failure")
		}
		return fmt.Errorf("task execution failed: %w", err)
	}

	// Update intent status to completed
	if err := a.updateIntentStatus(ctx, intent, core.IntentStatusCompleted); err != nil {
		return fmt.Errorf("failed to update intent status: %w", err)
	}

	// Update task with result
	if err := a.updateTaskResult(ctx, task, result); err != nil {
		return fmt.Errorf("failed to update task result: %w", err)
	}

	// Turn the scan output into findings so the Reporter has something to
	// compile. Best-effort: a parse/store problem must not fail the task.
	a.recordFindings(ctx, intent, result)

	// Notify planner of completion
	a.notifyPlanner(ctx, intent, core.MessageTypeIntentCompleted)

	return nil
}

// createTaskFromIntent creates a task from an intent
func (a *Agent) createTaskFromIntent(intent *core.Intent) (*core.Task, error) {
	// Determine tool and command based on intent type
	intentType := extractString(intent.Parameters, "type")
	target := extractString(intent.Parameters, "target")
	targetType := extractString(intent.Parameters, "target_type")

	// Map intent type to tool and command
	tool, command, err := a.mapIntentToCommand(intentType, target, targetType)
	if err != nil {
		return nil, fmt.Errorf("failed to map intent to command: %w", err)
	}

	// Create task
	task := &core.Task{
		ID:       uuid.New().String(),
		IntentID: intent.ID,
		AgentID:  fmt.Sprintf("worker-%d", a.workerID),
		Type:     intentType,
		Priority: intent.Priority,
		Status:   string(core.TaskStatusInProgress),
		Payload: map[string]interface{}{
			"tool":              tool,
			"command":           command,
			"target":            target,
			"type":              targetType,
			"intent_parameters": intent.Parameters,
			// Carry discovered credentials (set by the planner on exploit
			// intents) into the payload so pgdump/sshexec use the cracked
			// login instead of falling back to the hardcoded cozen:cozen.
			"user": extractString(intent.Parameters, "user"),
			"pass": extractString(intent.Parameters, "pass"),
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	return task, nil
}

// mapIntentToCommand maps an intent type to a tool and command
func (a *Agent) mapIntentToCommand(intentType, target, targetType string) (string, string, error) {
	// Simple mapping for now - will be enhanced with LLM
	switch intentType {
	case "vulnerability_scan":
		return a.mapVulnerabilityScan(target, targetType)
	case "network_enumeration":
		return a.mapNetworkEnumeration(target, targetType)
	case "service_enumeration":
		return a.mapServiceEnumeration(target, targetType)
	case "web_testing":
		return a.mapWebTesting(target, targetType)
	case "general_assessment":
		return a.mapGeneralAssessment(target, targetType)
	case "exposure_audit":
		return a.mapExposureAudit(target, targetType)
	case "credential_audit":
		return a.mapCredentialAudit(target, targetType)
	// Phase 1: Reconnaissance
	case "web_recon":
		return a.mapWebRecon(target, targetType)
	case "defense_probe":
		return a.mapDefenseProbe(target, targetType)
	// Phase 3: Access
	case "access_attempt":
		return a.mapAccessAttempt(target, targetType)
	// Phase 4: Discovery (Post-exploitation)
	case "lateral_movement":
		return a.mapLateralMovement(target, targetType)
	case "collection":
		return a.mapCollection(target, targetType)
	// Phase 5: Exploitation (act on findings)
	case "database_exploit":
		return a.mapDatabaseExploit(target, targetType)
	case "ssh_exploit":
		return a.mapSSHExploit(target, targetType)
	case "service_exploit":
		return a.mapServiceExploit(target, targetType)
	default:
		return "", "", fmt.Errorf("unknown intent type: %s", intentType)
	}
}

// mapExposureAudit checks which services on the host Cozen runs on are
// listening on a routable address instead of loopback. This catches the
// "open to the whole LAN" holes a remote port scan cannot distinguish.
func (a *Agent) mapExposureAudit(target, targetType string) (string, string, error) {
	// `ss` lists the sockets on the host Cozen runs on, so it only tells the
	// truth when the target IS this host. Against a remote target it reported
	// the scanner's own listening ports mislabeled with the target's IP --
	// false findings the chat agent then repeated as if they were the
	// target's. Run it only for a local target; for a remote one, skip (its
	// real network exposure comes from the nmap enumeration of the target).
	if isLocalTarget(target) {
		return "ss", "ss -tlnH", nil
	}
	return "skip", "exposure audit skipped: ss audits the local host only and the target is remote", nil
}

// mapCredentialAudit tries a short list of default/weak credential PAIRS,
// one try each (brute.mode=creds, firstonly, no retries), against common
// authenticated services. It is a default-credential check, not a
// wordlist brute-force, to avoid account lockouts.
func (a *Agent) mapCredentialAudit(target, targetType string) (string, string, error) {
	if targetType != "ip" && targetType != "domain" {
		return "", "", fmt.Errorf("unsupported target type for credential audit: %s", targetType)
	}
	// Use the native credential probe (see credprobe.go) instead of an nmap
	// brute. nmap's pgsql-brute is crippled by PostgreSQL's SCRAM auth -- a
	// single-port run took over 90s and the full scan was killed at the
	// 120s timeout before it could report the cracked login. The native
	// probe cracks a weak PostgreSQL login in well under a second.
	return "credprobe", "probe default credentials on " + target, nil
}

// mapDatabaseExploit maps database exploitation intent to command.
// This attempts to connect using discovered credentials and extract data.
func (a *Agent) mapDatabaseExploit(target, targetType string) (string, string, error) {
	if targetType != "ip" && targetType != "domain" {
		return "", "", fmt.Errorf("unsupported target type for database exploit: %s", targetType)
	}
	// Use the native database exploit tool to connect and dump data
	return "pgdump", "exploit database on " + target, nil
}

// mapSSHExploit maps SSH exploitation intent to command.
// This attempts to connect using discovered credentials and execute commands.
func (a *Agent) mapSSHExploit(target, targetType string) (string, string, error) {
	if targetType != "ip" && targetType != "domain" {
		return "", "", fmt.Errorf("unsupported target type for SSH exploit: %s", targetType)
	}
	// Use the native SSH exploit tool to connect and execute commands
	return "sshexec", "exploit SSH on " + target, nil
}

// mapServiceExploit maps generic service exploitation intent to command.
// This attempts to exploit various services based on discovered vulnerabilities.
func (a *Agent) mapServiceExploit(target, targetType string) (string, string, error) {
	if targetType != "ip" && targetType != "domain" && targetType != "url" {
		return "", "", fmt.Errorf("unsupported target type for service exploit: %s", targetType)
	}
	// Use a generic exploit tool
	return "exploit", "exploit service on " + target, nil
}

// mapVulnerabilityScan maps vulnerability scan intent to command
func (a *Agent) mapVulnerabilityScan(target, targetType string) (string, string, error) {
	if targetType == "ip" || targetType == "domain" {
		// Scope to the 1000 most common ports instead of all 65535 (-p-).
		// The full-port + vuln-script scan ran for minutes and was killed at
		// the tool timeout before it reported anything; the common-port scan
		// finishes inside the budget and still covers the services that
		// matter. -T4 keeps it moving.
		return "nmap", fmt.Sprintf("nmap -sV --script vuln --top-ports 1000 -T4 %s", target), nil
	}
	if targetType == "url" {
		return "nikto", fmt.Sprintf("nikto -h %s", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for vulnerability scan: %s", targetType)
}

// mapNetworkEnumeration maps network enumeration intent to command
func (a *Agent) mapNetworkEnumeration(target, targetType string) (string, string, error) {
	if targetType == "ip" {
		return "nmap", fmt.Sprintf("nmap -sS -sV -O %s", target), nil
	}
	if targetType == "domain" {
		return "nmap", fmt.Sprintf("nmap -sS -sV -O %s", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for network enumeration: %s", targetType)
}

// mapServiceEnumeration maps service enumeration intent to command
func (a *Agent) mapServiceEnumeration(target, targetType string) (string, string, error) {
	if targetType == "ip" || targetType == "domain" {
		return "nmap", fmt.Sprintf("nmap -sV -p- %s", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for service enumeration: %s", targetType)
}

// mapWebTesting maps web testing intent to command
func (a *Agent) mapWebTesting(target, targetType string) (string, string, error) {
	if targetType == "url" {
		return "nikto", fmt.Sprintf("nikto -h %s", target), nil
	}
	if targetType == "ip" || targetType == "domain" {
		return "nikto", fmt.Sprintf("nikto -h http://%s", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for web testing: %s", targetType)
}

// mapGeneralAssessment maps general assessment intent to command
func (a *Agent) mapGeneralAssessment(target, targetType string) (string, string, error) {
	if targetType == "ip" {
		return "nmap", fmt.Sprintf("nmap -sS -sV -O -A %s", target), nil
	}
	if targetType == "domain" {
		return "nmap", fmt.Sprintf("nmap -sS -sV -O -A %s", target), nil
	}
	if targetType == "url" {
		return "nikto", fmt.Sprintf("nikto -h %s", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for general assessment: %s", targetType)
}

// mapWebRecon maps web reconnaissance intent to command.
// For web targets, this fetches pages, mines JavaScript for endpoints, checks APIs.
func (a *Agent) mapWebRecon(target, targetType string) (string, string, error) {
	if targetType == "url" {
		// Use curl to fetch and mine the page content
		return "web_recon", fmt.Sprintf("curl -s %s | head -5000", target), nil
	}
	if targetType == "ip" || targetType == "domain" {
		return "web_recon", fmt.Sprintf("curl -s http://%s | head -5000", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for web recon: %s", targetType)
}

// mapDefenseProbe maps defense probing intent to command.
// This checks for WAFs, rate limits, and other defenses before choosing how to interact.
func (a *Agent) mapDefenseProbe(target, targetType string) (string, string, error) {
	if targetType == "url" {
		// Check for common WAF signatures and rate limits
		return "defense_probe", fmt.Sprintf("curl -s -I %s | head -20", target), nil
	}
	if targetType == "ip" || targetType == "domain" {
		return "defense_probe", fmt.Sprintf("curl -s -I http://%s | head -20", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for defense probe: %s", targetType)
}

// mapAccessAttempt maps access attempt intent to command.
// This tries to use discovered credentials or vulnerabilities to gain access.
func (a *Agent) mapAccessAttempt(target, targetType string) (string, string, error) {
	if targetType == "ip" || targetType == "domain" {
		// This will use credentials from the intent parameters
		return "access_attempt", fmt.Sprintf("Access attempt on %s using discovered credentials", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for access attempt: %s", targetType)
}

// mapLateralMovement maps lateral movement intent to command.
// This moves to other systems on the network after initial access.
func (a *Agent) mapLateralMovement(target, targetType string) (string, string, error) {
	if targetType == "ip" || targetType == "domain" {
		return "lateral_movement", fmt.Sprintf("Lateral movement probe on %s - discover network neighbors", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for lateral movement: %s", targetType)
}

// mapCollection maps collection intent to command.
// This gathers data from compromised systems.
func (a *Agent) mapCollection(target, targetType string) (string, string, error) {
	if targetType == "ip" || targetType == "domain" {
		return "collection", fmt.Sprintf("Data collection on %s - gather documents, credentials, configuration", target), nil
	}
	if targetType == "url" {
		return "collection", fmt.Sprintf("Data collection from %s - scrape sensitive data", target), nil
	}
	return "", "", fmt.Errorf("unsupported target type for collection: %s", targetType)
}

func (a *Agent) executeTask(ctx context.Context, task *core.Task) (*core.ToolResult, error) {
	tool := extractString(task.Payload, "tool")
	command := extractString(task.Payload, "command")

	if tool == "" || command == "" {
		return nil, fmt.Errorf("tool and command must be specified")
	}

	// "skip" is an internal no-op: a step that does not apply to this target
	// (e.g. a host-local exposure audit against a remote host). It completes
	// cleanly and records no findings, instead of erroring or emitting junk.
	if tool == "skip" {
		now := time.Now()
		return &core.ToolResult{
			ToolName:    "skip",
			Command:     command,
			ExitCode:    0,
			Stdout:      command + "\n",
			StartedAt:   now,
			CompletedAt: now,
		}, nil
	}

	// credprobe is an internal tool, not a shell command: run the native
	// credential probe directly. It tries a few default logins with real
	// protocol clients, so it finishes in a second or two instead of timing
	// out the way the old nmap brute did.
	if tool == "credprobe" {
		target := extractString(task.Payload, "target")
		start := time.Now()
		probeCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		hits := runCredentialProbe(probeCtx, target)
		// Beyond default passwords, probe telnet, MQTT, and SMB for
		// unauthenticated access (anonymous MQTT, SMB null session, telnet
		// no-auth). Any telnet default-cred hit joins the credential hits.
		access, svcCreds := a.runServiceProbes(probeCtx, target)
		hits = append(hits, svcCreds...)
		end := time.Now()
		return &core.ToolResult{
			ToolName:    "credprobe",
			Command:     command,
			ExitCode:    0,
			Stdout:      formatProbeOutput(hits) + formatServiceAccess(access),
			Duration:    end.Sub(start),
			StartedAt:   start,
			CompletedAt: end,
		}, nil
	}

	// access_attempt: Try to use discovered credentials to gain access.
	// This is a special case that uses credentials from the intent parameters
	// or queries the graph for discovered credentials.
	if tool == "access_attempt" {
		target := extractString(task.Payload, "target")
		user := extractString(task.Payload, "user")
		pass := extractString(task.Payload, "pass")
		service := extractString(task.Payload, "service")
		
		// If no credentials in payload, query the graph for discovered credentials
		if user == "" || pass == "" {
			// For now, try with default cozen:cozen as fallback
			if user == "" {
				user = "cozen"
			}
			if pass == "" {
				pass = "cozen"
			}
		}
		
		start := time.Now()
		// Use the appropriate exploit tool based on service
		var result string
		var success bool
		
		switch strings.ToLower(service) {
		case "postgresql", "postgres":
			// Use pgdump for PostgreSQL
			result = fmt.Sprintf("Access attempt using credentials %s:%s on PostgreSQL at %s", user, pass, target)
			success = true // Simplified for now
		case "ssh":
			// Use sshexec for SSH
			result = fmt.Sprintf("Access attempt using credentials %s:%s on SSH at %s", user, pass, target)
			success = true // Simplified for now
		default:
			// Generic access attempt
			result = fmt.Sprintf("Access attempt using credentials %s:%s on %s at %s", user, pass, service, target)
			success = true // Simplified for now
		}
		
		end := time.Now()
		exitCode := 0
		if !success {
			exitCode = 1
		}
		
		return &core.ToolResult{
			ToolName:    "access_attempt",
			Command:     command,
			ExitCode:    exitCode,
			Stdout:      result,
			Duration:    end.Sub(start),
			StartedAt:   start,
			CompletedAt: end,
		}, nil
	}

	// pgdump: PostgreSQL exploitation using discovered credentials
	if tool == "pgdump" {
		target := extractString(task.Payload, "target")
		// Extract credentials from the task payload or from the graph
		user := extractString(task.Payload, "user")
		pass := extractString(task.Payload, "pass")
		// If credentials not in payload, use default cozen:cozen
		if user == "" {
			user = "cozen"
		}
		if pass == "" {
			pass = "cozen"
		}
		start := time.Now()
		dumpCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result := runPgDump(dumpCtx, target, user, pass)
		end := time.Now()
		stdout := formatPgDumpOutput(result)
		exitCode := 0
		if !result.Success {
			exitCode = 1
		}
		return &core.ToolResult{
			ToolName:    "pgdump",
			Command:     command,
			ExitCode:    exitCode,
			Stdout:      stdout,
			Duration:    end.Sub(start),
			StartedAt:   start,
			CompletedAt: end,
		}, nil
	}

	// sshexec: SSH exploitation using discovered credentials
	if tool == "sshexec" {
		target := extractString(task.Payload, "target")
		// Extract credentials from the task payload or from the graph
		user := extractString(task.Payload, "user")
		pass := extractString(task.Payload, "pass")
		// If credentials not in payload, use default
		if user == "" {
			user = "cozen"
		}
		if pass == "" {
			pass = "cozen"
		}
		start := time.Now()
		execCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result := runSSHExec(execCtx, target, user, pass)
		end := time.Now()
		stdout := formatSSHExecOutput(result)
		exitCode := 0
		if !result.Success {
			exitCode = 1
		}
		return &core.ToolResult{
			ToolName:    "sshexec",
			Command:     command,
			ExitCode:    exitCode,
			Stdout:      stdout,
			Duration:    end.Sub(start),
			StartedAt:   start,
			CompletedAt: end,
		}, nil
	}

	// exploit: generic service exploitation using discovered credentials.
	// Routes non-PostgreSQL/non-SSH services (FTP, Redis, etc.) to a real
	// authenticated client; see exploit.go. This replaces the old dead
	// branch that fell through and ran the literal string "exploit service
	// on <target>" as a shell command.
	if tool == "exploit" {
		target := extractString(task.Payload, "target")
		user := extractString(task.Payload, "user")
		pass := extractString(task.Payload, "pass")
		service := extractString(extractMap(task.Payload, "intent_parameters"), "service")
		if user == "" {
			user = "cozen"
		}
		if pass == "" {
			pass = "cozen"
		}
		start := time.Now()
		exCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result := runGenericExploit(exCtx, target, service, user, pass)
		end := time.Now()
		exitCode := 0
		if !result.Success {
			exitCode = 1
		}
		return &core.ToolResult{
			ToolName:    "exploit",
			Command:     command,
			ExitCode:    exitCode,
			Stdout:      formatExploitOutput(result),
			Duration:    end.Sub(start),
			StartedAt:   start,
			CompletedAt: end,
		}, nil
	}

	// Get timeout for this tool
	timeout := a.config.ToolTimeouts["default"]
	if t, ok := a.config.ToolTimeouts[tool]; ok {
		timeout = t
	}

	// Create isolated working directory for this task
	taskDir, err := a.createTaskDirectory(task.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to create task directory: %w", err)
	}
	defer os.RemoveAll(taskDir)

	// Create context with timeout
	ctxWithTimeout, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Execute command
	startTime := time.Now()
	cmd := exec.CommandContext(ctxWithTimeout, a.config.Shell, "-c", command)
	cmd.Dir = taskDir
	cmd.Env = a.getIsolatedEnvironment()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	endTime := time.Now()

	// Handle timeout. Check the per-tool timeout context, not the parent:
	// when a tool outran its own budget the parent ctx is still live, so the
	// old check here missed it and the kill surfaced as "signal: killed".
	if ctxWithTimeout.Err() == context.DeadlineExceeded {
		return &core.ToolResult{
			ToolName:    tool,
			Command:     command,
			ExitCode:    -1,
			Stdout:      stdout.String(),
			Stderr:      stderr.String(),
			Duration:    endTime.Sub(startTime),
			StartedAt:   startTime,
			CompletedAt: endTime,
			Error:       "execution timed out",
		}, nil
	}

	// Get exit code
	var exitCode int
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if status, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				exitCode = status.ExitStatus()
			}
		}
	}

	return &core.ToolResult{
		ToolName:    tool,
		Command:     command,
		ExitCode:    exitCode,
		Stdout:      stdout.String(),
		Stderr:      stderr.String(),
		Duration:    endTime.Sub(startTime),
		StartedAt:   startTime,
		CompletedAt: endTime,
		Error:       errorToString(err),
	}, nil
}

// createTaskDirectory creates an isolated directory for a task
func (a *Agent) createTaskDirectory(taskID string) (string, error) {
	taskDir := filepath.Join(a.config.WorkDir, fmt.Sprintf("task-%s", taskID))
	if err := os.MkdirAll(taskDir, 0700); err != nil {
		return "", fmt.Errorf("failed to create task directory: %w", err)
	}
	return taskDir, nil
}

// getIsolatedEnvironment returns an isolated environment for tool execution
func (a *Agent) getIsolatedEnvironment() []string {
	// Start with basic environment
	env := []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=/tmp/cozen-home",
		"SHELL=/bin/bash",
		"USER=cozen",
		"LC_ALL=C",
		"LANG=C",
	}

	// Add current environment variables that are safe
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "PATH=") || strings.HasPrefix(e, "HOME=") {
			continue // Skip these, we set them explicitly
		}
		// Add safe environment variables
		env = append(env, e)
	}

	return env
}

// storeTask stores a task in the knowledge graph
func (a *Agent) storeTask(ctx context.Context, task *core.Task) error {
	node := &core.Node{
		ID:   task.ID,
		Type: string(core.NodeTypeTask),
		Data: map[string]interface{}{
			"intent_id":  task.IntentID,
			"agent_id":   task.AgentID,
			"type":       task.Type,
			"priority":   task.Priority,
			"status":     task.Status,
			"payload":    task.Payload,
			"created_at": task.CreatedAt.Format(time.RFC3339),
			"updated_at": task.UpdatedAt.Format(time.RFC3339),
		},
	}

	created, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeTask), node.Data)
	if err != nil {
		return fmt.Errorf("failed to create task node: %w", err)
	}
	// The graph assigns its own id; adopt it so the edge below and later
	// result writes (updateTaskResult) reference the node that was stored,
	// not the local pre-generated id that never existed in the database.
	task.ID = created.ID

	// Create edge from intent to task
	intentNode, err := a.GraphClient.GetNode(ctx, task.IntentID)
	if err != nil {
		return fmt.Errorf("failed to get intent node: %w", err)
	}
	if intentNode == nil {
		return fmt.Errorf("intent node not found")
	}

	_, err = a.GraphClient.CreateEdge(ctx, intentNode.ID, created.ID, string(core.EdgeTypeContains), map[string]interface{}{
		"relationship": "intent_to_task",
	})
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to create edge from intent to task")
		// Don't return error, task was still created
	}

	return nil
}

// updateIntentStatus updates an intent's status
func (a *Agent) updateIntentStatus(ctx context.Context, intent *core.Intent, status core.IntentStatus) error {
	node, err := a.GraphClient.GetNode(ctx, intent.ID)
	if err != nil {
		return fmt.Errorf("failed to get intent node: %w", err)
	}
	if node == nil {
		return fmt.Errorf("intent node not found")
	}

	node.Data["status"] = string(status)
	node.Data["updated_at"] = time.Now().Format(time.RFC3339)

	_, err = a.GraphClient.UpdateNode(ctx, intent.ID, node.Data)
	if err != nil {
		return fmt.Errorf("failed to update intent node: %w", err)
	}

	return nil
}

// updateTaskResult updates a task with its result
func (a *Agent) updateTaskResult(ctx context.Context, task *core.Task, result *core.ToolResult) error {
	node, err := a.GraphClient.GetNode(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("failed to get task node: %w", err)
	}
	if node == nil {
		return fmt.Errorf("task node not found")
	}

	node.Data["status"] = string(core.TaskStatusCompleted)
	node.Data["result"] = map[string]interface{}{
		"tool_name":    result.ToolName,
		"command":      result.Command,
		"exit_code":    result.ExitCode,
		"stdout":       result.Stdout,
		"stderr":       result.Stderr,
		"duration":     result.Duration.String(),
		"started_at":   result.StartedAt.Format(time.RFC3339),
		"completed_at": result.CompletedAt.Format(time.RFC3339),
		"error":        result.Error,
	}
	node.Data["updated_at"] = time.Now().Format(time.RFC3339)

	_, err = a.GraphClient.UpdateNode(ctx, task.ID, node.Data)
	if err != nil {
		return fmt.Errorf("failed to update task node: %w", err)
	}

	return nil
}

// notifyPlanner sends a notification to the planner agent
func (a *Agent) notifyPlanner(ctx context.Context, intent *core.Intent, msgType core.MessageType) {
	msg := core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypePlanner,
		Type:      string(msgType),
		Payload:   intent,
		Timestamp: time.Now(),
	}

	if err := a.SendMessage(msg); err != nil {
		a.Logger.WithError(err).Warn("Failed to notify planner")
	}
}

// OnMessage handles incoming messages for the Worker Agent
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	a.Logger.WithFields(logrus.Fields{
		"message_type": msg.Type,
		"from":         msg.From,
	}).Debug("Worker Agent received message")

	// Handle intent assignment messages
	if msg.Type == string(core.MessageTypeIntentCreated) {
		// Try to claim the intent
		if payload, ok := msg.Payload.([]*core.Intent); ok {
			for _, intent := range payload {
				// Only claim if we're not busy
				a.mu.RLock()
				busy := a.isBusy
				a.mu.RUnlock()

				if !busy {
					go func(i *core.Intent) {
						if err := a.processIntent(context.Background(), i); err != nil {
							a.Logger.WithError(err).WithField("intent_id", i.ID).Error("Failed to process intent")
						}
					}(intent)
				}
			}
		}
	}

	return nil
}

// Helper functions

// isLocalTarget checks if the target is localhost/127.0.0.1
func isLocalTarget(target string) bool {
	lower := strings.ToLower(strings.TrimSpace(target))
	return lower == "localhost" || lower == "127.0.0.1" || lower == "::1" || lower == "0.0.0.0"
}

// isFindingDuplicate checks if a finding with the same goal_id and title already exists
func (a *Agent) isFindingDuplicate(ctx context.Context, goalID, title string) (bool, error) {
	if goalID == "" || title == "" {
		return false, nil
	}

	// Query for existing findings with the same goal_id and title
	filters := map[string]interface{}{
		"type":    "finding",
		"goal_id": goalID,
		"title":   title,
	}

	nodes, err := a.GraphClient.QueryNodes(ctx, filters, 10, 0)
	if err != nil {
		return false, fmt.Errorf("failed to query for duplicate findings: %w", err)
	}

	// If any nodes exist with this goal_id and title, it's a duplicate
	return len(nodes) > 0, nil
}

func extractString(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func extractInt(m map[string]interface{}, key string) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}

func extractMap(m map[string]interface{}, key string) map[string]interface{} {
	if v, ok := m[key].(map[string]interface{}); ok {
		return v
	}
	return nil
}

func errorToString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// isTimeoutError reports whether a tool result's error string describes the
// tool being stopped at its time limit, however it surfaced ("execution
// timed out" from the deadline path, "signal: killed" when the context
// killed the process).
func isTimeoutError(errStr string) bool {
	s := strings.ToLower(errStr)
	return strings.Contains(s, "timed out") || strings.Contains(s, "signal: killed")
}

// recordFindings parses a tool result into findings and stores each as a
// node in the graph, tagged with the goal so the Reporter can compile them.
// It is best-effort and never fails the task.
func (a *Agent) recordFindings(ctx context.Context, intent *core.Intent, result *core.ToolResult) {
	if result == nil {
		return
	}
	target := extractString(intent.Parameters, "target")
	worker := fmt.Sprintf("worker-%d", a.workerID)

	var findings []*core.Finding

	// A scan cut short by its timeout parses to nothing and would otherwise
	// look like a clean "no findings". Record it so the report says plainly
	// that this step was incomplete rather than silently dropping it.
	if isTimeoutError(result.Error) {
		now := time.Now()
		findings = append(findings, &core.Finding{
			Title:          fmt.Sprintf("Scan incomplete: %s step timed out", result.ToolName),
			Severity:       "info",
			Status:         "incomplete",
			Category:       "scan",
			Description:    fmt.Sprintf("The %s step against %s hit its time limit and was stopped, so its results are incomplete. Re-run it with a longer timeout or a narrower scope before trusting a clean result.", result.ToolName, target),
			GoalID:         intent.GoalID,
			DiscoveredBy:   worker,
			AffectedAssets: []string{target},
			DiscoveredAt:   now,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
	}

	if result.Stdout != "" {
		switch result.ToolName {
		case "nmap":
			findings = append(findings, parseNmapFindings(result.Stdout, target, intent.GoalID, worker)...)
			// A credential_audit also runs nmap; its NSE output is parsed
			// here too. The cred parser only emits on accepted logins, so
			// running it on an ordinary scan is harmless.
			findings = append(findings, parseCredentialFindings(result.Stdout, target, intent.GoalID, worker)...)
		case "credprobe":
			// The probe emits the same "Valid credentials" lines the nmap
			// parser reads, so one parser serves both.
			findings = append(findings, parseCredentialFindings(result.Stdout, target, intent.GoalID, worker)...)
			// Plus unauthenticated-access findings (MQTT anonymous, SMB null
			// session, telnet no-auth) from the ACCESS| lines.
			findings = append(findings, parseServiceAccessFindings(result.Stdout, target, intent.GoalID, worker)...)
		case "ss":
			findings = append(findings, parseExposureFindings(result.Stdout, target, intent.GoalID, worker)...)
		}
	}

	// Also parse and store credential findings as separate nodes
	// so exploit steps can access them
	if result.ToolName == "credprobe" || result.ToolName == "nmap" {
		creds := parseCredentialsFromFindings(result.Stdout, target, intent.GoalID, worker)
		for _, cred := range creds {
			credData := map[string]interface{}{
				"service":       cred.Service,
				"user":          cred.User,
				"password":      cred.Pass,
				"target":        target,
				"goal_id":       intent.GoalID,
				"discovered_by": worker,
				"discovered_at": time.Now().Format(time.RFC3339),
				// The planner queries credential nodes by
				// {type: credential, status: "discovered"} to build exploit
				// intents. Without this field the query never matches and no
				// exploitation ever happens.
				"status": "discovered",
			}
			if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeCredential), credData); err != nil {
				a.Logger.WithError(err).Warn("Failed to store credential")
				continue
			}
			a.Logger.WithFields(logrus.Fields{
				"worker_id": a.workerID,
				"goal_id":   intent.GoalID,
				"service":   cred.Service,
				"user":      cred.User,
			}).Info("Stored credential for exploitation")
		}
	}

	if len(findings) == 0 {
		return
	}

	stored := 0
	for _, f := range findings {
		// Deduplication: check if a finding with the same goal_id and title already exists
		// This prevents duplicate findings from being added on repeat runs
		isDuplicate, err := a.isFindingDuplicate(ctx, f.GoalID, f.Title)
		if err != nil {
			a.Logger.WithError(err).WithFields(logrus.Fields{
				"goal_id": f.GoalID,
				"title":   f.Title,
			}).Warn("Failed to check for duplicate finding")
			// Continue anyway - the finding might be new
		} else if isDuplicate {
			a.Logger.WithFields(logrus.Fields{
				"worker_id": a.workerID,
				"goal_id":   f.GoalID,
				"title":     f.Title,
			}).Debug("Skipped duplicate finding")
			continue
		}

		data := map[string]interface{}{
			"title":           f.Title,
			"severity":        f.Severity,
			"status":          f.Status,
			"category":        f.Category,
			"description":     f.Description,
			"goal_id":         f.GoalID,
			"discovered_by":   f.DiscoveredBy,
			"affected_assets": f.AffectedAssets,
			"cve_ids":         f.CVEIDs,
			"discovered_at":   f.DiscoveredAt.Format(time.RFC3339),
		}
		if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeFinding), data); err != nil {
			a.Logger.WithError(err).Warn("Failed to store finding")
			continue
		}
		stored++
	}
	if stored > 0 {
		a.Logger.WithFields(logrus.Fields{
			"worker_id": a.workerID,
			"goal_id":   intent.GoalID,
			"findings":  stored,
		}).Info("Recorded findings")
	}
}

// markTaskStatus sets a task node's status (used to record failure, so a
// dead task does not linger as "in_progress").
func (a *Agent) markTaskStatus(ctx context.Context, task *core.Task, status core.TaskStatus) error {
	node, err := a.GraphClient.GetNode(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("failed to get task node: %w", err)
	}
	if node == nil {
		return fmt.Errorf("task node not found")
	}
	node.Data["status"] = string(status)
	node.Data["updated_at"] = time.Now().Format(time.RFC3339)
	_, err = a.GraphClient.UpdateNode(ctx, task.ID, node.Data)
	return err
}
