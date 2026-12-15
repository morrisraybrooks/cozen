// Package planner implements the Planner Agent for Cozen
// The Planner Agent reads the knowledge graph and breaks goals into prioritized intents
package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Planner Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config *Config
	mu     sync.RWMutex
	// Track active goals and intents
	activeGoals     map[string]*core.Goal   // goal ID -> goal
	activeIntents   map[string]*core.Intent // intent ID -> intent
	assignedIntents map[string]string       // intent ID -> worker ID
	// Cycle tracking
	cycleInterval time.Duration
	lastCycleTime time.Time
	cycleCount    int64
	stopCycle     core.StopSignal
	// Stop condition tracking
	totalCost       float64
	totalTokenCount int64
	// Retry/pivot tracking
	pivotAttempts map[string]int // intent_id -> pivot count
}

// Config holds configuration for the Planner Agent
type Config struct {
	// MaxIntentsPerCycle limits the number of intents created per cycle
	MaxIntentsPerCycle int
	// MaxActiveIntents limits total concurrent intents
	MaxActiveIntents int
	// CycleInterval is time between planning cycles
	CycleInterval time.Duration
	// MaxRetries for failed intents
	MaxRetries int
	// LLM configuration for intent generation
	LLMConfig LLMConfig
	// Stop conditions
	MaxTotalCycles   int     // Maximum number of planning cycles (0 = no limit)
	MaxTotalCost     float64 // Maximum total cost (0 = no limit)
	MaxTokenCount    int64   // Maximum total tokens used (0 = no limit)
	SuccessThreshold int     // Number of successful findings to consider goal complete
	EnableRetryPivot bool    // Enable retry and pivot logic
	PivotAttempts    int     // Number of times to try variations before giving up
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

// NewAgent creates a new Planner Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}

	// Apply defaults for zero values
	if config.MaxIntentsPerCycle <= 0 {
		config.MaxIntentsPerCycle = 4
	}
	if config.MaxActiveIntents <= 0 {
		config.MaxActiveIntents = 20
	}
	if config.CycleInterval <= 0 {
		config.CycleInterval = 10 * time.Second
	}
	if config.MaxRetries <= 0 {
		config.MaxRetries = 3
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypePlanner, graphClient, llmClient, map[string]interface{}{
			"max_intents_per_cycle": config.MaxIntentsPerCycle,
			"max_active_intents":    config.MaxActiveIntents,
			"cycle_interval":        config.CycleInterval,
			"max_retries":           config.MaxRetries,
		}),
		config:          config,
		activeGoals:     make(map[string]*core.Goal),
		activeIntents:   make(map[string]*core.Intent),
		assignedIntents: make(map[string]string),
		cycleInterval:   config.CycleInterval,
		lastCycleTime:   time.Now(),
		cycleCount:      0,
		pivotAttempts:   make(map[string]int),
		totalCost:       0,
		totalTokenCount: 0,
	}

	return agent
}

// Start starts the Planner Agent's main processing loop
func (a *Agent) Start(ctx context.Context) error {
	a.SetStatus(core.AgentStatusRunning)
	a.Logger.Info("Planner Agent started")

	// Start the planning cycle
	// Arm gives each run a fresh stop channel, so a stopped agent
	// can be started again. The old code reused a closed channel.
	stopChan := a.stopCycle.Arm()

	go a.runCycle(ctx, stopChan)

	// Call parent Start to handle message processing
	return a.BaseAgent.Start(ctx)
}

// runCycle runs the planning cycle at regular intervals
func (a *Agent) runCycle(ctx context.Context, stopChan <-chan struct{}) {
	ticker := time.NewTicker(a.cycleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			a.Logger.WithField("cycle", a.cycleCount).Debug("Running planning cycle")
			if err := a.plan(ctx); err != nil {
				a.Logger.WithError(err).Error("Planning cycle failed")
			}
			a.lastCycleTime = time.Now()
		case <-ctx.Done():
			a.Logger.Info("Planner Agent cycle stopped")
			return
		case <-stopChan:
			a.Logger.Info("Planner Agent cycle stopped by stop signal")
			return
		}
	}
}

// Stop stops the Planner Agent
func (a *Agent) Stop(ctx context.Context) error {
	// Fire is safe to call twice; close() panicked and killed the
	// whole process.
	a.stopCycle.Fire()
	return a.BaseAgent.Stop(ctx)
}

// plan executes one planning cycle
func (a *Agent) plan(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Step 0: Check stop conditions before proceeding
	if a.checkStopConditions() {
		a.Logger.Info("Planning stopped: stop conditions met")
		return nil
	}

	// Increment cycle count

	// Step 1: Load all pending goals from the graph
	goals, err := a.LoadPendingGoals(ctx)
	if err != nil {
		return fmt.Errorf("failed to load pending goals: %w", err)
	}

	// Step 1b: Rebuild in-memory intent tracking from the graph. The old
	// code keyed activeIntents by a local id that never matched the stored
	// node, so it never shrank: after MaxActiveIntents intents the planner
	// stopped creating new ones and every new goal sat forever at "waiting
	// for the Planner". Reconciling here keeps the gate honest.
	a.reconcileIntents(ctx)

	// Step 2: For each goal, check if it needs new intents
	for _, goal := range goals {
		// Skip if goal is already being tracked
		if _, exists := a.activeGoals[goal.ID]; exists {
			continue
		}

		// Add goal to active tracking
		a.activeGoals[goal.ID] = goal

		// Check if goal is complete
		if a.isGoalComplete(ctx, goal) {
			continue
		}

		// Create intents for this goal.
		// plan() already holds a.mu, so it must call the unlocked variant;
		// the public CreateIntentsForGoal re-locks and would deadlock here.
		intents, err := a.createIntentsForGoalLocked(ctx, goal)
		if err != nil {
			a.Logger.WithError(err).WithField("goal_id", goal.ID).Warn("Failed to create intents")
			continue
		}

		// Store intents
		for _, intent := range intents {
			a.activeIntents[intent.ID] = intent
			a.Logger.WithFields(logrus.Fields{
				"goal_id":   goal.ID,
				"intent_id": intent.ID,
				"title":     intent.Title,
			}).Debug("Created intent")
		}

		// Notify workers that new intents are available
		a.notifyWorkers(ctx, intents)
	}

	// Step 2.5: Check for completed audit steps and create exploit intents
	// This enables the "use the hole" functionality by chaining exploit steps
	// after audit steps that discover credentials
	a.createExploitIntentsFromFindings(ctx)

	// Step 3: Resolve goals whose intents have all finished, reading the
	// graph directly (not the stale in-memory intent statuses).
	a.checkCompletedIntents(ctx)

	return nil
}

// reconcileIntents refreshes activeIntents from the graph, keeping only
// intents that are still in flight (not completed/failed/skipped), keyed by
// their real node id. This both frees MaxActiveIntents capacity as work
// finishes and makes the id-keyed message path (handleIntentCompleted) line
// up with the ids workers actually report.
func (a *Agent) reconcileIntents(ctx context.Context) {
	nodes, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": string(core.NodeTypeIntent)}, 1000, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to reconcile intents")
		return
	}
	active := make(map[string]*core.Intent)
	for _, n := range nodes {
		status := extractString(n.Data, "status")
		if status == string(core.IntentStatusCompleted) ||
			status == string(core.IntentStatusFailed) ||
			status == "skipped" {
			continue
		}
		active[n.ID] = &core.Intent{
			ID:     n.ID,
			GoalID: extractString(n.Data, "goal_id"),
			Title:  extractString(n.Data, "title"),
			Status: status,
		}
	}
	a.activeIntents = active
}

