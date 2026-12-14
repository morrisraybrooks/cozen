package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

// AgentInterface defines the interface that all agents must implement
type AgentInterface interface {
	// GetType returns the agent's type
	GetType() AgentType

	// GetID returns the agent's unique identifier
	GetID() string

	// Initialize initializes the agent with configuration
	Initialize(ctx context.Context, config map[string]interface{}) error

	// Start starts the agent's main processing loop
	Start(ctx context.Context) error

	// Stop gracefully stops the agent
	Stop(ctx context.Context) error

	// GetStatus returns the current status of the agent
	GetStatus() AgentStatus

	// GetState returns the current internal state of the agent
	GetState() interface{}

	// SendMessage sends a message to the agent
	SendMessage(msg Message) error

	// OnMessage is called when the agent receives a message (to be implemented by agent)
	OnMessage(ctx context.Context, msg Message) error
}

// BaseAgent provides common functionality for all agents
type BaseAgent struct {
	ID          string
	AgentType   AgentType
	Status      AgentStatus
	State       interface{}
	MessageChan chan Message
	StopChan    chan struct{}
	DoneChan    chan struct{}
	ErrorChan   chan error
	Logger      *logrus.Entry
	mu          sync.RWMutex
	GraphClient GraphClient
	LLMClient   LLMClient
	Config      map[string]interface{}

	// Live activity, reported by GetState. Nothing ever called SetState, so
	// the console's agent State field was permanently "Unknown"; these are
	// facts the processing loop already has.
	startedAt       time.Time
	lastMessageAt   time.Time
	messagesHandled int64
	lastError       string

	// running guards the lifecycle. Start used to be callable twice and Stop
	// closed StopChan unconditionally, so a second Stop - or a Start after a
	// Stop - panicked with "close of closed channel". From the console's
	// Agents page that took the whole process down.
	running bool
}

// GraphClient interface for knowledge graph operations
type GraphClient interface {
	CreateNode(ctx context.Context, nodeType string, data map[string]interface{}) (*Node, error)
	GetNode(ctx context.Context, id string) (*Node, error)
	UpdateNode(ctx context.Context, id string, data map[string]interface{}) (*Node, error)
	QueryNodes(ctx context.Context, filters map[string]interface{}, limit, offset int) ([]*Node, error)
	CreateEdge(ctx context.Context, sourceID string, targetID string, edgeType string, properties map[string]interface{}) (*Edge, error)
	QueryEdges(ctx context.Context, sourceID string, targetID string, edgeType *string) ([]*Edge, error)
	DeleteNode(ctx context.Context, id string) error
	DeleteEdge(ctx context.Context, id string) error
}

// LLMClient interface for LLM operations
type LLMClient interface {
	SendRequest(ctx context.Context, req LLMRequest) (*LLMResponse, error)
	SendStreamingRequest(ctx context.Context, req LLMRequest) (<-chan LLMResponse, error)
}

// ToolExecutor interface for executing security tools
type ToolExecutor interface {
	Execute(ctx context.Context, toolName string, args []string, env map[string]string) (*ToolResult, error)
	ExecuteWithTimeout(ctx context.Context, toolName string, args []string, timeout int) (*ToolResult, error)
	ListAvailableTools() []string
	GetToolConfig(toolName string) map[string]interface{}
}

// AgentRegistry manages agent registration and lookup
type AgentRegistry struct {
	agents map[string]AgentInterface
	mu     sync.RWMutex
}

// NewAgentRegistry creates a new agent registry
func NewAgentRegistry() *AgentRegistry {
	return &AgentRegistry{
		agents: make(map[string]AgentInterface),
	}
}

// Register registers an agent with the registry
func (r *AgentRegistry) Register(agent AgentInterface) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agents[agent.GetID()] = agent
}

// Unregister removes an agent from the registry
func (r *AgentRegistry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.agents, id)
}

// Get returns an agent by ID
func (r *AgentRegistry) Get(id string) (AgentInterface, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agent, ok := r.agents[id]
	return agent, ok
}

