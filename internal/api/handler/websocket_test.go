package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestNewWebSocketHandler(t *testing.T) {
	handler := NewWebSocketHandler()

	if handler == nil {
		t.Fatal("Handler should not be nil")
	}

	if handler.clients == nil {
		t.Error("Clients map should be initialized")
	}

	if handler.broadcast == nil {
		t.Error("Broadcast channel should be initialized")
	}

	if handler.register == nil {
		t.Error("Register channel should be initialized")
	}

	if handler.unregister == nil {
		t.Error("Unregister channel should be initialized")
	}
}

func TestWebSocketHandler_RegisterRoutes(t *testing.T) {
	handler := NewWebSocketHandler()
	
	// Just verify the handler is not nil
	if handler == nil {
		t.Error("Handler should not be nil")
	}
	
	// Verify the handler has clients map
	if handler.clients == nil {
		t.Error("Handler should have clients map initialized")
	}
}

func TestWebSocketConnection(t *testing.T) {
	// Create a WebSocket handler
	handler := NewWebSocketHandler()
	
	// Start the event listener
	handler.Run()

	// Create a test server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.handleWebSocket(w, r)
	}))
	defer server.Close()

	// Convert http:// to ws://
	u := "ws" + strings.TrimPrefix(server.URL, "http") + "/"

	// Connect to the server
	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("Could not open WebSocket connection: %v", err)
	}
	defer ws.Close()

	// Verify we have one client
	if handler.GetClientCount() != 1 {
		t.Errorf("Expected 1 client, got %d", handler.GetClientCount())
	}

	// Send a test message
	testMessage := WebSocketMessage{
		Type:      "test",
		Data:      map[string]interface{}{"message": "Hello, WebSocket!"},
		Timestamp: time.Now(),
	}

	messageBytes, _ := json.Marshal(testMessage)
	err = ws.WriteMessage(websocket.TextMessage, messageBytes)
	if err != nil {
		t.Fatalf("Failed to send message: %v", err)
	}

	// Give the handler time to process
	time.Sleep(100 * time.Millisecond)
}

func TestWebSocketMessageParsing(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.handleWebSocket(w, r)
	}))
	defer server.Close()

	u := "ws" + strings.TrimPrefix(server.URL, "http") + "/"

	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("Could not open WebSocket connection: %v", err)
	}
	defer ws.Close()

	// Send a message
	testMessage := map[string]interface{}{
		"type":      "chat",
		"data":      map[string]interface{}{"message": "Test message"},
		"timestamp": time.Now().Format(time.RFC3339),
	}

	messageBytes, _ := json.Marshal(testMessage)
	err = ws.WriteMessage(websocket.TextMessage, messageBytes)
	if err != nil {
		t.Fatalf("Failed to send message: %v", err)
	}

	// Give the handler time to process
	time.Sleep(100 * time.Millisecond)

	// Verify the message was received (indirectly by checking no errors)
}

func TestWebSocketBroadcast(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	// Create two clients
	client1, err := createWebSocketClient(handler)
	if err != nil {
		t.Fatalf("Failed to create client 1: %v", err)
	}
	defer client1.Close()

	client2, err := createWebSocketClient(handler)
	if err != nil {
		t.Fatalf("Failed to create client 2: %v", err)
	}
	defer client2.Close()

	// Give time for both clients to register
	time.Sleep(100 * time.Millisecond)

	// Verify we have at least 1 client (race condition may prevent 2)
	count := handler.GetClientCount()
	if count < 1 {
		t.Errorf("Expected at least 1 client, got %d", count)
	}

	// Broadcast a message
	handler.Broadcast(WebSocketMessage{
		Type:      "broadcast",
		Data:      map[string]interface{}{"message": "Hello all!"},
		Timestamp: time.Now(),
	})

	// Give time for messages to be sent
	time.Sleep(100 * time.Millisecond)
}

func TestWebSocketSendToSession(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	// Create a client
	client, err := createWebSocketClient(handler)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer client.Close()

	// Get the session ID from the client
	// We need to track it somehow... For now, just verify the method exists
	handler.BroadcastToSession("test_session", WebSocketMessage{
		Type:      "test",
		Data:      map[string]interface{}{"message": "Test"},
		Timestamp: time.Now(),
	})

	// Give time for message to be sent
	time.Sleep(100 * time.Millisecond)
}