// OnMessage handles incoming messages for the Planner Agent
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	a.Logger.WithFields(logrus.Fields{
		"message_type": msg.Type,
		"from":         msg.From,
	}).Debug("Planner Agent received message")

	switch msg.Type {
	case string(core.MessageTypeIntentCreated):
		return a.handleIntentCreated(ctx, msg)
	case string(core.MessageTypeIntentCompleted):
		return a.handleIntentCompleted(ctx, msg)
	case string(core.MessageTypeIntentFailed):
		return a.handleIntentFailed(ctx, msg)
	case string(core.MessageTypeGoalCompleted):
		return a.handleGoalUpdate(ctx, msg)
	default:
		a.Logger.WithField("message_type", msg.Type).Debug("Ignoring unknown message type")
		return nil
	}
}

// handleIntentCreated handles notification that an intent was created
func (a *Agent) handleIntentCreated(ctx context.Context, msg core.Message) error {
	if intent, ok := msg.Payload.(*core.Intent); ok {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.activeIntents[intent.ID] = intent
		a.Logger.WithField("intent_id", intent.ID).Debug("Intent created")
		return nil
	}
	return fmt.Errorf("invalid intent in message")
}

// handleIntentCompleted handles notification that an intent was completed
func (a *Agent) handleIntentCompleted(ctx context.Context, msg core.Message) error {
	if intent, ok := msg.Payload.(*core.Intent); ok {
		a.mu.Lock()
		defer a.mu.Unlock()

		if _, exists := a.activeIntents[intent.ID]; exists {
			intent.Status = string(core.IntentStatusCompleted)
			a.activeIntents[intent.ID] = intent
			delete(a.assignedIntents, intent.ID)
			a.Logger.WithField("intent_id", intent.ID).Info("Intent completed")

			// Check if this completes any goals
			a.checkGoalCompletion(ctx, intent.GoalID)
		}

		return nil
	}
	return fmt.Errorf("invalid intent in message")
}

// handleIntentFailed handles notification that an intent failed
func (a *Agent) handleIntentFailed(ctx context.Context, msg core.Message) error {
	if intent, ok := msg.Payload.(*core.Intent); ok {
		a.mu.Lock()
		defer a.mu.Unlock()

		if existing, exists := a.activeIntents[intent.ID]; exists {
			existing.Status = string(core.IntentStatusFailed)

			// Initialize parameters if needed
			if existing.Parameters == nil {
				existing.Parameters = make(map[string]interface{})
			}

			// Get current retry count
			retryCount := getRetryCount(existing.Parameters)

			if retryCount < a.config.MaxRetries {
				// Increment retry count
				existing.Parameters["retry_count"] = retryCount + 1
				existing.Status = string(core.IntentStatusPending)
				a.Logger.WithFields(logrus.Fields{
					"intent_id":   intent.ID,
					"retry_count": retryCount + 1,
				}).Info("Retrying intent")
			} else {
				a.Logger.WithField("intent_id", intent.ID).Warn("Intent failed permanently")

				// LLM-driven pivot: If enabled, ask the LLM for alternative strategies
				if a.config.EnableRetryPivot && a.config.LLMConfig.Enabled && a.LLMClient != nil {
					go a.attemptLLMPivot(ctx, existing)
				}
			}
			a.activeIntents[intent.ID] = existing
			delete(a.assignedIntents, intent.ID)
		}
		return nil
	}
	return fmt.Errorf("invalid intent in message")
}

