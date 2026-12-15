// Package chat implements the Chat Agent for Cozen
// The Chat Agent allows human operators to monitor progress and interact with the system
package chat

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Chat Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config        *Config
	mu            sync.RWMutex
	conversations map[string]*Conversation
	activeGoals   map[string]*core.Goal
	activeIntents map[string]*core.Intent
	activeTasks   map[string]*core.Task
	findings      []*core.Finding
	stopCleanup   core.StopSignal
	stopListen    core.StopSignal
}

// Config holds configuration for the Chat Agent
type Config struct {
	// ConversationTimeout is how long conversations are kept in memory
	ConversationTimeout time.Duration
	// MaxConversations is the maximum number of active conversations
	MaxConversations int
	// LLM configuration for generating responses
	LLMConfig LLMConfig
}

// LLMConfig holds LLM-specific configuration for the Chat Agent
type LLMConfig struct {
	Enabled      bool
	Model        string
	Provider     string
	MaxTokens    int
	Temperature  float64
	SystemPrompt string
	UserPrompt   string
}

// Conversation represents a chat conversation with an operator
type Conversation struct {
	ID           string                 `json:"id"`
	OperatorID   string                 `json:"operator_id"`
	Messages     []*ChatMessage         `json:"messages"`
	ActiveGoalID string                 `json:"active_goal_id,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

// ChatMessage represents a message in a conversation
type ChatMessage struct {
	ID        string                 `json:"id"`
	Role      string                 `json:"role"` // "user", "assistant", "system"
	Content   string                 `json:"content"`
	Timestamp time.Time              `json:"timestamp"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// Summary represents a summary of the current system state
type Summary struct {
	ActiveGoals      int      `json:"active_goals"`
	CompletedGoals   int      `json:"completed_goals"`
	PendingIntents   int      `json:"pending_intents"`
	AssignedIntents  int      `json:"assigned_intents"`
	CompletedIntents int      `json:"completed_intents"`
	RunningTasks     int      `json:"running_tasks"`
	TotalFindings    int      `json:"total_findings"`
	CriticalFindings int      `json:"critical_findings"`
	HighFindings     int      `json:"high_findings"`
	MediumFindings   int      `json:"medium_findings"`
	LowFindings      int      `json:"low_findings"`
	RecentActivity   []string `json:"recent_activity"`
}

// ProgressUpdate represents a progress update for a goal or intent
type ProgressUpdate struct {
	Type      string      `json:"type"` // "goal", "intent", "task"
	ID        string      `json:"id"`
	Title     string      `json:"title"`
	Status    string      `json:"status"`
	Progress  float64     `json:"progress,omitempty"`
	Message   string      `json:"message,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
	Details   interface{} `json:"details,omitempty"`
}

// Hint represents a hint injected by the operator
type Hint struct {
	ID         string                 `json:"id"`
	TargetID   string                 `json:"target_id"`   // goal_id, intent_id, or task_id
	TargetType string                 `json:"target_type"` // "goal", "intent", "task"
	Content    string                 `json:"content"`
	Priority   int                    `json:"priority"` // 1-10
	CreatedAt  time.Time              `json:"created_at"`
	OperatorID string                 `json:"operator_id"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
}

// Reprioritization represents a manual reprioritization request
type Reprioritization struct {
	ID          string    `json:"id"`
	TargetID    string    `json:"target_id"`
	TargetType  string    `json:"target_type"`  // "intent", "task"
	NewPriority int       `json:"new_priority"` // 1-10
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"created_at"`
	OperatorID  string    `json:"operator_id"`
}

// NewAgent creates a new Chat Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}

	// Apply defaults for zero/empty values
	if config.ConversationTimeout <= 0 {
		config.ConversationTimeout = 1 * time.Hour
	}
	if config.MaxConversations <= 0 {
		config.MaxConversations = 10
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypeChat, graphClient, llmClient, map[string]interface{}{
			"conversation_timeout": config.ConversationTimeout,
			"max_conversations":    config.MaxConversations,
		}),
		config:        config,
		conversations: make(map[string]*Conversation),
		activeGoals:   make(map[string]*core.Goal),
		activeIntents: make(map[string]*core.Intent),
		activeTasks:   make(map[string]*core.Task),
		findings:      make([]*core.Finding, 0),
	}

	return agent
}

// Start starts the Chat Agent's main processing loop
func (a *Agent) Start(ctx context.Context) error {
	a.SetStatus(core.AgentStatusRunning)
	a.Logger.Info("Chat Agent started")

	// Arm gives each run a fresh stop channel, so an agent that was stopped
	// can be started again. The old code reused a closed channel.
	cleanupStop := a.stopCleanup.Arm()
	listenStop := a.stopListen.Arm()

	// Start cleanup goroutine for old conversations
	go a.cleanupConversations(ctx, cleanupStop)

	// Start listening for updates from other agents
	go a.listenForUpdates(ctx, listenStop)

	// Call parent Start to handle incoming messages
	return a.BaseAgent.Start(ctx)
}

// cleanupConversations periodically cleans up old conversations
func (a *Agent) cleanupConversations(ctx context.Context, stopChan <-chan struct{}) {
	ticker := time.NewTicker(a.config.ConversationTimeout / 2)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-stopChan:
			return
		case <-ticker.C:
			a.mu.Lock()
			now := time.Now()
			for id, conv := range a.conversations {
				if now.Sub(conv.UpdatedAt) > a.config.ConversationTimeout {
					delete(a.conversations, id)
					a.Logger.WithField("conversation_id", id).Debug("Cleaned up old conversation")
				}
			}
			a.mu.Unlock()
		}
	}
}

// listenForUpdates listens for status updates from other agents
func (a *Agent) listenForUpdates(ctx context.Context, stopChan <-chan struct{}) {
	// This would be connected to the message bus in the real implementation
	// For now, we'll update our state when messages arrive
	select {
	case <-ctx.Done():
		return
	case <-stopChan:
		return
	}
}

// Stop stops the Chat Agent
func (a *Agent) Stop(ctx context.Context) error {
	// Fire is safe to call twice; close() panicked and killed the process.
	a.stopCleanup.Fire()
	a.stopListen.Fire()
	return a.BaseAgent.Stop(ctx)
}

// CreateConversation creates a new conversation for an operator
func (a *Agent) CreateConversation(ctx context.Context, operatorID string) (*Conversation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Check if we've reached max conversations
	if len(a.conversations) >= a.config.MaxConversations {
		return nil, fmt.Errorf("maximum conversations reached (%d)", a.config.MaxConversations)
	}

	conv := &Conversation{
		ID:         uuid.New().String(),
		OperatorID: operatorID,
		Messages:   make([]*ChatMessage, 0),
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		Metadata:   make(map[string]interface{}),
	}

	a.conversations[conv.ID] = conv
	a.Logger.WithFields(logrus.Fields{
		"conversation_id": conv.ID,
		"operator_id":     operatorID,
	}).Info("Created new conversation")

	return conv, nil
}

// GetConversation retrieves a conversation by ID
func (a *Agent) GetConversation(ctx context.Context, conversationID string) (*Conversation, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	conv, exists := a.conversations[conversationID]
	if !exists {
		return nil, fmt.Errorf("conversation not found: %s", conversationID)
	}
	return conv, nil
}

// ListConversations lists all active conversations for an operator
func (a *Agent) ListConversations(ctx context.Context, operatorID string) []*Conversation {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var result []*Conversation
	for _, conv := range a.conversations {
		if conv.OperatorID == operatorID {
			result = append(result, conv)
		}
	}
	return result
}

// AddMessage adds a message to a conversation
func (a *Agent) AddMessage(ctx context.Context, conversationID, role, content string) (*ChatMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	conv, exists := a.conversations[conversationID]
	if !exists {
		return nil, fmt.Errorf("conversation not found: %s", conversationID)
	}

	msg := &ChatMessage{
		ID:        uuid.New().String(),
		Role:      role,
		Content:   content,
		Timestamp: time.Now(),
		Metadata:  make(map[string]interface{}),
	}

	conv.Messages = append(conv.Messages, msg)
	conv.UpdatedAt = time.Now()

	a.Logger.WithFields(logrus.Fields{
		"conversation_id": conversationID,
		"role":            role,
		"message_id":      msg.ID,
	}).Debug("Added message to conversation")

	return msg, nil
}

// GetSystemSummary returns a summary of the current system state
func (a *Agent) GetSystemSummary(ctx context.Context) (*Summary, error) {
	// Count from the graph so the summary reflects the whole harness, not
	// only what this chat agent happened to cache in memory.
	countByStatus := func(nodeType string) map[string]int {
		counts := map[string]int{}
		nodes, err := a.GraphClient.QueryNodes(ctx,
			map[string]interface{}{"type": nodeType}, 5000, 0)
		if err != nil {
			return counts
		}
		for _, n := range nodes {
			counts[extractString(n.Data, "status")]++
		}
		return counts
	}

	goalCounts := countByStatus(string(core.NodeTypeGoal))
	activeGoals := 0
	completedGoals := goalCounts["completed"]
	for status, n := range goalCounts {
		if status != "completed" && status != "failed" {
			activeGoals += n
		}
	}

	intentCounts := countByStatus(string(core.NodeTypeIntent))
	pendingIntents := intentCounts[string(core.IntentStatusPending)]
	assignedIntents := intentCounts[string(core.IntentStatusAssigned)]
	completedIntents := intentCounts[string(core.IntentStatusCompleted)]

	taskCounts := countByStatus(string(core.NodeTypeTask))
	runningTasks := taskCounts["in_progress"] + taskCounts["pending"] +
		taskCounts["assigned"] + taskCounts["running"]

	// Count findings by severity (from the graph).
	criticalFindings, highFindings, mediumFindings, lowFindings := 0, 0, 0, 0
	totalFindings := 0
	if findings, err := a.GetFindings(ctx, map[string]string{}); err == nil {
		totalFindings = len(findings)
		for _, finding := range findings {
			switch finding.Severity {
			case "critical":
				criticalFindings++
			case "high":
				highFindings++
			case "medium":
				mediumFindings++
			case "low", "info":
				lowFindings++
			}
		}
	}

	a.mu.RLock()
	recentActivity := a.getRecentActivity(5)
	a.mu.RUnlock()

	return &Summary{
		ActiveGoals:      activeGoals,
		CompletedGoals:   completedGoals,
		PendingIntents:   pendingIntents,
		AssignedIntents:  assignedIntents,
		CompletedIntents: completedIntents,
		RunningTasks:     runningTasks,
		TotalFindings:    totalFindings,
		CriticalFindings: criticalFindings,
		HighFindings:     highFindings,
		MediumFindings:   mediumFindings,
		LowFindings:      lowFindings,
		RecentActivity:   recentActivity,
	}, nil
}

// getRecentActivity returns recent activity messages from the knowledge graph
func (a *Agent) getRecentActivity(count int) []string {
	ctx := context.Background()
	var activities []string

	// Query recent goals
	goals, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": "goal"}, count, 0)
	if err == nil {
		for _, g := range goals {
			if title, ok := g.Data["title"].(string); ok {
				if status, ok := g.Data["status"].(string); ok {
					activities = append(activities, fmt.Sprintf("Goal '%s' - %s", title, status))
				}
			}
		}
	}

	// Query recent findings
	findings, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": "finding"}, count, 0)
	if err == nil {
		for _, f := range findings {
			if title, ok := f.Data["title"].(string); ok {
				if sev, ok := f.Data["severity"].(string); ok {
					activities = append(activities, fmt.Sprintf("Found %s - %s", sev, title))
				}
			}
		}
	}

	// Query recent intents
	intents, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": "intent"}, count, 0)
	if err == nil {
		for _, i := range intents {
			if title, ok := i.Data["title"].(string); ok {
				if status, ok := i.Data["status"].(string); ok {
					activities = append(activities, fmt.Sprintf("Intent '%s' - %s", title, status))
				}
			}
		}
	}

	// If we still don't have enough, add system messages
	if len(activities) < count {
		activities = append(activities, "System initialized")
		activities = append(activities, "Ready for operator input")
	}

	// Return at most count items
	if len(activities) > count {
		activities = activities[:count]
	}

	return activities
}

// GetGoalProgress returns progress for a specific goal
func (a *Agent) GetGoalProgress(ctx context.Context, goalID string) ([]*ProgressUpdate, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	var updates []*ProgressUpdate

	// Add goal status
	if goal, exists := a.activeGoals[goalID]; exists {
		updates = append(updates, &ProgressUpdate{
			Type:      "goal",
			ID:        goal.ID,
			Title:     goal.Title,
			Status:    goal.Status,
			Progress:  a.calculateGoalProgress(goalID),
			Timestamp: goal.UpdatedAt,
		})
	}

	// Add intent progress for this goal
	for _, intent := range a.activeIntents {
		if intent.GoalID == goalID {
			updates = append(updates, &ProgressUpdate{
				Type:      "intent",
				ID:        intent.ID,
				Title:     intent.Title,
				Status:    intent.Status,
				Timestamp: intent.UpdatedAt,
			})
		}
	}

	// Add task progress for this goal's intents
	for _, task := range a.activeTasks {
		if intent, exists := a.activeIntents[task.IntentID]; exists {
			if intent.GoalID == goalID {
				updates = append(updates, &ProgressUpdate{
					Type:      "task",
					ID:        task.ID,
					Title:     task.Type,
					Status:    task.Status,
					Timestamp: task.UpdatedAt,
				})
			}
		}
	}

	return updates, nil
}

// calculateGoalProgress calculates the completion percentage for a goal
func (a *Agent) calculateGoalProgress(goalID string) float64 {
	totalIntents := 0
	completedIntents := 0

	for _, intent := range a.activeIntents {
		if intent.GoalID == goalID {
			totalIntents++
			if intent.Status == string(core.IntentStatusCompleted) {
				completedIntents++
			}
		}
	}

	if totalIntents == 0 {
		return 0
	}
	return float64(completedIntents) / float64(totalIntents) * 100
}

// InjectHint injects a hint for a specific target
func (a *Agent) InjectHint(ctx context.Context, operatorID, targetID, targetType, content string, priority int) (*Hint, error) {
	if priority < 1 || priority > 10 {
		return nil, fmt.Errorf("priority must be between 1 and 10")
	}

	hint := &Hint{
		ID:         uuid.New().String(),
		TargetID:   targetID,
		TargetType: targetType,
		Content:    content,
		Priority:   priority,
		CreatedAt:  time.Now(),
		OperatorID: operatorID,
		Metadata:   make(map[string]interface{}),
	}

	// Store hint in graph
	if err := a.storeHint(ctx, hint); err != nil {
		return nil, fmt.Errorf("failed to store hint: %w", err)
	}

	a.Logger.WithFields(logrus.Fields{
		"hint_id":     hint.ID,
		"target_id":   targetID,
		"target_type": targetType,
		"priority":    priority,
	}).Info("Hint injected")

	// Broadcast hint to relevant agents
	if err := a.broadcastHint(ctx, hint); err != nil {
		a.Logger.WithError(err).Warn("Failed to broadcast hint")
	}

	return hint, nil
}

// storeHint stores a hint in the knowledge graph
func (a *Agent) storeHint(ctx context.Context, hint *Hint) error {
	data := map[string]interface{}{
		"hint_id":     hint.ID,
		"target_id":   hint.TargetID,
		"target_type": hint.TargetType,
		"content":     hint.Content,
		"priority":    hint.Priority,
		"operator_id": hint.OperatorID,
		"created_at":  hint.CreatedAt.Format(time.RFC3339),
	}

	_, err := a.GraphClient.CreateNode(ctx, "hint", data)
	return err
}

// broadcastHint broadcasts a hint to relevant agents
func (a *Agent) broadcastHint(ctx context.Context, hint *Hint) error {
	// Create a message for the hint
	msg := core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypePlanner,
		Type:      string(core.MessageTypeChatInput),
		Payload:   hint,
		Timestamp: time.Now(),
	}

	// Send message via message bus (would be implemented in real system)
	a.Logger.WithField("hint_id", hint.ID).Debug("Broadcasting hint")

	// Also notify specific agents based on target type
	switch hint.TargetType {
	case "goal":
		// Notify planner to consider the hint in planning
		msg.To = core.AgentTypePlanner
	case "intent":
		// Notify workers to consider the hint in execution
		msg.To = core.AgentTypeWorker
	case "task":
		// Notify workers to consider the hint in task execution
		msg.To = core.AgentTypeWorker
	}

	// Log the message
	a.Logger.WithFields(logrus.Fields{
		"message_id": msg.ID,
		"to":         msg.To,
		"type":       msg.Type,
	}).Debug("Sending hint message")

	return nil
}

// Reprioritize manually reprioritizes an intent or task
func (a *Agent) Reprioritize(ctx context.Context, operatorID, targetID, targetType string, newPriority int, reason string) (*Reprioritization, error) {
	if newPriority < 1 || newPriority > 10 {
		return nil, fmt.Errorf("priority must be between 1 and 10")
	}

	if targetType != "intent" && targetType != "task" {
		return nil, fmt.Errorf("target_type must be 'intent' or 'task'")
	}

	reprioritization := &Reprioritization{
		ID:          uuid.New().String(),
		TargetID:    targetID,
		TargetType:  targetType,
		NewPriority: newPriority,
		Reason:      reason,
		CreatedAt:   time.Now(),
		OperatorID:  operatorID,
	}

	// Update the target in our local state
	a.mu.Lock()
	if targetType == "intent" {
		if intent, exists := a.activeIntents[targetID]; exists {
			intent.Priority = newPriority
			// Try to update in graph (may fail if intent not in graph yet)
			if err := a.updateIntentPriority(ctx, targetID, newPriority); err != nil {
				a.Logger.WithError(err).Debug("Failed to update intent priority in graph")
				// Continue anyway - we've updated the local state
			}
		}
	} else {
		if _, exists := a.activeTasks[targetID]; exists {
			// Note: Task priority is derived from intent, so we might need to update intent
			// For now, just log the reprioritization
			if err := a.updateTaskMetadata(ctx, targetID, map[string]interface{}{
				"manual_priority_override": newPriority,
				"manual_priority_reason":   reason,
			}); err != nil {
				a.Logger.WithError(err).Debug("Failed to update task metadata in graph")
				// Continue anyway - we've logged the reprioritization
			}
		}
	}
	a.mu.Unlock()

	// Broadcast reprioritization to relevant agents
	if err := a.broadcastReprioritization(ctx, reprioritization); err != nil {
		a.Logger.WithError(err).Warn("Failed to broadcast reprioritization")
	}

	a.Logger.WithFields(logrus.Fields{
		"reprioritization_id": reprioritization.ID,
		"target_id":           targetID,
		"target_type":         targetType,
		"new_priority":        newPriority,
		"reason":              reason,
	}).Info("Reprioritization applied")

	return reprioritization, nil
}

// updateIntentPriority updates intent priority in the graph
func (a *Agent) updateIntentPriority(ctx context.Context, intentID string, priority int) error {
	intentNode, err := a.GraphClient.GetNode(ctx, intentID)
	if err != nil {
		return err
	}

	if intentNode == nil {
		return fmt.Errorf("intent not found: %s", intentID)
	}

	intentNode.Data["priority"] = priority
	intentNode.Data["updated_at"] = time.Now().Format(time.RFC3339)

	_, err = a.GraphClient.UpdateNode(ctx, intentID, intentNode.Data)
	return err
}

// updateTaskMetadata updates task metadata in the graph
func (a *Agent) updateTaskMetadata(ctx context.Context, taskID string, metadata map[string]interface{}) error {
	taskNode, err := a.GraphClient.GetNode(ctx, taskID)
	if err != nil {
		return err
	}

	if taskNode == nil {
		return fmt.Errorf("task not found: %s", taskID)
	}

	for k, v := range metadata {
		taskNode.Data[k] = v
	}
	taskNode.Data["updated_at"] = time.Now().Format(time.RFC3339)

	_, err = a.GraphClient.UpdateNode(ctx, taskID, taskNode.Data)
	return err
}

// broadcastReprioritization broadcasts a reprioritization to relevant agents
func (a *Agent) broadcastReprioritization(ctx context.Context, reprioritization *Reprioritization) error {
	msg := core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypePlanner,
		Type:      string(core.MessageTypeChatInput),
		Payload:   reprioritization,
		Timestamp: time.Now(),
	}

	// Notify specific agents
	switch reprioritization.TargetType {
	case "intent":
		msg.To = core.AgentTypePlanner
	case "task":
		msg.To = core.AgentTypeWorker
	}

	a.Logger.WithFields(logrus.Fields{
		"reprioritization_id": reprioritization.ID,
		"to":                  msg.To,
		"type":                msg.Type,
	}).Debug("Broadcasting reprioritization")

	return nil
}

// GetFindings returns findings filtered by severity, type, or target
func (a *Agent) GetFindings(ctx context.Context, filters map[string]string) ([]*core.Finding, error) {
	// Read findings from the graph, not the in-memory cache: the cache is
	// only populated by message-bus updates and was empty for scans the
	// chat agent did not itself track, so "findings" and the model's
	// grounding showed nothing even while findings existed.
	nodes, err := a.GraphClient.QueryNodes(ctx,
		map[string]interface{}{"type": string(core.NodeTypeFinding)}, 1000, 0)
	if err != nil {
		return nil, err
	}

	findings := make([]*core.Finding, 0, len(nodes))
	for _, n := range nodes {
		findings = append(findings, &core.Finding{
			ID:             n.ID,
			Title:          extractString(n.Data, "title"),
			Severity:       extractString(n.Data, "severity"),
			Status:         extractString(n.Data, "status"),
			Category:       extractString(n.Data, "category"),
			GoalID:         extractString(n.Data, "goal_id"),
			AffectedAssets: extractStringSlice(n.Data, "affected_assets"),
		})
	}

	var result []*core.Finding

	for _, finding := range findings {
		// Filter by severity
		if severity, ok := filters["severity"]; ok {
			if finding.Severity != severity {
				continue
			}
		}

		// Filter by category
		if findingType, ok := filters["type"]; ok {
			if finding.Category != findingType {
				continue
			}
		}

		// Filter by target
		if target, ok := filters["target"]; ok {
			if !strings.Contains(strings.Join(finding.AffectedAssets, ", "), target) {
				continue
			}
		}

		result = append(result, finding)
	}

	return result, nil
}

// GetConversationHistory returns the full conversation history
func (a *Agent) GetConversationHistory(ctx context.Context, conversationID string, limit int) ([]*ChatMessage, error) {
	conv, err := a.GetConversation(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	// Return last 'limit' messages (or all if limit is 0)
	if limit <= 0 {
		return conv.Messages, nil
	}

	start := 0
	if len(conv.Messages) > limit {
		start = len(conv.Messages) - limit
	}

	return conv.Messages[start:], nil
}

// SendNotification sends a notification to the operator
func (a *Agent) SendNotification(ctx context.Context, operatorID, message, notificationType string) error {
	// In a real implementation, this would send a WebSocket message
	// or other real-time notification to the operator
	a.Logger.WithFields(logrus.Fields{
		"operator_id":       operatorID,
		"message":           message,
		"notification_type": notificationType,
	}).Info("Sending notification to operator")

	return nil
}

// UpdateState updates the agent's state with new information from the graph
func (a *Agent) UpdateState(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Load active goals
	goals, err := a.loadGoals(ctx)
	if err != nil {
		return fmt.Errorf("failed to load goals: %w", err)
	}
	a.activeGoals = goals

	// Load active intents
	intents, err := a.loadIntents(ctx)
	if err != nil {
		return fmt.Errorf("failed to load intents: %w", err)
	}
	a.activeIntents = intents

	// Load active tasks
	tasks, err := a.loadTasks(ctx)
	if err != nil {
		return fmt.Errorf("failed to load tasks: %w", err)
	}
	a.activeTasks = tasks

	// Load findings
	findings, err := a.loadFindings(ctx)
	if err != nil {
		return fmt.Errorf("failed to load findings: %w", err)
	}
	a.findings = findings

	a.Logger.Debug("Updated Chat Agent state")

	return nil
}

// loadGoals loads goals from the graph
func (a *Agent) loadGoals(ctx context.Context) (map[string]*core.Goal, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "goal",
	}, 100, 0)
	if err != nil {
		return nil, err
	}

	goals := make(map[string]*core.Goal)
	for _, node := range nodes {
		goal := &core.Goal{
			ID:          node.ID,
			Title:       extractString(node.Data, "title"),
			Description: extractString(node.Data, "description"),
			Status:      extractString(node.Data, "status"),
			CreatedAt:   node.CreatedAt,
			UpdatedAt:   node.UpdatedAt,
		}

		// Extract scope boundaries
		if scope, ok := node.Data["scope_boundaries"].(map[string]interface{}); ok {
			goal.ScopeBoundaries = scope
		}

		// Extract rules
		if rules, ok := node.Data["rules"].(map[string]interface{}); ok {
			goal.Rules = rules
		}

		goals[goal.ID] = goal
	}

	return goals, nil
}

// loadIntents loads intents from the graph
func (a *Agent) loadIntents(ctx context.Context) (map[string]*core.Intent, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "intent",
	}, 100, 0)
	if err != nil {
		return nil, err
	}

	intents := make(map[string]*core.Intent)
	for _, node := range nodes {
		intent := &core.Intent{
			ID:             node.ID,
			GoalID:         extractString(node.Data, "goal_id"),
			Title:          extractString(node.Data, "title"),
			Description:    extractString(node.Data, "description"),
			Priority:       extractInt(node.Data, "priority"),
			Status:         extractString(node.Data, "status"),
			AssignedWorker: extractString(node.Data, "assigned_worker"),
			Parameters:     extractMap(node.Data, "parameters"),
			CreatedAt:      node.CreatedAt,
			UpdatedAt:      node.UpdatedAt,
		}

		intents[intent.ID] = intent
	}

	return intents, nil
}

// loadTasks loads tasks from the graph
func (a *Agent) loadTasks(ctx context.Context) (map[string]*core.Task, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "task",
	}, 100, 0)
	if err != nil {
		return nil, err
	}

	tasks := make(map[string]*core.Task)
	for _, node := range nodes {
		task := &core.Task{
			ID:        node.ID,
			IntentID:  extractString(node.Data, "intent_id"),
			Type:      extractString(node.Data, "type"),
			Status:    extractString(node.Data, "status"),
			Payload:   extractMap(node.Data, "payload"),
			Result:    extractMap(node.Data, "result"),
			CreatedAt: node.CreatedAt,
			UpdatedAt: node.UpdatedAt,
		}

		// Extract error
		if errMsg, ok := node.Data["error"].(string); ok {
			task.Errors = []string{errMsg}
		}

		tasks[task.ID] = task
	}

	return tasks, nil
}

// loadFindings loads findings from the graph
func (a *Agent) loadFindings(ctx context.Context) ([]*core.Finding, error) {
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{
		"type": "finding",
	}, 100, 0)
	if err != nil {
		return nil, err
	}

	findings := make([]*core.Finding, 0, len(nodes))
	for _, node := range nodes {
		finding := &core.Finding{
			ID:          node.ID,
			Title:       extractString(node.Data, "title"),
			Description: extractString(node.Data, "description"),
			Severity:    extractString(node.Data, "severity"),
			Status:      extractString(node.Data, "status"),
			CreatedAt:   node.CreatedAt,
			UpdatedAt:   node.UpdatedAt,
		}

		// Extract evidence
		if evidence, ok := node.Data["evidence"].(string); ok {
			finding.ProofOfConcept = evidence
		}

		findings = append(findings, finding)
	}

	return findings, nil
}
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	switch msg.Type {
	case string(core.MessageTypeIntentCreated):
		return a.handleIntentUpdate(ctx, msg)
	case string(core.MessageTypeIntentAssigned):
		return a.handleIntentUpdate(ctx, msg)
	case string(core.MessageTypeIntentCompleted):
		return a.handleIntentUpdate(ctx, msg)
	case string(core.MessageTypeIntentFailed):
		return a.handleIntentUpdate(ctx, msg)
	case string(core.MessageTypeTaskCreated):
		return a.handleTaskUpdate(ctx, msg)
	case string(core.MessageTypeTaskUpdate):
		return a.handleTaskUpdate(ctx, msg)
	case string(core.MessageTypeFindingDiscovered):
		return a.handleFindingDiscovered(ctx, msg)
	case string(core.MessageTypeChatInput):
		return a.handleChatMessage(ctx, msg)
	}

	return nil
}

// handleGoalUpdate handles goal update messages
func (a *Agent) handleGoalUpdate(ctx context.Context, msg core.Message) error {
	// Update our state
	if err := a.UpdateState(ctx); err != nil {
		return err
	}

	// Log the update
	if goal, ok := msg.Payload.(*core.Goal); ok {
		a.Logger.WithFields(logrus.Fields{
			"goal_id": goal.ID,
			"status":  goal.Status,
		}).Debug("Goal update received")
	}

	return nil
}

// handleIntentUpdate handles intent update messages
func (a *Agent) handleIntentUpdate(ctx context.Context, msg core.Message) error {
	// Update our state
	if err := a.UpdateState(ctx); err != nil {
		return err
	}

	// Log the update
	if intent, ok := msg.Payload.(*core.Intent); ok {
		a.Logger.WithFields(logrus.Fields{
			"intent_id": intent.ID,
			"status":    intent.Status,
		}).Debug("Intent update received")
	}

	return nil
}

// handleTaskUpdate handles task update messages
func (a *Agent) handleTaskUpdate(ctx context.Context, msg core.Message) error {
	// Update our state
	if err := a.UpdateState(ctx); err != nil {
		return err
	}

	// Log the update
	if task, ok := msg.Payload.(*core.Task); ok {
		a.Logger.WithFields(logrus.Fields{
			"task_id": task.ID,
			"status":  task.Status,
		}).Debug("Task update received")
	}

	return nil
}

// handleFindingDiscovered handles finding discovered messages
func (a *Agent) handleFindingDiscovered(ctx context.Context, msg core.Message) error {
	// Update our state
	if err := a.UpdateState(ctx); err != nil {
		return err
	}

	// Log the update
	if finding, ok := msg.Payload.(*core.Finding); ok {
		a.Logger.WithFields(logrus.Fields{
			"finding_id": finding.ID,
			"severity":   finding.Severity,
			"category":   finding.Category,
		}).Debug("Finding discovered")

		// Notify operator
		if err := a.notifyFinding(ctx, finding); err != nil {
			a.Logger.WithError(err).Warn("Failed to notify operator about finding")
		}
	}

	return nil
}

// handleChatMessage handles chat messages
func (a *Agent) handleChatMessage(ctx context.Context, msg core.Message) error {
	// For now, just log the message
	a.Logger.WithFields(logrus.Fields{
		"from": msg.From,
		"type": msg.Type,
	}).Debug("Received chat message")

	return nil
}

// notifyFinding notifies operators about a new finding
func (a *Agent) notifyFinding(ctx context.Context, finding *core.Finding) error {
	// Get all active conversations
	a.mu.RLock()
	var operatorIDs []string
	for _, conv := range a.conversations {
		operatorIDs = append(operatorIDs, conv.OperatorID)
	}
	a.mu.RUnlock()

	// Send notification to each operator
	message := fmt.Sprintf("🚨 New finding: [%s] %s on %s",
		finding.Severity,
		finding.Title,
		strings.Join(finding.AffectedAssets, ", "))

	for _, operatorID := range operatorIDs {
		if err := a.SendNotification(ctx, operatorID, message, "finding"); err != nil {
			return err
		}
	}

	return nil
}

// Helper functions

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

// extractStringSlice reads a []string from node data, tolerating the
// []interface{} shape JSONB round-trips produce.
func extractStringSlice(data map[string]interface{}, key string) []string {
	switch v := data[key].(type) {
	case []string:
		return v
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