// GetByType returns all agents of a specific type
func (r *AgentRegistry) GetByType(agentType AgentType) []AgentInterface {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []AgentInterface
	for _, agent := range r.agents {
		if agent.GetType() == agentType {
			result = append(result, agent)
		}
	}
	return result
}

// GetAll returns all registered agents
func (r *AgentRegistry) GetAll() []AgentInterface {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agents := make([]AgentInterface, 0, len(r.agents))
	for _, agent := range r.agents {
		agents = append(agents, agent)
	}
	return agents
}

// AgentOrchestrator manages the lifecycle of all agents
type AgentOrchestrator struct {
	registry     *AgentRegistry
	messageBus   *MessageBus
	GraphClient  GraphClient
	LLMClient    LLMClient
	ToolExecutor ToolExecutor
	Config       map[string]interface{}
	Logger       *logrus.Entry
	wg           sync.WaitGroup
	mu           sync.RWMutex
}

// NewAgentOrchestrator creates a new agent orchestrator
func NewAgentOrchestrator(graphClient GraphClient, llmClient LLMClient, toolExecutor ToolExecutor, config map[string]interface{}) *AgentOrchestrator {
	return &AgentOrchestrator{
		registry:     NewAgentRegistry(),
		messageBus:   NewMessageBus(),
		GraphClient:  graphClient,
		LLMClient:    llmClient,
		ToolExecutor: toolExecutor,
		Config:       config,
		Logger:       logrus.WithField("component", "orchestrator"),
	}
}

// Start starts all registered agents
func (o *AgentOrchestrator) Start(ctx context.Context) error {
	o.Logger.Info("Starting agent orchestrator")

	// Start message bus
	go o.messageBus.Start(ctx)

	// Start all agents
	agents := o.registry.GetAll()
	for _, agent := range agents {
		agent := agent
		o.wg.Add(1)
		go func() {
			defer o.wg.Done()
			if err := agent.Start(ctx); err != nil {
				o.Logger.WithField("agent_id", agent.GetID()).Errorf("Agent failed: %v", err)
			}
		}()
	}

	o.Logger.WithField("count", len(agents)).Info("Started agents")
	return nil
}

// Stop stops all agents gracefully
func (o *AgentOrchestrator) Stop(ctx context.Context) error {
	o.Logger.Info("Stopping agent orchestrator")

	// Stop message bus
	o.messageBus.Stop()

	// Stop all agents
	agents := o.registry.GetAll()
	var errors []error
	for _, agent := range agents {
		if err := agent.Stop(ctx); err != nil {
			errors = append(errors, err)
			o.Logger.WithField("agent_id", agent.GetID()).Errorf("Failed to stop agent: %v", err)
		}
	}

	o.wg.Wait()

	if len(errors) > 0 {
		return fmt.Errorf("failed to stop %d agents", len(errors))
	}

	o.Logger.Info("All agents stopped")
	return nil
}

// Register registers an agent with the orchestrator
func (o *AgentOrchestrator) Register(agent AgentInterface) {
	o.registry.Register(agent)
	// Subscribe agent to message bus
	o.messageBus.Subscribe(agent.GetID(), agent)
}

// SendMessage sends a message to a specific agent or broadcast to all agents of a type
func (o *AgentOrchestrator) SendMessage(msg Message) error {
	return o.messageBus.Publish(msg)
}

// GetAgent returns an agent by ID
func (o *AgentOrchestrator) GetAgent(id string) (AgentInterface, bool) {
	return o.registry.Get(id)
}

// GetAll returns all registered agents
func (o *AgentOrchestrator) GetAll() []AgentInterface {
	return o.registry.GetAll()
}

// GetAgentsByType returns all agents of a specific type
func (o *AgentOrchestrator) GetAgentsByType(agentType AgentType) []AgentInterface {
	return o.registry.GetByType(agentType)
}

// MessageBus handles message passing between agents
type MessageBus struct {
	subscriptions map[string]AgentInterface
	messageChan   chan Message
	stopChan      StopSignal
	wg            sync.WaitGroup
	mu            sync.RWMutex
	Logger        *logrus.Entry
}