// attemptLLMPivot uses the LLM to analyze a failed intent and suggest alternative strategies
// This implements the AI learning/pivot capability
func (a *Agent) attemptLLMPivot(ctx context.Context, intent *core.Intent) {
	// Get pivot attempt count for this intent
	pivotCount := a.pivotAttempts[intent.ID]
	if pivotCount >= a.config.PivotAttempts {
		a.Logger.WithField("intent_id", intent.ID).Debug("Max pivot attempts reached")
		return
	}
	a.pivotAttempts[intent.ID] = pivotCount + 1

	// Build context for the LLM
	target := extractString(intent.Parameters, "target")
	intentType := extractString(intent.Parameters, "type")
	if intentType == "" {
		intentType = intent.Title
	}

	// Get findings related to this target for context
	findingsContext := a.getFindingsContextForTarget(ctx, target)

	system := "You are a penetration testing AI assistant. Analyze the failed attempt and suggest alternative strategies. " +
		"Consider: different credentials, different ports, different service types, timing variations, " +
		"authentication bypass techniques, or service-specific exploitation methods. " +
		"Return ONLY a JSON object with fields: {alternative_strategies: [array of strategy strings], priority_credentials: [array of credential objects], notes: string}. " +
		"Do not include prose, only JSON."

	user := fmt.Sprintf(`Failed intent: %s on %s. %s
Known context about target: %s
Suggest 3-5 alternative strategies to try.`,
		intentType, target, intent.Description, findingsContext)

	// Call LLM for pivot suggestions
	resp, err := a.LLMClient.SendRequest(ctx, core.LLMRequest{
		Model:    a.config.LLMConfig.Model,
		Provider: a.config.LLMConfig.Provider,
		Messages: []core.LLMMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		MaxTokens:   a.config.LLMConfig.MaxTokens,
		Temperature: a.config.LLMConfig.Temperature,
	})
	if err != nil {
		a.Logger.WithError(err).WithField("intent_id", intent.ID).Warn("LLM pivot analysis failed")
		return
	}

	// Check if we got a valid response
	if resp.Content == "" {
		a.Logger.WithField("intent_id", intent.ID).Warn("LLM returned empty response")
		return
	}

	// Parse the response (best-effort, don't fail if parsing fails)
	var pivotData struct {
		AlternativeStrategies []string            `json:"alternative_strategies"`
		PriorityCredentials   []map[string]string `json:"priority_credentials"`
		Notes                 string              `json:"notes"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &pivotData); err != nil {
		a.Logger.WithError(err).WithField("intent_id", intent.ID).Debug("Failed to parse LLM pivot response")
		return
	}

	// Create new intents based on LLM suggestions
	createdIntents := 0
	for _, strategy := range pivotData.AlternativeStrategies {
		// Create a new intent for this alternative strategy
		newIntent := &core.Intent{
			ID:          fmt.Sprintf("pivot_%s_%d", intent.ID, createdIntents),
			GoalID:      intent.GoalID,
			Title:       fmt.Sprintf("Pivot Strategy: %s", strategy),
			Description: fmt.Sprintf("AI Pivot from failed %s: %s. Original: %s", intentType, strategy, intent.Description),
			Priority:    8, // Slightly lower than original exploits
			Status:      string(core.IntentStatusPending),
			Parameters: map[string]interface{}{
				"target":         target,
				"type":           "general_assessment", // Will be refined
				"pivot_from":     intent.ID,
				"pivot_strategy": strategy,
				"ai_suggested":   true,
				"original_type":  intentType,
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}

		// Store the pivot intent
		intentData := map[string]interface{}{
			"id":          newIntent.ID,
			"goal_id":     newIntent.GoalID,
			"title":       newIntent.Title,
			"description": newIntent.Description,
			"priority":    newIntent.Priority,
			"status":      newIntent.Status,
			"parameters":  newIntent.Parameters,
			"type":        "intent",
			"intent_type": "general_assessment",
			"created_at":  newIntent.CreatedAt.Format(time.RFC3339),
			"updated_at":  newIntent.UpdatedAt.Format(time.RFC3339),
		}
		if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), intentData); err != nil {
			a.Logger.WithError(err).Warn("Failed to create pivot intent")
			continue
		}

		a.activeIntents[newIntent.ID] = newIntent
		createdIntents++
		a.Logger.WithFields(logrus.Fields{
			"intent_id":   newIntent.ID,
			"pivot_from":  intent.ID,
			"strategy":    strategy,
			"pivot_count": pivotCount + 1,
		}).Info("Created AI pivot intent")
	}

	// Try priority credentials if suggested
	for _, cred := range pivotData.PriorityCredentials {
		user := cred["user"]
		pass := cred["password"]
		service := cred["service"]
		if user != "" && pass != "" && service != "" {
			// Create an exploit intent for this credential
			intentID := fmt.Sprintf("pivot_cred_%s_%s_%s", intent.ID, target, user)
			intentType := "service_exploit"
			switch strings.ToLower(service) {
			case "postgresql", "postgres", "mysql", "mariadb":
				intentType = "database_exploit"
			case "ssh":
				intentType = "ssh_exploit"
			}

			newIntent := &core.Intent{
				ID:          intentID,
				GoalID:      intent.GoalID,
				Title:       fmt.Sprintf("AI Pivot: Try %s:%s on %s", user, pass, target),
				Description: fmt.Sprintf("AI-suggested credential pivot from failed %s", intent.ID),
				Priority:    9,
				Status:      string(core.IntentStatusPending),
				Parameters: map[string]interface{}{
					"target":       target,
					"user":         user,
					"pass":         pass,
					"service":      service,
					"type":         intentType,
					"intent_type":  intentType,
					"target_type":  "ip",
					"pivot_from":   intent.ID,
					"ai_suggested": true,
				},
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}

			intentData := map[string]interface{}{
				"id":          newIntent.ID,
				"goal_id":     newIntent.GoalID,
				"title":       newIntent.Title,
				"description": newIntent.Description,
				"priority":    newIntent.Priority,
				"status":      newIntent.Status,
				"parameters":  newIntent.Parameters,
				"type":        "intent",
				"intent_type": intentType,
				"created_at":  newIntent.CreatedAt.Format(time.RFC3339),
				"updated_at":  newIntent.UpdatedAt.Format(time.RFC3339),
			}
			if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), intentData); err != nil {
				a.Logger.WithError(err).Warn("Failed to create pivot credential intent")
				continue
			}

			a.activeIntents[newIntent.ID] = newIntent
			createdIntents++
			a.Logger.WithFields(logrus.Fields{
				"intent_id":  newIntent.ID,
				"pivot_from": intent.ID,
				"user":       user,
				"service":    service,
			}).Info("Created AI pivot credential intent")
		}
	}

	if createdIntents > 0 {
		a.Logger.WithFields(logrus.Fields{
			"original_intent": intent.ID,
			"new_intents":     createdIntents,
			"notes":           pivotData.Notes,
		}).Info("LLM pivot created new strategies")
	}
}

// getFindingsContextForTarget builds a context string of findings for a target
func (a *Agent) getFindingsContextForTarget(ctx context.Context, target string) string {
	filters := map[string]interface{}{
		"type":            "finding",
		"affected_assets": target,
	}

	findings, err := a.GraphClient.QueryNodes(ctx, filters, 50, 0)
	if err != nil || len(findings) == 0 {
		return "No previous findings for this target."
	}

	var sb strings.Builder
	sb.WriteString("Previous findings: ")
	for i, f := range findings {
		if i > 0 {
			sb.WriteString("; ")
		}
		title := extractString(f.Data, "title")
		category := extractString(f.Data, "category")
		severity := extractString(f.Data, "severity")
		if category != "" {
			sb.WriteString(fmt.Sprintf("%s(%s:%s)", title, category, severity))
		} else {
			sb.WriteString(title)
		}
	}
	return sb.String()
}

// handleGoalUpdate handles updates to goals
func (a *Agent) handleGoalUpdate(ctx context.Context, msg core.Message) error {
	if payload, ok := msg.Payload.(map[string]interface{}); ok {
		if goalID, ok := payload["goal_id"].(string); ok {
			a.mu.Lock()
			defer a.mu.Unlock()
			if goal, exists := a.activeGoals[goalID]; exists {
				if status, ok := payload["status"].(string); ok {
					goal.Status = status
					a.activeGoals[goalID] = goal
				}
			}
		}
	}
	return nil
}

// LoadPendingGoals loads all goals with pending or in-progress status
func (a *Agent) LoadPendingGoals(ctx context.Context) ([]*core.Goal, error) {
	// Query nodes of type "goal" with status pending or in_progress
	filters := map[string]interface{}{
		"type": "goal",
	}

	nodes, err := a.GraphClient.QueryNodes(ctx, filters, 100, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to query goals: %w", err)
	}

	var goals []*core.Goal
	for _, node := range nodes {
		goal := &core.Goal{
			ID:          node.ID,
			Title:       extractString(node.Data, "title"),
			Description: extractString(node.Data, "description"),
			Status:      extractString(node.Data, "status"),
			CreatedAt:   node.CreatedAt,
			UpdatedAt:   node.UpdatedAt,
		}

		// Extract scope boundaries from data or metadata
		if scope, ok := node.Data["scope_boundaries"].(map[string]interface{}); ok {
			goal.ScopeBoundaries = scope
		}
		if rules, ok := node.Data["rules"].(map[string]interface{}); ok {
			goal.Rules = rules
		}
		if operatorID, ok := node.Data["operator_id"].(string); ok {
			goal.OperatorID = operatorID
		}

		// Only include non-completed goals
		if goal.Status != "completed" && goal.Status != "failed" {
			goals = append(goals, goal)
		}
	}

	return goals, nil
}

// isGoalComplete checks if a goal has all its intents completed
func (a *Agent) isGoalComplete(ctx context.Context, goal *core.Goal) bool {
	// Check if goal status is already completed
	if goal.Status == "completed" || goal.Status == "failed" {
		return true
	}

	// Query intents for this goal
	filters := map[string]interface{}{
		"type":    "intent",
		"goal_id": goal.ID,
	}

	nodes, err := a.GraphClient.QueryNodes(ctx, filters, 100, 0)
	if err != nil {
		a.Logger.WithError(err).WithField("goal_id", goal.ID).Warn("Failed to check goal completion")
		return false
	}

	// If there are no intents, the goal is not complete
	if len(nodes) == 0 {
		return false
	}

	// Check if any intent is not completed
	for _, node := range nodes {
		intent := &core.Intent{
			ID:     node.ID,
			Status: extractString(node.Data, "status"),
		}
		if intent.Status != "completed" && intent.Status != "skipped" {
			return false
		}
	}

	return true
}

// checkStopConditions checks if any stop conditions have been met
func (a *Agent) checkStopConditions() bool {
	// Check max total cycles
	if a.config.MaxTotalCycles > 0 && a.cycleCount >= int64(a.config.MaxTotalCycles) {
		a.Logger.WithFields(logrus.Fields{
			"total_cycles": a.cycleCount,
			"max_cycles":   a.config.MaxTotalCycles,
		}).Info("Stop condition met: max total cycles reached")
		return true
	}

	// Check max total cost
	if a.config.MaxTotalCost > 0 && a.totalCost >= a.config.MaxTotalCost {
		a.Logger.WithFields(logrus.Fields{
			"total_cost": a.totalCost,
			"max_cost":   a.config.MaxTotalCost,
		}).Info("Stop condition met: max total cost reached")
		return true
	}

	// Check max token count
	if a.config.MaxTokenCount > 0 && a.totalTokenCount >= a.config.MaxTokenCount {
		a.Logger.WithFields(logrus.Fields{
			"total_tokens": a.totalTokenCount,
			"max_tokens":   a.config.MaxTokenCount,
		}).Info("Stop condition met: max token count reached")
		return true
	}

	return false
}

// CreateIntentsForGoal creates intents from a goal. It takes a.mu, so
// callers that already hold the lock (the planning cycle) must use
// createIntentsForGoalLocked instead.
func (a *Agent) CreateIntentsForGoal(ctx context.Context, goal *core.Goal) ([]*core.Intent, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.createIntentsForGoalLocked(ctx, goal)
}

// createIntentsForGoalLocked is CreateIntentsForGoal without locking. The
// caller MUST hold a.mu.
//
// plan() calls this because it already holds the lock for the whole cycle;
// calling the locking version from there deadlocked the planner the first
// time a goal was ever submitted (Go mutexes are not reentrant).
func (a *Agent) createIntentsForGoalLocked(ctx context.Context, goal *core.Goal) ([]*core.Intent, error) {
	if len(a.activeIntents) >= a.config.MaxActiveIntents {
		return nil, fmt.Errorf("max active intents reached")
	}

	// Prefer a real plan from the model: it reads the goal's own words and
	// picks an ordered set of known step types, instead of matching keywords
	// in the title. The keyword rules remain as the fallback for when no
	// model is configured, the call fails, or it returns nothing usable, so
	// planning is never worse than before.
	if a.config.LLMConfig.Enabled && a.LLMClient != nil {
		intents, err := a.createIntentsLLM(ctx, goal)
		if err != nil {
			a.Logger.WithError(err).WithField("goal_id", goal.ID).
				Warn("LLM planning failed; falling back to keyword rules")
		} else if len(intents) == 0 {
			a.Logger.WithField("goal_id", goal.ID).
				Warn("LLM planning returned no usable steps; falling back to keyword rules")
		} else {
			intents = a.ensureBaselineSteps(goal, intents)
			a.Logger.WithFields(logrus.Fields{
				"goal_id": goal.ID,
				"steps":   len(intents),
			}).Info("Planner built an LLM plan")
			return a.finalizeAndStore(ctx, intents), nil
		}
	}

	ruleIntents, err := a.createIntentsRuleBased(ctx, goal)
	if err != nil {
		return nil, err
	}
	return a.ensureBaselineSteps(goal, ruleIntents), nil
}

// ensureBaselineSteps guarantees that every goal runs a Credential Audit,
// whatever the model or the keyword rules chose. That step carries not just
// the default-password probe but the unauthenticated-service checks (MQTT
// anonymous, SMB null session, telnet no-auth), so a plan that lists only
// enumeration and exploitation still gets the access probing a real audit
// needs. It appends the step only when it is missing.
func (a *Agent) ensureBaselineSteps(goal *core.Goal, intents []*core.Intent) []*core.Intent {
	// Priority 1 so the audit sorts to the front of the batch and survives
	// the per-cycle cap in finalizeAndStore. A credential audit already in
	// the plan is BOOSTED to priority 1 too: the model often scheduled it
	// last, where the cap then dropped it, so the access probing never ran.
	for _, in := range intents {
		if extractString(in.Parameters, "type") == "credential_audit" {
			in.Priority = 1
			return intents
		}
	}
	target := extractString(goal.ScopeBoundaries, "target")
	targetType := extractString(goal.ScopeBoundaries, "target_type")
	if targetType != "ip" && targetType != "domain" {
		return intents // credential audit only supports ip/domain targets
	}
	audit := createIntent(goal.ID, "Credential Audit",
		fmt.Sprintf("Probe default credentials and unauthenticated service access on %s", target),
		1, target, targetType)
	return append(intents, audit)
}

// allowedIntentTypes are the step types a Worker knows how to run (see the
// worker's mapIntentToCommand). The model must choose only from these; any
// other type is dropped so the plan stays runnable.
// The workflow follows: Goal Breakdown → Recon & Defense Probing → Tool Selection →
// Evidence Evaluation & Re-planning → Retry & Pivot Loop → Completion/Stop
var allowedIntentTypes = map[string]string{
	// Phase 1: Reconnaissance
	"network_enumeration": "Network Enumeration",
	"service_enumeration": "Service Enumeration",
	"web_recon":           "Web Reconnaissance",
	"defense_probe":       "Defense Probing",
	// Phase 2: Scanning & Assessment
	"vulnerability_scan": "Vulnerability Scan",
	"web_testing":        "Web Testing",
	"exposure_audit":     "Exposure Audit",
	// Phase 3: Access
	"credential_audit": "Credential Audit",
	"access_attempt":   "Access Attempt",
	// Phase 4: Discovery (Post-exploitation)
	"lateral_movement": "Lateral Movement",
	"collection":       "Collection",
	// Phase 5: Exploitation (act on findings)
	"general_assessment": "General Assessment",
	"database_exploit":   "Database Exploitation",
	"ssh_exploit":        "SSH Exploitation",
	"service_exploit":    "Service Exploitation",
}

// llmPlanStep is one step the model returns.
type llmPlanStep struct {
	Type        string `json:"type"`
	Priority    int    `json:"priority"`
	Description string `json:"description"`
}

// createIntentsLLM asks the model to break the goal into an ordered plan
// drawn only from the known step types. The model never writes commands: it
// only selects step types, and the Worker builds the actual tool command for
// each. Returns an error on a transport/parse failure; returns an empty slice
// (no error) when the model answered but named no valid steps, so the caller
// can fall back.
func (a *Agent) createIntentsLLM(ctx context.Context, goal *core.Goal) ([]*core.Intent, error) {
	targetType := extractString(goal.ScopeBoundaries, "target_type")
	target := extractString(goal.ScopeBoundaries, "target")

	types := make([]string, 0, len(allowedIntentTypes))
	for t := range allowedIntentTypes {
		types = append(types, t)
	}
	sort.Strings(types)

	system := "You are the planning stage of an authorized penetration-testing " +
		"harness. Break the operator's goal into an ordered plan of concrete " +
		"steps. Choose ONLY from this exact list of step types:\n- " +
		strings.Join(types, "\n- ") +
		"\nReturn ONLY a JSON array, no prose, each element " +
		`{"type":"<one of the list>","priority":<1=first>,"description":"<short>"}. ` +
		"Order the steps the way a tester would run them (recon before exploitation). " +
		"Use each type at most once. Do not invent step types and do not write shell commands."

	user := fmt.Sprintf("Goal: %s\nTarget: %s\nTarget type: %s\nReturn the JSON plan.",
		goal.Title, target, targetType)

	maxTokens := a.config.LLMConfig.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 512
	}
	resp, err := a.LLMClient.SendRequest(ctx, core.LLMRequest{
		Messages: []core.LLMMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: a.config.LLMConfig.Temperature,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("llm request failed: %w", err)
	}
	if resp == nil || strings.TrimSpace(resp.Content) == "" {
		return nil, fmt.Errorf("llm returned empty content")
	}

	steps, err := parsePlanSteps(resp.Content)
	if err != nil {
		return nil, fmt.Errorf("could not parse plan: %w", err)
	}

	// Build intents from valid, de-duplicated steps, preserving model order.
	seen := make(map[string]bool)
	var intents []*core.Intent
	for _, s := range steps {
		t := strings.ToLower(strings.TrimSpace(s.Type))
		title, ok := allowedIntentTypes[t]
		if !ok || seen[t] {
			continue
		}
		seen[t] = true
		priority := s.Priority
		if priority <= 0 {
			priority = len(intents) + 1
		}
		desc := strings.TrimSpace(s.Description)
		if desc == "" {
			desc = fmt.Sprintf("%s on %s", title, target)
		}
		intents = append(intents, createIntent(goal.ID, title, desc, priority, target, targetType))
	}

	return intents, nil
}

// planStepWrapper matches the object shapes a model may wrap the array in,
// e.g. {"plan":[...]} or {"steps":[...]}.
type planStepWrapper struct {
	Plan    []llmPlanStep `json:"plan"`
	Steps   []llmPlanStep `json:"steps"`
	Intents []llmPlanStep `json:"intents"`
	Tasks   []llmPlanStep `json:"tasks"`
}

// jsonObjectRe matches a single flat JSON object (no nested braces), which is
// what each plan step is. Used to recover a bare sequence of objects.
var jsonObjectRe = regexp.MustCompile(`\{[^{}]*\}`)

// parsePlanSteps extracts the plan steps from a model reply. It tolerates
// ```json fences and surrounding prose, and accepts three shapes, because
// ministral-8b does not reliably return a bare array:
//  1. a JSON array:                 [ {...}, {...} ]
//  2. an object wrapping the array: {"plan":[ {...} ]}
//  3. a bare sequence of objects:   {...}\n{...}  (no array brackets)
func parsePlanSteps(content string) ([]llmPlanStep, error) {
	cleaned := strings.NewReplacer("```json", "", "```JSON", "", "```", "").Replace(content)

	// 1. A JSON array, possibly surrounded by prose.
	if start := strings.Index(cleaned, "["); start >= 0 {
		if end := strings.LastIndex(cleaned, "]"); end > start {
			var steps []llmPlanStep
			if err := json.Unmarshal([]byte(cleaned[start:end+1]), &steps); err == nil && len(steps) > 0 {
				return steps, nil
			}
		}
	}

	// 2. An object that wraps the array, e.g. {"plan":[...]}.
	if start := strings.Index(cleaned, "{"); start >= 0 {
		if end := strings.LastIndex(cleaned, "}"); end > start {
			var w planStepWrapper
			if err := json.Unmarshal([]byte(cleaned[start:end+1]), &w); err == nil {
				for _, s := range [][]llmPlanStep{w.Plan, w.Steps, w.Intents, w.Tasks} {
					if len(s) > 0 {
						return s, nil
					}
				}
			}
		}
	}

	// 3. A bare sequence of flat objects with no array brackets.
	var steps []llmPlanStep
	for _, m := range jsonObjectRe.FindAllString(cleaned, -1) {
		var s llmPlanStep
		if err := json.Unmarshal([]byte(m), &s); err == nil && strings.TrimSpace(s.Type) != "" {
			steps = append(steps, s)
		}
	}
	if len(steps) > 0 {
		return steps, nil
	}

	return nil, fmt.Errorf("no JSON plan found in reply")
}

// createIntentsRuleBased creates intents using predefined rules
func (a *Agent) createIntentsRuleBased(ctx context.Context, goal *core.Goal) ([]*core.Intent, error) {
	var intents []*core.Intent

	// Extract target type from scope
	targetType := extractString(goal.ScopeBoundaries, "target_type")
	target := extractString(goal.ScopeBoundaries, "target")

	// Create intents based on goal title and target type
	titleLower := strings.ToLower(goal.Title)

	// Rule 1: Vulnerability scan
	if strings.Contains(titleLower, "scan") || strings.Contains(titleLower, "vulnerability") {
		intent := createIntent(goal.ID, "Vulnerability Scan",
			fmt.Sprintf("Perform vulnerability scan on %s", target), 1, target, targetType)
		intents = append(intents, intent)
	}

	// Rule 2: Network enumeration
	if strings.Contains(titleLower, "enumerat") || strings.Contains(titleLower, "discover") {
		intent := createIntent(goal.ID, "Network Enumeration",
			fmt.Sprintf("Enumerate network services on %s", target), 1, target, targetType)
		intents = append(intents, intent)
	}

	// Rule 3: Service enumeration
	if strings.Contains(titleLower, "service") || strings.Contains(titleLower, "port") {
		intent := createIntent(goal.ID, "Service Enumeration",
			fmt.Sprintf("Enumerate services and ports on %s", target), 2, target, targetType)
		intents = append(intents, intent)
	}

	// Rule 4: Web application testing
	if strings.Contains(titleLower, "web") || strings.Contains(titleLower, "application") || targetType == "url" {
		intent := createIntent(goal.ID, "Web Testing",
			fmt.Sprintf("Test web application at %s", target), 2, target, targetType)
		intents = append(intents, intent)
	}

	// Rule 5: Exposure audit — which services are open to the network.
	if strings.Contains(titleLower, "expos") || strings.Contains(titleLower, "hole") ||
		strings.Contains(titleLower, "hunt") || strings.Contains(titleLower, "listening") {
		intents = append(intents, createIntent(goal.ID, "Exposure Audit",
			fmt.Sprintf("Check which services on %s are exposed to the network", target), 1, target, targetType))
	}

	// Rule 6: Credential audit — try default/weak logins, one each.
	// Also trigger on "exploit" since exploitation typically requires credentials
	if strings.Contains(titleLower, "credential") || strings.Contains(titleLower, "hole") ||
		strings.Contains(titleLower, "hunt") || strings.Contains(titleLower, "get in") ||
		strings.Contains(titleLower, "login") || strings.Contains(titleLower, "weak") ||
		strings.Contains(titleLower, "exploit") {
		intents = append(intents, createIntent(goal.ID, "Credential Audit",
			fmt.Sprintf("Try default credentials against services on %s", target), 2, target, targetType))
	}

	// A hole hunt also runs the full vulnerability scan.
	if strings.Contains(titleLower, "hole") || strings.Contains(titleLower, "hunt") {
		intents = append(intents, createIntent(goal.ID, "Vulnerability Scan",
			fmt.Sprintf("Perform vulnerability scan on %s", target), 1, target, targetType))
	}

	// Rule 5: Default intent if no specific rules matched
	if len(intents) == 0 {
		intent := createIntent(goal.ID, "General Assessment",
			fmt.Sprintf("Perform general security assessment on %s", target), 1, target, targetType)
		intents = append(intents, intent)
	}

	return a.finalizeAndStore(ctx, intents), nil
}

// finalizeAndStore sorts intents by priority, stamps a retry counter, caps
// the batch to MaxIntentsPerCycle, and writes each to the graph. Shared by
// the rule-based and LLM planning paths so they persist identically.
func (a *Agent) finalizeAndStore(ctx context.Context, intents []*core.Intent) []*core.Intent {
	// Sort intents by priority
	sort.Slice(intents, func(i, j int) bool {
		return intents[i].Priority < intents[j].Priority
	})

	// Add retry count to parameters for tracking
	for _, intent := range intents {
		if intent.Parameters == nil {
			intent.Parameters = make(map[string]interface{})
		}
		intent.Parameters["retry_count"] = 0
	}

	// Limit to max intents per cycle
	if len(intents) > a.config.MaxIntentsPerCycle {
		intents = intents[:a.config.MaxIntentsPerCycle]
	}

	// Store intents in the graph
	for i := range intents {
		intent := intents[i]
		intentNode := &core.Node{
			ID:   intent.ID,
			Type: string(core.NodeTypeIntent),
			Data: map[string]interface{}{
				"goal_id":     intent.GoalID,
				"title":       intent.Title,
				"description": intent.Description,
				"priority":    intent.Priority,
				"status":      intent.Status,
				"parameters":  intent.Parameters,
				"created_at":  intent.CreatedAt.Format(time.RFC3339),
				"updated_at":  intent.UpdatedAt.Format(time.RFC3339),
			},
		}
		if err := a.storeIntent(ctx, intentNode); err != nil {
			a.Logger.WithError(err).WithField("intent_id", intent.ID).Warn("Failed to store intent")
		} else {
			// Update intent ID to match the database-generated ID from storeIntent
			intent.ID = intentNode.ID
			intents[i] = intent
		}
	}

	return intents
}

// intentTypeForTitle resolves a human title (e.g. "Database Exploitation")
// back to the canonical worker intent type (e.g. "database_exploit") using
// allowedIntentTypes as the single source of truth. Slugifying the title is
// only a last-resort fallback: it breaks for titles whose slug differs from
// the key (e.g. "Database Exploitation" -> "database_exploitation", which no
// worker handles), which previously made every exploit step error out.
func intentTypeForTitle(title string) string {
	for key, t := range allowedIntentTypes {
		if t == title {
			return key
		}
	}
	return strings.ToLower(strings.ReplaceAll(title, " ", "_"))
}

// createIntent creates a new intent with common fields
func createIntent(goalID, title, description string, priority int, target, targetType string) *core.Intent {
	return &core.Intent{
		ID:          uuid.New().String(),
		GoalID:      goalID,
		Title:       title,
		Description: description,
		Priority:    priority,
		Status:      string(core.IntentStatusPending),
		Parameters: map[string]interface{}{
			"type":        intentTypeForTitle(title),
			"target":      target,
			"target_type": targetType,
		},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
}

// storeIntent stores an intent in the knowledge graph
func (a *Agent) storeIntent(ctx context.Context, node *core.Node) error {
	// Create node for intent
	created, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), node.Data)
	if err != nil {
		return fmt.Errorf("failed to create intent node: %w", err)
	}
	// The graph assigns its own id; adopt it so the edge below targets the
	// node that was actually stored, not the local pre-generated id.
	node.ID = created.ID

	// Create edge from goal to intent
	goalNode, err := a.GraphClient.GetNode(ctx, node.Data["goal_id"].(string))
	if err != nil {
		return fmt.Errorf("failed to get goal node: %w", err)
	}
	if goalNode == nil {
		return fmt.Errorf("goal node not found")
	}

	_, err = a.GraphClient.CreateEdge(ctx, goalNode.ID, created.ID, string(core.EdgeTypeContains), map[string]interface{}{
		"relationship": "goal_to_intent",
	})
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to create edge from goal to intent")
		// Don't return error, intent was still created
	}

	return nil
}

