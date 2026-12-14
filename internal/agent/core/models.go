package core

import (
	"time"
)

// Node represents an entity in the knowledge graph
type Node struct {
	ID        string                 `json:"id"`
	Type      string                 `json:"type"`
	Data      map[string]interface{} `json:"data"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
	CreatedAt time.Time              `json:"created_at"`
	UpdatedAt time.Time              `json:"updated_at"`
}

// Edge represents a relationship between two nodes
type Edge struct {
	ID         string                 `json:"id"`
	SourceID   string                 `json:"source_id"`
	TargetID   string                 `json:"target_id"`
	Type       string                 `json:"type"`
	Properties map[string]interface{} `json:"properties,omitempty"`
	CreatedAt  time.Time              `json:"created_at"`
}

// NodeType constants
type NodeType string

const (
	NodeTypeAsset         NodeType = "asset"
	NodeTypeCredential    NodeType = "credential"
	NodeTypeVulnerability NodeType = "vulnerability"
	NodeTypeTask          NodeType = "task"
	NodeTypeFinding       NodeType = "finding"
	NodeTypeIntent        NodeType = "intent"
	NodeTypeGoal          NodeType = "goal"
	NodeTypeNetwork       NodeType = "network"
	NodeTypeHost          NodeType = "host"
	NodeTypeService       NodeType = "service"
	NodeTypeUser          NodeType = "user"
	NodeTypeGroup         NodeType = "group"
)

// EdgeType constants
type EdgeType string

const (
	EdgeTypeDiscovered    EdgeType = "discovered"
	EdgeTypeOwns          EdgeType = "owns"
	EdgeTypeExploits      EdgeType = "exploits"
	EdgeTypeConnectedTo   EdgeType = "connected_to"
	EdgeTypeRunsOn        EdgeType = "runs_on"
	EdgeTypeBelongsTo     EdgeType = "belongs_to"
	EdgeTypeUses          EdgeType = "uses"
	EdgeTypeVulnerableTo  EdgeType = "vulnerable_to"
	EdgeTypeMitigates     EdgeType = "mitigates"
	EdgeTypeContains      EdgeType = "contains"
	EdgeTypeAccesses      EdgeType = "accesses"
)

// AgentType constants
type AgentType string

const (
	AgentTypeGoals    AgentType = "goals"
	AgentTypePlanner  AgentType = "planner"
	AgentTypeWorker   AgentType = "worker"
	AgentTypeChat     AgentType = "chat"
	AgentTypeReporter AgentType = "reporter"
	AgentTypeRetester AgentType = "retester"
)

// AgentStatus constants
type AgentStatus string

const (
	AgentStatusPending   AgentStatus = "pending"
	AgentStatusRunning   AgentStatus = "running"
	AgentStatusCompleted AgentStatus = "completed"
	AgentStatusFailed    AgentStatus = "failed"
	AgentStatusIdle      AgentStatus = "idle"
)

// Agent represents an agent in the system
type Agent struct {
	ID           string       `json:"id"`
	AgentType    AgentType    `json:"agent_type"`
	Status       AgentStatus  `json:"status"`
	State        interface{}  `json:"state,omitempty"`
	CurrentTask  string       `json:"current_task,omitempty"`
	StartedAt    *time.Time   `json:"started_at,omitempty"`
	CompletedAt  *time.Time   `json:"completed_at,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// AgentState represents the internal state of an agent
type AgentState struct {
	CurrentIntent  *Intent   `json:"current_intent,omitempty"`
	Progress        float64  `json:"progress,omitempty"`
	LastActivity    time.Time `json:"last_activity,omitempty"`
	Errors          []string `json:"errors,omitempty"`
	WorkflowStep    string   `json:"workflow_step,omitempty"`
}

// Goal represents a high-level objective
type Goal struct {
	ID             string       `json:"id"`
	OperatorID     string       `json:"operator_id,omitempty"`
	Title          string       `json:"title"`
	Description    string       `json:"description,omitempty"`
	ScopeBoundaries map[string]interface{} `json:"scope_boundaries,omitempty"`
	Rules          map[string]interface{} `json:"rules,omitempty"`
	Status         string       `json:"status"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	CompletedAt    *time.Time   `json:"completed_at,omitempty"`
}

// Intent represents a prioritized task derived from a goal
type Intent struct {
	ID             string                 `json:"id"`
	GoalID         string                 `json:"goal_id"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description,omitempty"`
	Priority       int                    `json:"priority"`
	Status         string                 `json:"status"`
	AssignedWorker string                 `json:"assigned_worker,omitempty"`
	Parameters     map[string]interface{} `json:"parameters,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

// Task represents an executable task for a worker
type Task struct {
	ID           string                 `json:"id"`
	IntentID     string                 `json:"intent_id"`
	AgentID      string                 `json:"agent_id,omitempty"`
	Type         string                 `json:"type"`
	Priority     int                    `json:"priority"`
	Status       string                 `json:"status"`
	Payload      map[string]interface{} `json:"payload"`
	Result       map[string]interface{} `json:"result,omitempty"`
	Errors       []string               `json:"errors,omitempty"`
	StartedAt    *time.Time             `json:"started_at,omitempty"`
	CompletedAt  *time.Time             `json:"completed_at,omitempty"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
}

// TaskStatus constants
type TaskStatus string

const (
	TaskStatusPending     TaskStatus = "pending"
	TaskStatusAssigned    TaskStatus = "assigned"
	TaskStatusInProgress  TaskStatus = "in_progress"
	TaskStatusCompleted   TaskStatus = "completed"
	TaskStatusFailed      TaskStatus = "failed"
	TaskStatusCancelled   TaskStatus = "cancelled"
)

// IntentStatus constants
type IntentStatus string

const (
	IntentStatusPending    IntentStatus = "pending"
	IntentStatusAssigned   IntentStatus = "assigned"
	IntentStatusInProgress IntentStatus = "in_progress"
	IntentStatusCompleted  IntentStatus = "completed"
	IntentStatusFailed     IntentStatus = "failed"
	IntentStatusSkipped    IntentStatus = "skipped"
)

// Finding represents a discovered vulnerability or issue
type Finding struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	Severity        string       `json:"severity"`
	Status          string       `json:"status"`
	Category        string       `json:"category,omitempty"`
	Description     string       `json:"description,omitempty"`
	Recommendation  string       `json:"recommendation,omitempty"`
	ProofOfConcept  string       `json:"proof_of_concept,omitempty"`
	GoalID          string       `json:"goal_id,omitempty"`
	AffectedAssets  []string     `json:"affected_assets,omitempty"`
	CVEIDs          []string     `json:"cve_ids,omitempty"`
	DiscoveredBy    string       `json:"discovered_by,omitempty"`
	DiscoveredAt    time.Time    `json:"discovered_at"`
	VerifiedAt      *time.Time   `json:"verified_at,omitempty"`
	Metadata        interface{}  `json:"metadata,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

// Severity constants
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// FindingStatus constants
type FindingStatus string

const (
	FindingStatusUnconfirmed   FindingStatus = "unconfirmed"
	FindingStatusConfirmed     FindingStatus = "confirmed"
	FindingStatusFalsePositive FindingStatus = "false_positive"
	FindingStatusFixed         FindingStatus = "fixed"
	FindingStatusAcknowledged  FindingStatus = "acknowledged"
)

// Message represents communication between agents
type Message struct {
	ID        string      `json:"id"`
	From      AgentType   `json:"from"`
	To        AgentType   `json:"to"`
	Type      string      `json:"type"`
	Payload   interface{} `json:"payload,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
}