// NewMessageBus creates a new message bus
func NewMessageBus() *MessageBus {
	return &MessageBus{
		subscriptions: make(map[string]AgentInterface),
		messageChan:   make(chan Message, 1000),
		Logger:        logrus.WithField("component", "message_bus"),
	}
}

// Start starts the message bus processing loop
func (b *MessageBus) Start(ctx context.Context) {
	stopChan := b.stopChan.Arm()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		for {
			select {
			case msg := <-b.messageChan:
				b.processMessage(ctx, msg)
			case <-stopChan:
				b.Logger.Info("Message bus stopped")
				return
			}
		}
	}()
}

// Stop stops the message bus
func (b *MessageBus) Stop() {
	// Fire, not close: Stop used to panic if called twice.
	b.stopChan.Fire()
	b.wg.Wait()
}

// Subscribe subscribes an agent to receive messages
func (b *MessageBus) Subscribe(agentID string, agent AgentInterface) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subscriptions[agentID] = agent
	b.Logger.WithField("agent_id", agentID).Debug("Agent subscribed to message bus")
}

// Unsubscribe removes an agent from the message bus
func (b *MessageBus) Unsubscribe(agentID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.subscriptions, agentID)
	b.Logger.WithField("agent_id", agentID).Debug("Agent unsubscribed from message bus")
}

// Publish publishes a message to the bus
func (b *MessageBus) Publish(msg Message) error {
	select {
	case b.messageChan <- msg:
		b.Logger.WithFields(logrus.Fields{
			"message_type": msg.Type,
			"from":         msg.From,
			"to":           msg.To,
		}).Debug("Message published")
		return nil
	default:
		b.Logger.Warn("Message bus buffer full, dropping message")
		return fmt.Errorf("message bus buffer full")
	}
}

// processMessage processes a message and delivers it to the appropriate agent(s)
func (b *MessageBus) processMessage(ctx context.Context, msg Message) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	// If message has a specific recipient
	if msg.To != "" {
		if agent, ok := b.subscriptions[string(msg.To)]; ok {
			go func() {
				if err := agent.OnMessage(ctx, msg); err != nil {
					b.Logger.WithFields(logrus.Fields{
						"message_id": msg.ID,
						"agent_id":   string(msg.To),
					}).Errorf("Failed to process message: %v", err)
				}
			}()
		}
		return
	}

	// Broadcast to all agents of the target type
	for id, agent := range b.subscriptions {
		if agent.GetType() == msg.To {
			go func(agent AgentInterface) {
				if err := agent.OnMessage(ctx, msg); err != nil {
					b.Logger.WithFields(logrus.Fields{
						"message_id": msg.ID,
						"agent_id":   id,
					}).Errorf("Failed to process message: %v", err)
				}
			}(agent)
		}
	}
}

// NewBaseAgent creates a new base agent with common functionality
func NewBaseAgent(agentType AgentType, graphClient GraphClient, llmClient LLMClient, config map[string]interface{}) *BaseAgent {
	return &BaseAgent{
		ID:          generateAgentID(agentType),
		AgentType:   agentType,
		Status:      AgentStatusIdle,
		MessageChan: make(chan Message, 100),
		StopChan:    make(chan struct{}),
		DoneChan:    make(chan struct{}),
		ErrorChan:   make(chan error, 100),
		Logger:      logrus.WithField("agent", string(agentType)),
		GraphClient: graphClient,
		LLMClient:   llmClient,
		Config:      config,
	}
}

// GetType returns the agent's type
func (a *BaseAgent) GetType() AgentType {
	return a.AgentType
}

// GetID returns the agent's unique identifier
func (a *BaseAgent) GetID() string {
	return a.ID
}

// GetStatus returns the current status
func (a *BaseAgent) GetStatus() AgentStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Status
}