// notifyWorkers notifies worker agents that new intents are available
func (a *Agent) notifyWorkers(ctx context.Context, intents []*core.Intent) {
	// Send message to all worker agents
	msg := core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypeWorker,
		Type:      string(core.MessageTypeIntentCreated),
		Payload:   intents,
		Timestamp: time.Now(),
	}

	if err := a.SendMessage(msg); err != nil {
		a.Logger.WithError(err).Warn("Failed to notify workers")
	}
}

// createExploitIntentsFromFindings scans the knowledge graph for credential
// findings from completed audit steps and creates exploit intents to use them.
// This implements the "use the hole" functionality by chaining exploit steps
// after audit steps. It also implements AI learning by trying discovered
// credentials on ALL targets with the same service type (cross-target sharing).
func (a *Agent) createExploitIntentsFromFindings(ctx context.Context) {
	// Don't create exploit intents if we've reached max active intents
	if len(a.activeIntents) >= a.config.MaxActiveIntents {
		return
	}

	// Query for ALL credential nodes (both exploited and not) to implement learning
	allCredNodes, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{
			"type": string(core.NodeTypeCredential),
		}, 100, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to query for credentials")
		return
	}

	// Separate into exploited and unexploited for logging
	var unexploitedCreds []*core.Node
	var exploitedCreds []*core.Node
	for _, credNode := range allCredNodes {
		// Check if the credential has been marked as exploited
		exploited := false
		if e, ok := credNode.Data["exploited"].(bool); ok && e {
			exploited = true
		}
		if eStr, ok := credNode.Data["exploited"].(string); ok && eStr == "true" {
			exploited = true
		}

		if exploited {
			exploitedCreds = append(exploitedCreds, credNode)
		} else {
			unexploitedCreds = append(unexploitedCreds, credNode)
		}
	}

	// For AI learning: Also use successfully exploited credentials
	// If a credential worked once, it's worth trying on other similar targets
	credsToTry := unexploitedCreds
	if a.config.EnableRetryPivot {
		credsToTry = append(credsToTry, exploitedCreds...)
	}

	if len(credsToTry) == 0 {
		return
	}

	// For each credential, try it on the target where it was found,
	// AND on all other targets with the same service type (cross-target learning)
	for _, credNode := range credsToTry {
		originalTarget := extractString(credNode.Data, "target")
		service := extractString(credNode.Data, "service")
		user := extractString(credNode.Data, "user")
		pass := extractString(credNode.Data, "password")
		originalGoalID := extractString(credNode.Data, "goal_id")

		if originalTarget == "" || user == "" || pass == "" {
			a.Logger.Warn("Credential node missing required fields")
			continue
		}

		// Find all goals (we'll filter by target ourselves)
		// Query for all goals - the status filter with array was causing encoding issues
		goals, err := a.GraphClient.QueryNodes(ctx,
			map[string]interface{}{
				"type": "goal",
			}, 100, 0)
		if err != nil {
			a.Logger.WithError(err).Warn("Failed to query for goals")
			continue
		}

		// For AI learning: Try this credential on ALL targets that have the same service
		// This implements the "learn from one, apply to many" pattern
		targetsToExploit := a.findTargetsWithService(ctx, service)

		// Always include the original target
		if !containsString(targetsToExploit, originalTarget) {
			targetsToExploit = append(targetsToExploit, originalTarget)
		}

		// For each target with this service, create an exploit intent
		for _, target := range targetsToExploit {
			// Check if we already have an exploit intent for this target+credential combo
			if a.hasExploitIntentForTarget(ctx, target, user, service) {
				continue
			}

			// Determine which goal to associate this with
			// Try to find a goal for this target, or use the original goal
			goalID := originalGoalID
			for _, g := range goals {
				// Safely extract fields with nil checks
				gID, ok1 := g.Data["id"].(string)
				gTarget, ok2 := g.Data["target"].(string)
				if !ok1 || !ok2 {
					continue
				}
				if gID != originalGoalID && gTarget == target {
					goalID = g.ID
					break
				}
			}

			// Determine which exploit type to use based on service
			intentType := "service_exploit"
			switch strings.ToLower(service) {
			case "postgresql", "postgres", "mysql", "mariadb":
				intentType = "database_exploit"
			case "ssh":
				intentType = "ssh_exploit"
			}

			// Create exploit intent
			intentID := fmt.Sprintf("exploit_%s_%s_%s", goalID, target, user)

			// If this is cross-target learning, mark it as such in the description
			description := fmt.Sprintf("Use discovered credentials (%s:%s) to access %s on %s", user, pass, service, target)
			if target != originalTarget {
				description = fmt.Sprintf("AI Learning: Apply known working credentials (%s:%s from %s) to %s on %s",
					user, pass, originalTarget, service, target)
			}

			intent := &core.Intent{
				ID:          intentID,
				GoalID:      goalID,
				Title:       fmt.Sprintf("Exploit %s credentials on %s", service, target),
				Description: description,
				Priority:    10, // High priority - exploit confirmed vulnerabilities
				Status:      string(core.IntentStatusPending),
				Parameters: map[string]interface{}{
					"target":  target,
					"user":    user,
					"pass":    pass,
					"service": service,
					// The worker reads the step type from Parameters["type"] and
					// the target kind from Parameters["target_type"] (see
					// createTaskFromIntent / mapIntentToCommand). Using
					// "intent_type" here left "type" empty, so every exploit
					// intent died with `unknown intent type: ""`, and omitting
					// target_type made mapDatabaseExploit reject it. Set both.
					"type":        intentType,
					"intent_type": intentType,
					"target_type": "ip",
				},
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}

			// Store the intent in the graph
			intentData := map[string]interface{}{
				"id":          intent.ID,
				"goal_id":     intent.GoalID,
				"title":       intent.Title,
				"description": intent.Description,
				"priority":    intent.Priority,
				"status":      intent.Status,
				"parameters":  intent.Parameters,
				"type":        "intent",
				"intent_type": intentType,
				"created_at":  intent.CreatedAt.Format(time.RFC3339),
				"updated_at":  intent.UpdatedAt.Format(time.RFC3339),
			}
			if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), intentData); err != nil {
				a.Logger.WithError(err).Warn("Failed to create exploit intent")
				continue
			}

			// Mark the credential as exploited
			credNode.Data["exploited"] = true
			credNode.Data["exploited_at"] = time.Now().Format(time.RFC3339)
			credNode.Data["exploit_intent_id"] = intent.ID
			if _, err := a.GraphClient.UpdateNode(ctx, credNode.ID, credNode.Data); err != nil {
				a.Logger.WithError(err).Warn("Failed to mark credential as exploited")
				// Don't fail - the intent was created
			}

			// Add to active intents tracking
			a.activeIntents[intent.ID] = intent
			a.Logger.WithFields(logrus.Fields{
				"intent_id": intent.ID,
				"goal_id":   intent.GoalID,
				"target":    target,
				"service":   service,
				"user":      user,
			}).Info("Created exploit intent for discovered credentials")

			// Notify workers about the new exploit intent
			a.notifyWorkers(ctx, []*core.Intent{intent})

			// For cross-target learning, also log when we're applying known credentials
			if target != originalTarget {
				a.Logger.WithFields(logrus.Fields{
					"original_target": originalTarget,
					"new_target":      target,
					"service":         service,
					"user":            user,
				}).Info("AI Learning: Applying known credentials to new target")
			}
		}
	}

	// Step 3: Check for successful exploit findings and create follow-up intents
	// This implements the evidence feedback loop: exploitation -> lateral movement -> collection
	a.createFollowupIntentsFromExploits(ctx)
}

