// Package goals implements the Goals Agent for Cozen
// The Goals Agent translates plain-language operator input into structured objectives
package goals

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/agent/core"
)

// Agent implements the Goals Agent for Cozen
type Agent struct {
	*core.BaseAgent
	config *Config
}

// Config holds configuration for the Goals Agent
type Config struct {
	// MaxLength for goal descriptions
	MaxDescriptionLength int
	// Default scope boundaries
	DefaultScope map[string]interface{}
	// Default rules
	DefaultRules map[string]interface{}
	// LLM configuration for natural language processing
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

// Input represents the raw operator input
type Input struct {
	// OperatorID identifies the human operator
	OperatorID string `json:"operator_id,omitempty"`
	// Prompt is the plain-language objective
	Prompt string `json:"prompt"`
	// Target specifies the target of the operation (IP, domain, etc.)
	Target string `json:"target,omitempty"`
	// Additional context or parameters
	Context map[string]interface{} `json:"context,omitempty"`
}

// NewAgent creates a new Goals Agent
func NewAgent(graphClient core.GraphClient, llmClient core.LLMClient, config *Config) *Agent {
	if config == nil {
		config = &Config{}
	}
	
	// Apply defaults for zero/empty values
	if config.MaxDescriptionLength <= 0 {
		config.MaxDescriptionLength = 5000
	}
	if config.DefaultScope == nil {
		config.DefaultScope = map[string]interface{}{"allow_all": true}
	}
	if config.DefaultRules == nil {
		config.DefaultRules = map[string]interface{}{"timeout": 3600}
	}

	agent := &Agent{
		BaseAgent: core.NewBaseAgent(core.AgentTypeGoals, graphClient, llmClient, map[string]interface{}{
			"max_description_length": config.MaxDescriptionLength,
			"default_scope":         config.DefaultScope,
			"default_rules":          config.DefaultRules,
		}),
		config: config,
	}

	return agent
}

// OnMessage handles incoming messages for the Goals Agent
// This agent primarily responds to "chat_input" type messages
func (a *Agent) OnMessage(ctx context.Context, msg core.Message) error {
	a.Logger.WithFields(logrus.Fields{
		"message_type": msg.Type,
		"from":         msg.From,
	}).Debug("Goals Agent received message")

	switch msg.Type {
	case "chat_input":
		return a.handleChatInput(ctx, msg)
	default:
		// Log but don't error on unknown message types
		a.Logger.WithField("message_type", msg.Type).Debug("Ignoring unknown message type")
		return nil
	}
}

// handleChatInput processes chat input from operator
func (a *Agent) handleChatInput(ctx context.Context, msg core.Message) error {
	// Parse input from message payload
	var input Input
	if payload, ok := msg.Payload.(map[string]interface{}); ok {
		if prompt, ok := payload["prompt"].(string); ok {
			input.Prompt = prompt
		}
		if target, ok := payload["target"].(string); ok {
			input.Target = target
		}
		if operatorID, ok := payload["operator_id"].(string); ok {
			input.OperatorID = operatorID
		}
		if context, ok := payload["context"].(map[string]interface{}); ok {
			input.Context = context
		}
	} else if payloadStr, ok := msg.Payload.(string); ok {
		input.Prompt = payloadStr
	}

	if input.Prompt == "" {
		return fmt.Errorf("no prompt provided in message")
	}

	// Process the input
	goal, err := a.ProcessInput(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to process input: %w", err)
	}

	// Store the goal in the knowledge graph
	if err := a.StoreGoal(ctx, goal); err != nil {
		return fmt.Errorf("failed to store goal: %w", err)
	}

	// Notify that goal was created
	a.SendMessage(core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypePlanner,
		Type:      string(core.MessageTypeIntentCreated),
		Payload:   goal,
		Timestamp: time.Now(),
	})

	// Also notify chat that goal was created
	a.SendMessage(core.Message{
		ID:        uuid.New().String(),
		From:      a.GetType(),
		To:        core.AgentTypeChat,
		Type:      string(core.MessageTypeGoalCompleted),
		Payload:   map[string]interface{}{"goal": goal, "status": "created"},
		Timestamp: time.Now(),
	})

	return nil
}

