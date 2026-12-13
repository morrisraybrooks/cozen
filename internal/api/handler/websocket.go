// Package handler provides HTTP handlers for the API
// This file handles WebSocket connections for real-time communication
package handler

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"

	"github.com/morrisraybrooks/cozen/internal/api/middleware"
)

// WebSocketMessage represents a message sent over WebSocket
type WebSocketMessage struct {
	// Type of message: connect, disconnect, chat, progress, hint, reprioritize, error
	Type string `json:"type"`
	// Data contains the actual message payload
	Data map[string]interface{} `json:"data"`
	// Timestamp when the message was sent
	Timestamp time.Time `json:"timestamp"`
	// SessionID for the WebSocket connection
	SessionID string `json:"session_id,omitempty"`
}

// WebSocketClient represents a connected WebSocket client
type WebSocketClient struct {
	// Connection is the underlying WebSocket connection
	Connection *websocket.Conn
	// Send channel for sending messages to the client
	Send chan WebSocketMessage
	// SessionID for this client
	SessionID string
	// Logger for this client
	Logger *logrus.Entry
}

// WebSocketHandler manages WebSocket connections
type WebSocketHandler struct {
	// upgrader for WebSocket connections
	upgrader websocket.Upgrader
	// clients holds all active WebSocket clients
	clients map[*WebSocketClient]bool
	// clientsMu protects the clients map
	clientsMu sync.RWMutex
	// broadcast channel for broadcasting messages to all clients
	broadcast chan WebSocketMessage
	// register channel for new clients
	register chan *WebSocketClient
	// unregister channel for departing clients
	unregister chan *WebSocketClient
	// messageHandlers maps message types to handler functions
	messageHandlers map[string]func(*WebSocketClient, WebSocketMessage)
	// logger for the WebSocket handler
	logger *logrus.Entry
	// authConfig validates the JWT presented on the handshake. A browser
	// cannot set an Authorization header on a WebSocket handshake, so the
	// token arrives as a ?token= query parameter instead. Nil disables the
	// check.
	authConfig *middleware.AuthConfig
}

// SetAuthConfig gives the handler the config it needs to validate handshake
// tokens. Without it, connections are accepted unauthenticated.
func (h *WebSocketHandler) SetAuthConfig(config *middleware.AuthConfig) {
	h.authConfig = config
}

// authorizeHandshake checks the ?token= query parameter. It reports whether
// the connection may proceed.
func (h *WebSocketHandler) authorizeHandshake(r *http.Request) bool {
	if h.authConfig == nil {
		return true
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		return false
	}
	if _, err := middleware.ValidateToken(token, h.authConfig); err != nil {
		return false
	}
	return true
}

// NewWebSocketHandler creates a new WebSocket handler
func NewWebSocketHandler() *WebSocketHandler {
	return &WebSocketHandler{
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			// Allow all origins for development
			CheckOrigin: func(r *http.Request) bool {
				return true
			},
		},
		clients:       make(map[*WebSocketClient]bool),
		broadcast:     make(chan WebSocketMessage, 256),
		register:      make(chan *WebSocketClient),
		unregister:    make(chan *WebSocketClient),
		messageHandlers: make(map[string]func(*WebSocketClient, WebSocketMessage)),
		logger:        logrus.WithField("component", "websocket"),
	}
}

// RegisterRoutes registers WebSocket routes
func (h *WebSocketHandler) RegisterRoutes(router *mux.Router) {
	router.HandleFunc("/ws", h.handleWebSocket)
	router.HandleFunc("/ws/chat", h.handleChatWebSocket)
}

// handleWebSocket handles WebSocket connections
func (h *WebSocketHandler) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	h.handleConnection(w, r, "general")
}

// handleChatWebSocket handles WebSocket connections for chat
func (h *WebSocketHandler) handleChatWebSocket(w http.ResponseWriter, r *http.Request) {
	h.handleConnection(w, r, "chat")
}