// findTargetsWithService returns all targets that have the specified service running
func (a *Agent) findTargetsWithService(ctx context.Context, service string) []string {
	var targets []string

	// Query for findings related to this service
	filters := map[string]interface{}{
		"type": "finding",
	}

	findings, err := a.GraphClient.QueryNodes(ctx, filters, 100, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to query for findings")
		return targets
	}

	// Extract targets from findings that mention the service
	for _, f := range findings {
		// Check description for service mentions
		if desc, ok := f.Data["description"].(string); ok {
			if strings.Contains(strings.ToLower(desc), strings.ToLower(service)) {
				if assets, ok := f.Data["affected_assets"].([]interface{}); ok {
					for _, asset := range assets {
						if assetStr, ok := asset.(string); ok {
							if !containsString(targets, assetStr) {
								targets = append(targets, assetStr)
							}
						}
					}
				}
			}
		}
		// Also check title
		if title, ok := f.Data["title"].(string); ok {
			if strings.Contains(strings.ToLower(title), strings.ToLower(service)) {
				if assets, ok := f.Data["affected_assets"].([]interface{}); ok {
					for _, asset := range assets {
						if assetStr, ok := asset.(string); ok {
							if !containsString(targets, assetStr) {
								targets = append(targets, assetStr)
							}
						}
					}
				}
			}
		}
	}

	return targets
}

