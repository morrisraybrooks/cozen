// WebSocket Client for Cozen Console
// Handles WebSocket connection and messaging

class CozenWebSocketClient {
    constructor() {
        this.api = window.cozenAPI;
        this.messageQueue = [];
        this.reconnectAttempts = 0;
        this.maxReconnectAttempts = 5;
        
        this.init();
    }

    init() {
        // Listen for WebSocket events
        window.addEventListener('ws_connect', () => {
            this.onConnect();
        });

        window.addEventListener('ws_disconnect', () => {
            this.onDisconnect();
        });

        window.addEventListener('ws_error', () => {
            this.onError();
        });

        // Send queued messages when connected
        window.addEventListener('ws_connect', () => {
            this.flushQueue();
        });
    }

    onConnect() {
        console.log('WebSocket connected');
        this.reconnectAttempts = 0;
    }

    onDisconnect() {
        console.log('WebSocket disconnected');
    }

    onError() {
        console.error('WebSocket error');
    }

    // Send a message, queue if not connected
    send(message) {
        if (this.api.sendWebSocket(message)) {
            return true;
        } else {
            // Queue message for later
            this.messageQueue.push(message);
            return false;
        }
    }

    // Flush message queue when reconnected
    flushQueue() {
        while (this.messageQueue.length > 0) {
            const message = this.messageQueue.shift();
            this.api.sendWebSocket(message);
        }
    }

    // Send chat message
    sendChatMessage(message, type = 'chat') {
        return this.send({
            type: type,
            data: { message: message }
        });
    }

    // Send hint
    sendHint(hint) {
        return this.send({
            type: 'hint',
            data: { hint: hint }
        });
    }

    // Send reprioritize command
    sendReprioritize(taskId, priority) {
        return this.send({
            type: 'reprioritize',
            data: { task_id: taskId, priority: priority }
        });
    }

    // Request agent status
    requestAgentStatus(agentId) {
        return this.send({
            type: 'agent_status_request',
            data: { agent_id: agentId }
        });
    }

    // Request task status
    requestTaskStatus(taskId) {
        return this.send({
            type: 'task_status_request',
            data: { task_id: taskId }
        });
    }
}

// Initialize WebSocket client
window.cozenWebSocket = new CozenWebSocketClient();