// handleConnection handles a WebSocket connection
func (h *WebSocketHandler) handleConnection(w http.ResponseWriter, r *http.Request, connectionType string) {
	// Reject before upgrading, so the client sees a plain 401 rather than a
	// socket that opens and then dies.
	if !h.authorizeHandshake(r) {
		h.logger.WithField("path", r.URL.Path).Warn("WebSocket handshake rejected: invalid or missing token")
		http.Error(w, `{"error": "Unauthorized", "message": "Valid token query parameter required"}`, http.StatusUnauthorized)
		return
	}

	// Upgrade the HTTP connection to WebSocket
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.WithError(err).Warn("WebSocket upgrade failed")
		return
	}

	// Generate a unique session ID
	sessionID := generateSessionID()

	// Create a new client
	client := &WebSocketClient{
		Connection: conn,
		Send:       make(chan WebSocketMessage, 256),
		SessionID:  sessionID,
		Logger:     h.logger.WithField("session_id", sessionID),
	}

	// Register the client
	h.clientsMu.Lock()
	h.clients[client] = true
	h.clientsMu.Unlock()
	h.register <- client

	client.Logger.Info("WebSocket client connected")

	// Start goroutines for reading and writing
	go h.readPump(client, connectionType)
	go h.writePump(client)
}

// readPump pumps messages from the WebSocket connection to the broadcast channel
func (h *WebSocketHandler) readPump(client *WebSocketClient, connectionType string) {
	defer func() {
		h.unregister <- client
		client.Connection.Close()
		client.Logger.Info("WebSocket client disconnected")
	}()

	client.Connection.SetReadLimit(512)
	client.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))
	client.Connection.SetPongHandler(func(string) error {
		client.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		// Set read deadline
		client.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))

		// Read message type and payload
		_, messageBytes, err := client.Connection.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				client.Logger.WithError(err).Warn("WebSocket error")
			}
			break
		}

		// Parse the message
		var message WebSocketMessage
		if err := json.Unmarshal(messageBytes, &message); err != nil {
			client.Logger.WithError(err).Warn("Failed to parse WebSocket message")
			// Send error back to client
			errorMsg := WebSocketMessage{
				Type:      "error",
				Data:      map[string]interface{}{"error": "Invalid message format"},
				Timestamp: time.Now(),
				SessionID: client.SessionID,
			}
			client.Send <- errorMsg
			continue
		}

		// Set the session ID and timestamp if not provided
		if message.SessionID == "" {
			message.SessionID = client.SessionID
		}
		if message.Timestamp.IsZero() {
			message.Timestamp = time.Now()
		}

		// Log the message
		client.Logger.WithFields(logrus.Fields{
			"type": message.Type,
			"data": message.Data,
		}).Debug("Received WebSocket message")

		// Handle the message based on type
		if handler, ok := h.messageHandlers[message.Type]; ok {
			handler(client, message)
		} else {
			// Broadcast to all clients by default
			select {
			case h.broadcast <- message:
			default:
				client.Logger.Warn("Broadcast channel full, dropping message")
			}
		}
	}
}