// hasExploitIntentForTarget checks if an exploit intent already exists for a target+user+service combination
func (a *Agent) hasExploitIntentForTarget(ctx context.Context, target, user, service string) bool {
	filters := map[string]interface{}{
		"type":   string(core.NodeTypeIntent),
		"target": target,
		"user":   user,
	}

	intents, err := a.GraphClient.QueryNodes(ctx, filters, 100, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to check for existing exploit intents")
		return false
	}

	for _, intent := range intents {
		if intentType, ok := intent.Data["intent_type"].(string); ok {
			if intentType == "database_exploit" || intentType == "ssh_exploit" || intentType == "service_exploit" {
				if svc, ok := intent.Data["service"].(string); ok && svc == service {
					return true
				}
			}
		}
	}

	return false
}

// containsString checks if a string slice contains a specific string
func containsString(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

// createFollowupIntentsFromExploits creates follow-up intents (lateral_movement, collection)
// after successful exploitation based on findings
func (a *Agent) createFollowupIntentsFromExploits(ctx context.Context) {
	// Don't create follow-up intents if we've reached max active intents
	if len(a.activeIntents) >= a.config.MaxActiveIntents {
		return
	}

	// Query for successful exploit findings
	filters := map[string]interface{}{
		"type":     "finding",
		"category": "exploitation",
		"status":   "success",
	}

	findings, err := a.GraphClient.QueryNodes(ctx, filters, 100, 0)
	if err != nil {
		a.Logger.WithError(err).Warn("Failed to query for successful exploit findings")
		return
	}

	if len(findings) == 0 {
		// Also check for completed exploit intents that might not have findings yet
		intents, err := a.GraphClient.QueryNodes(ctx,
			map[string]interface{}{
				"type":   string(core.NodeTypeIntent),
				"status": string(core.IntentStatusCompleted),
				"title":  "Exploit",
			}, 100, 0)
		if err != nil {
			a.Logger.WithError(err).Warn("Failed to query for completed exploit intents")
			return
		}
		findings = intents
	}

	if len(findings) == 0 {
		return
	}

	a.Logger.WithField("count", len(findings)).Info("Found successful exploits, creating follow-up intents")

	// For each successful exploit, create lateral movement and collection intents
	for _, finding := range findings {
		goalID := extractString(finding.Data, "goal_id")
		target := extractString(finding.Data, "target")
		if target == "" {
			target = extractString(finding.Data, "affected_assets")
		}

		if goalID == "" || target == "" {
			continue
		}

		// Check if we already have follow-up intents for this goal
		existingFollowups, err := a.GraphClient.QueryNodes(ctx,
			map[string]interface{}{
				"type":    string(core.NodeTypeIntent),
				"goal_id": goalID,
				"title":   []string{"Lateral Movement", "Collection"},
			}, 100, 0)
		if err != nil {
			a.Logger.WithError(err).Warn("Failed to check for existing follow-up intents")
			continue
		}

		if len(existingFollowups) > 0 {
			continue // Follow-up intents already created
		}

		// Create lateral movement intent
		lmIntentID := fmt.Sprintf("lateral_%s_%s", goalID, target)
		lmIntent := &core.Intent{
			ID:          lmIntentID,
			GoalID:      goalID,
			Title:       fmt.Sprintf("Lateral Movement from %s", target),
			Description: fmt.Sprintf("Move laterally from compromised host %s to discover network neighbors", target),
			Priority:    15, // High priority - post-exploitation
			Status:      string(core.IntentStatusPending),
			Parameters: map[string]interface{}{
				"target":      target,
				"type":        "lateral_movement",
				"target_type": "ip",
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}

		lmIntentData := map[string]interface{}{
			"id":          lmIntent.ID,
			"goal_id":     lmIntent.GoalID,
			"title":       lmIntent.Title,
			"description": lmIntent.Description,
			"priority":    lmIntent.Priority,
			"status":      lmIntent.Status,
			"parameters":  lmIntent.Parameters,
			"type":        "intent",
			"intent_type": "lateral_movement",
			"created_at":  lmIntent.CreatedAt.Format(time.RFC3339),
			"updated_at":  lmIntent.UpdatedAt.Format(time.RFC3339),
		}
		if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), lmIntentData); err != nil {
			a.Logger.WithError(err).Warn("Failed to create lateral movement intent")
		} else {
			a.activeIntents[lmIntent.ID] = lmIntent
			a.Logger.WithFields(logrus.Fields{
				"intent_id": lmIntent.ID,
				"goal_id":   lmIntent.GoalID,
				"target":    target,
			}).Info("Created lateral movement intent after successful exploitation")
		}

		// Create collection intent
		collIntentID := fmt.Sprintf("collection_%s_%s", goalID, target)
		collIntent := &core.Intent{
			ID:          collIntentID,
			GoalID:      goalID,
			Title:       fmt.Sprintf("Collection from %s", target),
			Description: fmt.Sprintf("Collect sensitive data from compromised host %s", target),
			Priority:    15, // High priority - post-exploitation
			Status:      string(core.IntentStatusPending),
			Parameters: map[string]interface{}{
				"target":      target,
				"type":        "collection",
				"target_type": "ip",
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}

		collIntentData := map[string]interface{}{
			"id":          collIntent.ID,
			"goal_id":     collIntent.GoalID,
			"title":       collIntent.Title,
			"description": collIntent.Description,
			"priority":    collIntent.Priority,
			"status":      collIntent.Status,
			"parameters":  collIntent.Parameters,
			"type":        "intent",
			"intent_type": "collection",
			"created_at":  collIntent.CreatedAt.Format(time.RFC3339),
			"updated_at":  collIntent.UpdatedAt.Format(time.RFC3339),
		}
		if _, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeIntent), collIntentData); err != nil {
			a.Logger.WithError(err).Warn("Failed to create collection intent")
		} else {
			a.activeIntents[collIntent.ID] = collIntent
			a.Logger.WithFields(logrus.Fields{
				"intent_id": collIntent.ID,
				"goal_id":   collIntent.GoalID,
				"target":    target,
			}).Info("Created collection intent after successful exploitation")
		}
	}
}