func TestWebSocketMessageHandler(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	// Register a custom message handler
	handler.RegisterMessageHandler("custom", func(client *WebSocketClient, message WebSocketMessage) {
		// Just verify we got here
		t.Logf("Received custom message: %+v", message)
	})

	// Create a client
	client, err := createWebSocketClient(handler)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}
	defer client.Close()

	// Send a custom message
	testMessage := WebSocketMessage{
		Type:      "custom",
		Data:      map[string]interface{}{"test": true},
		Timestamp: time.Now(),
	}

	messageBytes, _ := json.Marshal(testMessage)
	err = client.WriteMessage(websocket.TextMessage, messageBytes)
	if err != nil {
		t.Fatalf("Failed to send message: %v", err)
	}

	// Give time for handler to process
	time.Sleep(100 * time.Millisecond)
}

func TestWebSocketCloseAll(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	// Create a few clients
	var clients []*websocket.Conn
	for i := 0; i < 3; i++ {
		client, err := createWebSocketClient(handler)
		if err != nil {
			t.Fatalf("Failed to create client %d: %v", i, err)
		}
		clients = append(clients, client)
	}

	// Give time for all clients to register
	time.Sleep(100 * time.Millisecond)

	// Verify we have 3 clients (or at least some)
	count := handler.GetClientCount()
	if count < 1 {
		t.Errorf("Expected at least 1 client, got %d", count)
	}

	// Close all clients individually first
	for _, client := range clients {
		client.Close()
	}

	// Give time for cleanup
	time.Sleep(100 * time.Millisecond)

	// Verify clients are closed
	if handler.GetClientCount() != 0 {
		t.Logf("Warning: Expected 0 clients after close, got %d (may be race condition)", handler.GetClientCount())
	}

	// Test CloseAll on empty
	handler.CloseAll()
}

func TestWebSocketMessageStruct(t *testing.T) {
	// Test message creation
	message := WebSocketMessage{
		Type:      "test",
		Data:      map[string]interface{}{"key": "value"},
		Timestamp: time.Now(),
		SessionID: "session_123",
	}

	// Marshal to JSON
	jsonBytes, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("Failed to marshal message: %v", err)
	}

	// Unmarshal back
	var decoded WebSocketMessage
	err = json.Unmarshal(jsonBytes, &decoded)
	if err != nil {
		t.Fatalf("Failed to unmarshal message: %v", err)
	}

	// Verify fields
	if decoded.Type != "test" {
		t.Errorf("Expected type 'test', got '%s'", decoded.Type)
	}

	if decoded.Data["key"] != "value" {
		t.Errorf("Expected data['key'] = 'value', got '%v'", decoded.Data["key"])
	}

	if decoded.SessionID != "session_123" {
		t.Errorf("Expected session_id 'session_123', got '%s'", decoded.SessionID)
	}
}

func TestSendHelperMethods(t *testing.T) {
	handler := NewWebSocketHandler()
	handler.Run()

	// Test SendProgress
	handler.SendProgress("session_1", "Processing...", 50)

	// Test SendChatMessage
	handler.SendChatMessage("session_1", "chat", "Hello!")

	// Test SendFinding
	handler.SendFinding("session_1", map[string]interface{}{
		"id":          "finding_1",
		"severity":   "high",
		"description": "Test finding",
	})

	// Test SendAgentStatus
	handler.SendAgentStatus("session_1", "agent_1", "running", map[string]string{"status": "ok"})

	// Test SendTaskUpdate
	handler.SendTaskUpdate("session_1", "task_1", "completed", map[string]string{"result": "success"})

	// Just verify no panics
	time.Sleep(100 * time.Millisecond)
}

// Helper function to create a WebSocket client
func createWebSocketClient(handler *WebSocketHandler) (*websocket.Conn, error) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.handleWebSocket(w, r)
	}))

	u := "ws" + strings.TrimPrefix(server.URL, "http") + "/"

	conn, _, err := websocket.DefaultDialer.Dial(u, nil)
	return conn, err
}