// ProcessInput takes plain-language input and returns a structured Goal
func (a *Agent) ProcessInput(ctx context.Context, input Input) (*core.Goal, error) {
	a.Logger.WithFields(logrus.Fields{
		"prompt": input.Prompt,
		"target": input.Target,
	}).Info("Processing operator input")

	// Step 1: Extract title
	title, description := a.extractTitleAndDescription(input.Prompt)

	// Step 2: Extract and validate target
	scopeBoundaries, _ := a.extractScope(input.Target, input.Context)

	// Step 3: Extract rules from prompt and context
	rules := a.extractRules(input.Prompt, input.Context)

	// Step 4: Validate the extracted information
	if err := a.validateGoal(title, description, scopeBoundaries, rules); err != nil {
		return nil, fmt.Errorf("goal validation failed: %w", err)
	}

	// Step 5: Create the goal
	goal := &core.Goal{
		ID:             uuid.New().String(),
		OperatorID:     input.OperatorID,
		Title:          title,
		Description:    description,
		ScopeBoundaries: scopeBoundaries,
		Rules:          rules,
		Status:         "pending",
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	// Step 6: Optionally use LLM to enhance the goal
	if a.config.LLMConfig.Enabled {
		if enhancedGoal, err := a.enhanceWithLLM(ctx, goal); err == nil {
			goal = enhancedGoal
		} else {
			a.Logger.WithError(err).Warn("LLM enhancement failed, using original goal")
		}
	}

	return goal, nil
}

// extractTitleAndDescription extracts title and description from prompt
func (a *Agent) extractTitleAndDescription(prompt string) (string, string) {
	// Trim whitespace
	prompt = strings.TrimSpace(prompt)

	// If prompt is short, use it as title
	if len(prompt) <= 100 {
		return prompt, ""
	}

	// Try to extract title from first sentence
	// Look for period, exclamation, or question mark
	firstSentenceEnd := strings.IndexAny(prompt, ".!?")
	if firstSentenceEnd > 0 {
		return strings.TrimSpace(prompt[:firstSentenceEnd+1]), strings.TrimSpace(prompt[firstSentenceEnd+1:])
	}

	// If no punctuation, split at first line break
	firstLineEnd := strings.Index(prompt, "\n")
	if firstLineEnd > 0 {
		return strings.TrimSpace(prompt[:firstLineEnd]), strings.TrimSpace(prompt[firstLineEnd+1:])
	}

	// Default: first 100 chars as title
	return prompt[:min(100, len(prompt))], strings.TrimSpace(prompt[100:])
}

// extractScope extracts scope boundaries from target and context
func (a *Agent) extractScope(target string, context map[string]interface{}) (map[string]interface{}, map[string]interface{}) {
	scope := make(map[string]interface{})
	targetInfo := make(map[string]interface{})

	// Extract target information
	if target != "" {
		// Try to detect target type
		if isIP(target) {
			scope["target_type"] = "ip"
			targetInfo["type"] = "ip"
		} else if isDomain(target) {
			scope["target_type"] = "domain"
			targetInfo["type"] = "domain"
		} else if isURL(target) {
			scope["target_type"] = "url"
			targetInfo["type"] = "url"
		} else {
			scope["target_type"] = "unknown"
			targetInfo["type"] = "unknown"
		}
		scope["target"] = target
		targetInfo["primary"] = target
	}

	// Extract from context
	if context != nil {
		if inScope, ok := context["in_scope"].([]interface{}); ok {
			scope["in_scope"] = inScope
		}
		if outOfScope, ok := context["out_of_scope"].([]interface{}); ok {
			scope["out_of_scope"] = outOfScope
		}
		if networks, ok := context["networks"].([]interface{}); ok {
			scope["networks"] = networks
		}
	}

	// Merge with defaults
	for k, v := range a.config.DefaultScope {
		if _, exists := scope[k]; !exists {
			scope[k] = v
		}
	}

	return scope, targetInfo
}

// extractRules extracts operational rules from prompt and context
func (a *Agent) extractRules(prompt string, context map[string]interface{}) map[string]interface{} {
	rules := make(map[string]interface{})

	// Extract from context
	if context != nil {
		if contextRules, ok := context["rules"].(map[string]interface{}); ok {
			for k, v := range contextRules {
				rules[k] = v
			}
		}
	}

	// Extract from prompt - look for keywords
	promptLower := strings.ToLower(prompt)

	// Time constraints
	if strings.Contains(promptLower, "only during") || strings.Contains(promptLower, "between") {
		rules["time_constrained"] = true
	}

	// Non-destructive
	if strings.Contains(promptLower, "non-destructive") || strings.Contains(promptLower, "read only") {
		rules["non_destructive"] = true
		rules["allowed_methods"] = []string{"scan", "enumerate", "read"}
	}

	// Aggressive
	if strings.Contains(promptLower, "aggressive") || strings.Contains(promptLower, "full test") {
		rules["aggressive"] = true
	}

	// Merge with defaults
	for k, v := range a.config.DefaultRules {
		if _, exists := rules[k]; !exists {
			rules[k] = v
		}
	}

	return rules
}

// validateGoal validates the extracted goal information
func (a *Agent) validateGoal(title, description string, scope, rules map[string]interface{}) error {
	if title == "" {
		return fmt.Errorf("title cannot be empty")
	}

	if len(title) > a.config.MaxDescriptionLength {
		return fmt.Errorf("title too long (max %d chars)", a.config.MaxDescriptionLength)
	}

	if len(description) > a.config.MaxDescriptionLength {
		return fmt.Errorf("description too long (max %d chars)", a.config.MaxDescriptionLength)
	}

	return nil
}

// StoreGoal stores the goal in the knowledge graph
func (a *Agent) StoreGoal(ctx context.Context, goal *core.Goal) error {
	// Convert goal to node data
	nodeData := map[string]interface{}{
		"title":       goal.Title,
		"description": goal.Description,
		"operator_id": goal.OperatorID,
		"status":      goal.Status,
	}

	// Add scope boundaries and rules to data
	if goal.ScopeBoundaries != nil {
		nodeData["scope_boundaries"] = goal.ScopeBoundaries
	}
	if goal.Rules != nil {
		nodeData["rules"] = goal.Rules
	}

	// Create the goal node
	node, err := a.GraphClient.CreateNode(ctx, string(core.NodeTypeGoal), nodeData)
	if err != nil {
		return fmt.Errorf("failed to create goal node: %w", err)
	}

	// Update the goal with the node ID
	goal.ID = node.ID

	a.Logger.WithFields(logrus.Fields{
		"goal_id": goal.ID,
		"title":   goal.Title,
	}).Info("Goal stored in knowledge graph")

	return nil
}

// enhanceWithLLM uses LLM to enhance the goal with better structure
func (a *Agent) enhanceWithLLM(ctx context.Context, goal *core.Goal) (*core.Goal, error) {
	// Create prompt for LLM
	prompt := a.buildLLMPrompt(goal)

	// Send request to LLM
	request := core.LLMRequest{
		Model:       a.config.LLMConfig.Model,
		Provider:    a.config.LLMConfig.Provider,
		Prompt:      prompt,
		MaxTokens:   a.config.LLMConfig.MaxTokens,
		Temperature: a.config.LLMConfig.Temperature,
	}

	response, err := a.LLMClient.SendRequest(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("LLM request failed: %w", err)
	}

	// Parse the enhanced goal from response
	var enhancedGoal core.Goal
	if err := json.Unmarshal([]byte(response.Content), &enhancedGoal); err != nil {
		// Try to extract at least some improvements
		a.Logger.WithError(err).Warn("Failed to parse LLM response as JSON, using text directly")
		// For now, just keep the original goal
		return goal, nil
	}

	// Preserve the original ID and timestamps
	enhancedGoal.ID = goal.ID
	enhancedGoal.OperatorID = goal.OperatorID
	enhancedGoal.CreatedAt = goal.CreatedAt
	enhancedGoal.UpdatedAt = time.Now()

	return &enhancedGoal, nil
}

// buildLLMPrompt creates a prompt for the LLM to enhance the goal
func (a *Agent) buildLLMPrompt(goal *core.Goal) string {
	prompt := a.config.LLMConfig.PromptTemplate
	if prompt == "" {
		prompt = `You are a cybersecurity penetration testing assistant. 
Please analyze the following goal and enhance it with:
1. A more precise title
2. A detailed description with clear objectives
3. Specific scope boundaries
4. Operational rules and constraints

Original Goal:
Title: %s
Description: %s

Please respond with a JSON object containing the enhanced goal with fields: title, description, scope_boundaries, rules.`
	}

	return fmt.Sprintf(prompt, goal.Title, goal.Description)
}

// Helper functions

func isIP(s string) bool {
	// Simple check for IPv4
	if strings.Count(s, ".") == 3 {
		parts := strings.Split(s, ".")
		if len(parts) == 4 {
			for _, part := range parts {
				if _, err := strconv.Atoi(part); err != nil {
					return false
				}
			}
			return true
		}
	}
	return false
}

func isDomain(s string) bool {
	// Simple domain check
	if len(s) > 253 {
		return false
	}
	// Check for valid domain characters
	validDomain := regexp.MustCompile(`^[a-zA-Z0-9\-\.]+$`)
	return validDomain.MatchString(s)
}

func isURL(s string) bool {
	// Simple URL check
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