// checkCompletedIntents checks for completed intents and updates goal status
func (a *Agent) checkCompletedIntents(ctx context.Context) {
	// Re-check every goal we are tracking against the graph. A goal closes
	// when all of its intents have finished, regardless of the (stale)
	// in-memory intent statuses that the old code relied on.
	for goalID := range a.activeGoals {
		a.checkGoalCompletion(ctx, goalID)
	}
}

// checkGoalCompletion checks if a goal is complete and updates its status
func (a *Agent) checkGoalCompletion(ctx context.Context, goalID string) {
	goal, exists := a.activeGoals[goalID]
	if !exists {
		return
	}

	status := a.resolveGoal(ctx, goal)
	if status == "" {
		return // work still in flight
	}

	goal.Status = status
	goal.UpdatedAt = time.Now()
	if err := a.updateGoalStatus(ctx, goal); err != nil {
		a.Logger.WithError(err).WithField("goal_id", goalID).Warn("Failed to write goal status")
		return
	}

	// Stop tracking it so we don't re-resolve it every cycle.
	delete(a.activeGoals, goalID)

	a.notifyChat(ctx, goal, "goal_"+status)
	a.Logger.WithFields(logrus.Fields{"goal_id": goalID, "status": status}).Info("Goal resolved")
}

// resolveGoal reads a goal's intents from the graph and returns the terminal
// status it should take: "completed" when every intent finished cleanly,
// "failed" when all intents are terminal but at least one failed, or "" when
// work remains (or the goal has no intents yet).
func (a *Agent) resolveGoal(ctx context.Context, goal *core.Goal) string {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type":    string(core.NodeTypeIntent),
		"goal_id": goal.ID,
	}, 1000, 0)
	if err != nil {
		a.Logger.WithError(err).WithField("goal_id", goal.ID).Warn("Failed to read goal intents")
		return ""
	}
	if len(nodes) == 0 {
		return "" // no intents yet
	}

	anyFailed := false
	for _, n := range nodes {
		switch extractString(n.Data, "status") {
		case string(core.IntentStatusCompleted), "skipped":
		case string(core.IntentStatusFailed):
			anyFailed = true
		default:
			return "" // at least one intent is still running
		}
	}
	if anyFailed {
		return "failed"
	}
	return "completed"
}