// writePump pumps messages from the client's send channel to the WebSocket connection
func (h *WebSocketHandler) writePump(client *WebSocketClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		client.Connection.Close()
	}()

	for {
		select {
		case message, ok := <-client.Send:
			client.Connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				// Client was unregistered
				client.Connection.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			// Marshal the message to JSON
			messageBytes, err := json.Marshal(message)
			if err != nil {
				client.Logger.WithError(err).Warn("Failed to marshal WebSocket message")
				continue
			}

			// Send the message
			w, err := client.Connection.NextWriter(websocket.TextMessage)
			if err != nil {
				client.Logger.WithError(err).Warn("Failed to get WebSocket writer")
				return
			}
			w.Write(messageBytes)

			// Add queued messages to the current WebSocket message
		n := len(client.Send)
		for i := 0; i < n; i++ {
			nextMessage := <-client.Send
			nextMessageBytes, err := json.Marshal(nextMessage)
			if err != nil {
				client.Logger.WithError(err).Warn("Failed to marshal queued WebSocket message")
				continue
			}
			w.Write([]byte("\n"))
			w.Write(nextMessageBytes)
		}

			if err := w.Close(); err != nil {
				client.Logger.WithError(err).Warn("Failed to close WebSocket writer")
				return
			}

		case <-ticker.C:
			client.Connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := client.Connection.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// Broadcast sends a message to all connected WebSocket clients
func (h *WebSocketHandler) Broadcast(message WebSocketMessage) {
	select {
	case h.broadcast <- message:
	default:
		h.logger.Warn("Broadcast channel full, dropping message")
	}
}

// BroadcastToSession sends a message to a specific session
func (h *WebSocketHandler) BroadcastToSession(sessionID string, message WebSocketMessage) {
	h.clientsMu.RLock()
	defer h.clientsMu.RUnlock()

	for client := range h.clients {
		if client.SessionID == sessionID {
			select {
			case client.Send <- message:
			default:
				h.logger.WithField("session_id", sessionID).Warn("Client send channel full, dropping message")
			}
		}
	}
}

// RegisterMessageHandler registers a handler for a specific message type
func (h *WebSocketHandler) RegisterMessageHandler(messageType string, handler func(*WebSocketClient, WebSocketMessage)) {
	h.messageHandlers[messageType] = handler
}

// GetClientCount returns the number of connected clients
func (h *WebSocketHandler) GetClientCount() int {
	h.clientsMu.RLock()
	defer h.clientsMu.RUnlock()
	return len(h.clients)
}

// GetClients returns all connected clients
func (h *WebSocketHandler) GetClients() []*WebSocketClient {
	h.clientsMu.RLock()
	defer h.clientsMu.RUnlock()

	clients := make([]*WebSocketClient, 0, len(h.clients))
	for client := range h.clients {
		clients = append(clients, client)
	}
	return clients
}

// CloseAll closes all WebSocket connections
func (h *WebSocketHandler) CloseAll() {
	h.clientsMu.Lock()
	defer h.clientsMu.Unlock()

	for client := range h.clients {
		close(client.Send)
		client.Connection.Close()
	}
	h.clients = make(map[*WebSocketClient]bool)
}

// Run starts the WebSocket handler's background goroutines
func (h *WebSocketHandler) Run() {
	go h.listenForEvents()
}

// listenForEvents listens for registration, unregistration, and broadcast events
func (h *WebSocketHandler) listenForEvents() {
	for {
		select {
		case client := <-h.register:
			h.clientsMu.Lock()
			h.clients[client] = true
			h.clientsMu.Unlock()
			h.logger.WithField("session_id", client.SessionID).Info("Client registered")

		case client := <-h.unregister:
			h.clientsMu.Lock()
			if _, ok := h.clients[client]; ok {
				delete(h.clients, client)
				close(client.Send)
			}
			h.clientsMu.Unlock()
			h.logger.WithField("session_id", client.SessionID).Info("Client unregistered")

		case message := <-h.broadcast:
			h.clientsMu.RLock()
			for client := range h.clients {
				select {
				case client.Send <- message:
				default:
					h.logger.WithField("session_id", client.SessionID).Warn("Client send channel full, dropping broadcast")
					close(client.Send)
					delete(h.clients, client)
				}
			}
			h.clientsMu.RUnlock()
		}
	}
}

// generateSessionID generates a unique session ID
func generateSessionID() string {
	return "ws_" + time.Now().Format("20060102_150405.999999")
}

// SendProgress sends a progress update to a specific session
func (h *WebSocketHandler) SendProgress(sessionID string, message string, progress int) {
	h.BroadcastToSession(sessionID, WebSocketMessage{
		Type:      "progress",
		Data:      map[string]interface{}{"message": message, "progress": progress},
		Timestamp: time.Now(),
		SessionID: sessionID,
	})
}

// SendChatMessage sends a chat message to a specific session
func (h *WebSocketHandler) SendChatMessage(sessionID string, messageType string, message string) {
	h.BroadcastToSession(sessionID, WebSocketMessage{
		Type:      messageType,
		Data:      map[string]interface{}{"message": message},
		Timestamp: time.Now(),
		SessionID: sessionID,
	})
}

// SendFinding sends a finding to a specific session
func (h *WebSocketHandler) SendFinding(sessionID string, finding map[string]interface{}) {
	h.BroadcastToSession(sessionID, WebSocketMessage{
		Type:      "finding",
		Data:      finding,
		Timestamp: time.Now(),
		SessionID: sessionID,
	})
}

// SendAgentStatus sends an agent status update
func (h *WebSocketHandler) SendAgentStatus(sessionID string, agentID string, status string, state interface{}) {
	h.BroadcastToSession(sessionID, WebSocketMessage{
		Type:      "agent_status",
		Data:      map[string]interface{}{"agent_id": agentID, "status": status, "state": state},
		Timestamp: time.Now(),
		SessionID: sessionID,
	})
}

// SendTaskUpdate sends a task update
func (h *WebSocketHandler) SendTaskUpdate(sessionID string, taskID string, status string, result interface{}) {
	h.BroadcastToSession(sessionID, WebSocketMessage{
		Type:      "task_update",
		Data:      map[string]interface{}{"task_id": taskID, "status": status, "result": result},
		Timestamp: time.Now(),
		SessionID: sessionID,
	})
}