// MessageType constants
type MessageType string

const (
	MessageTypeIntentCreated    MessageType = "intent_created"
	MessageTypeIntentAssigned   MessageType = "intent_assigned"
	MessageTypeIntentCompleted  MessageType = "intent_completed"
	MessageTypeIntentFailed     MessageType = "intent_failed"
	MessageTypeTaskCreated      MessageType = "task_created"
	MessageTypeTaskUpdate       MessageType = "task_update"
	MessageTypeFindingDiscovered MessageType = "finding_discovered"
	MessageTypeGoalCompleted    MessageType = "goal_completed"
	MessageTypeChatInput        MessageType = "chat_input"
	MessageTypeChatOutput       MessageType = "chat_output"
	MessageTypeAgentRegistered  MessageType = "agent_registered"
	MessageTypeAgentStatus      MessageType = "agent_status"
)

// ToolResult represents the result of executing a security tool
type ToolResult struct {
	ToolName    string       `json:"tool_name"`
	Command     string       `json:"command,omitempty"`
	ExitCode    int          `json:"exit_code"`
	Stdout      string       `json:"stdout,omitempty"`
	Stderr      string       `json:"stderr,omitempty"`
	Duration    time.Duration `json:"duration"`
	StartedAt   time.Time    `json:"started_at"`
	CompletedAt time.Time    `json:"completed_at"`
	Error       string       `json:"error,omitempty"`
}

// LLMRequest represents a request to an external LLM
type LLMRequest struct {
	Model       string                 `json:"model"`
	Provider    string                 `json:"provider"`
	Prompt      string                 `json:"prompt"`
	Messages    []LLMMessage           `json:"messages,omitempty"`
	Temperature float64                `json:"temperature,omitempty"`
	MaxTokens   int                    `json:"max_tokens,omitempty"`
	Stream      bool                   `json:"stream,omitempty"`
}

// LLMMessage represents a message in a conversation with an LLM
type LLMMessage struct {
	Role    string `json:"role"`    // system, user, assistant
	Content string `json:"content"`
}

// LLMResponse represents a response from an external LLM
type LLMResponse struct {
	Model       string       `json:"model"`
	Provider    string       `json:"provider"`
	Content     string       `json:"content"`
	FinishReason string       `json:"finish_reason,omitempty"`
	Usage       LLMUsage     `json:"usage"`
	Error       string       `json:"error,omitempty"`
	RequestID   string       `json:"request_id,omitempty"`
}

// LLMUsage represents token usage statistics
type LLMUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}