// updateGoalStatus updates a goal's status in the knowledge graph
func (a *Agent) updateGoalStatus(ctx context.Context, goal *core.Goal) error {
	// Get existing node
	node, err := a.GraphClient.GetNode(ctx, goal.ID)
	if err != nil {
		return fmt.Errorf("failed to get goal node: %w", err)
	}
	if node == nil {
		return fmt.Errorf("goal node not found")
	}

	// Update status
	node.Data["status"] = goal.Status
	node.Data["updated_at"] = goal.UpdatedAt.Format(time.RFC3339)

	// Update node
	_, err = a.GraphClient.UpdateNode(ctx, goal.ID, node.Data)
	if err != nil {
		return fmt.Errorf("failed to update goal node: %w", err)
	}

	return nil
}

// cleanupCompletedIntents removes completed intents from tracking
func (a *Agent) cleanupCompletedIntents() {
	var toRemove []string
	for _, intent := range a.activeIntents {
		if intent.Status == string(core.IntentStatusCompleted) ||
			intent.Status == string(core.IntentStatusFailed) {
			toRemove = append(toRemove, intent.ID)
			delete(a.assignedIntents, intent.ID)
		}
	}

	for _, intentID := range toRemove {
		delete(a.activeIntents, intentID)
	}

	if len(toRemove) > 0 {
		a.Logger.WithField("count", len(toRemove)).Debug("Cleaned up completed intents")
	}
}

// notifyChat sends a notification to the chat agent
func (a *Agent) notifyChat(ctx context.Context, obj interface{}, status string) {
	msg := core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypeChat,
		Type:      status,
		Payload:   map[string]interface{}{"data": obj, "status": status},
		Timestamp: time.Now(),
	}

	if err := a.SendMessage(msg); err != nil {
		a.Logger.WithError(err).Warn("Failed to notify chat")
	}
}

// getRetryCount extracts retry count from intent parameters
func getRetryCount(params map[string]interface{}) int {
	if params == nil {
		return 0
	}
	if v, ok := params["retry_count"].(int); ok {
		return v
	}
	if v, ok := params["retry_count"].(float64); ok {
		return int(v)
	}
	return 0
}

// extractString extracts a string value from a map
func extractString(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