// GetState returns the current state.
// A specific agent may publish its own state with SetState. When it has not,
// report the base loop's own activity rather than nil, which the console
// rendered as "Unknown".
func (a *BaseAgent) GetState() interface{} {
	a.mu.RLock()
	defer a.mu.RUnlock()

	if a.State != nil {
		return a.State
	}

	state := map[string]interface{}{
		"messages_handled": a.messagesHandled,
	}
	if a.startedAt.IsZero() {
		state["phase"] = "not_started"
	} else {
		state["phase"] = "waiting"
		state["started_at"] = a.startedAt.UTC().Format(time.RFC3339)
		state["uptime_seconds"] = int64(time.Since(a.startedAt).Seconds())
	}
	if !a.lastMessageAt.IsZero() {
		state["last_message_at"] = a.lastMessageAt.UTC().Format(time.RFC3339)
	}
	if a.lastError != "" {
		state["last_error"] = a.lastError
	}
	return state
}

// SetStatus sets the agent's status
func (a *BaseAgent) SetStatus(status AgentStatus) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Status = status
}

// SetState sets the agent's state
func (a *BaseAgent) SetState(state interface{}) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.State = state
}

// Initialize is a no-op for base agent, can be overridden by specific agents
func (a *BaseAgent) Initialize(ctx context.Context, config map[string]interface{}) error {
	a.Config = config
	return nil
}

// Start starts the base agent's processing loop.
// It returns an error rather than starting a second loop if the agent is
// already running, and gives each run fresh stop/done channels so an agent
// can be stopped and started again.
func (a *BaseAgent) Start(ctx context.Context) error {
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return fmt.Errorf("agent %s is already running", a.ID)
	}
	a.running = true
	a.startedAt = time.Now()
	a.Status = AgentStatusRunning
	// Fresh channels per run: the previous run closed its own.
	a.StopChan = make(chan struct{})
	a.DoneChan = make(chan struct{})
	stopChan := a.StopChan
	doneChan := a.DoneChan
	a.mu.Unlock()

	a.Logger.Info("Agent started")

	// Mark the run finished exactly once, however the loop exits - including
	// a panic in OnMessage, which previously killed the process because this
	// loop is run from a bare goroutine.
	defer func() {
		if r := recover(); r != nil {
			a.mu.Lock()
			a.lastError = fmt.Sprintf("panic: %v", r)
			a.mu.Unlock()
			a.Logger.Errorf("Agent panicked: %v", r)
		}
		a.mu.Lock()
		a.running = false
		a.Status = AgentStatusIdle
		a.mu.Unlock()
		close(doneChan)
	}()

	for {
		select {
		case msg := <-a.MessageChan:
			err := a.OnMessage(ctx, msg)

			a.mu.Lock()
			a.lastMessageAt = time.Now()
			a.messagesHandled++
			if err != nil {
				a.lastError = err.Error()
			}
			a.mu.Unlock()

			if err != nil {
				a.ErrorChan <- err
			}
		case <-stopChan:
			a.Logger.Info("Agent stopped")
			return nil
		case <-ctx.Done():
			a.Logger.Info("Agent stopped by context")
			return nil
		}
	}
}

// Stop stops the agent. It is safe to call on an agent that is not running,
// and safe to call more than once.
func (a *BaseAgent) Stop(ctx context.Context) error {
	a.mu.Lock()
	if !a.running {
		a.mu.Unlock()
		a.Logger.Debug("Stop called on an agent that is not running")
		return nil
	}
	stopChan := a.StopChan
	doneChan := a.DoneChan
	a.mu.Unlock()

	a.Logger.Info("Stopping agent")
	close(stopChan)

	select {
	case <-doneChan:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("timed out waiting for agent %s to stop", a.ID)
	}
}

// SendMessage sends a message to the agent
func (a *BaseAgent) SendMessage(msg Message) error {
	select {
	case a.MessageChan <- msg:
		return nil
	default:
		return fmt.Errorf("agent message channel full")
	}
}

// OnMessage is to be implemented by specific agents
func (a *BaseAgent) OnMessage(ctx context.Context, msg Message) error {
	return nil
}

// generateAgentID generates a unique agent ID
func generateAgentID(agentType AgentType) string {
	return fmt.Sprintf("%s_%s", agentType, uuid.New().String()[:8])
}
