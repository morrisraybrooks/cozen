// API Client for Cozen Console
// Provides REST API and WebSocket connectivity

class CozenAPI {
    constructor() {
        this.baseUrl = window.location.origin + '/api';
        this.wsUrl = this.getWebSocketUrl();
        this.wsConnection = null;
        this.messageHandlers = {};
        this.reconnectInterval = 5000; // 5 seconds
        this.reconnectAttempts = 0;
        this.maxReconnectAttempts = 5;
        
        this.initWebSocket();
    }

    // Get WebSocket URL based on current location
    getWebSocketUrl() {
        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        return protocol + '//' + window.location.host + '/ws/chat';
    }

    // Initialize WebSocket connection
    initWebSocket() {
        try {
            this.wsConnection = new WebSocket(this.wsUrl);
            
            this.wsConnection.onopen = () => {
                console.log('WebSocket connection established');
                this.reconnectAttempts = 0;
                this.dispatchEvent('ws_connect', {});
            };

            this.wsConnection.onclose = (event) => {
                console.log('WebSocket connection closed:', event.code, event.reason);
                this.dispatchEvent('ws_disconnect', { code: event.code, reason: event.reason });
                this.attemptReconnect();
            };

            this.wsConnection.onerror = (error) => {
                console.error('WebSocket error:', error);
                this.dispatchEvent('ws_error', { error: error.message });
            };

            this.wsConnection.onmessage = (event) => {
                try {
                    const message = JSON.parse(event.data);
                    console.log('WebSocket message received:', message);
                    this.handleMessage(message);
                } catch (error) {
                    console.error('Failed to parse WebSocket message:', error);
                }
            };
        } catch (error) {
            console.error('WebSocket initialization failed:', error);
            this.dispatchEvent('ws_error', { error: error.message });
        }
    }

    // Attempt to reconnect
    attemptReconnect() {
        if (this.reconnectAttempts < this.maxReconnectAttempts) {
            this.reconnectAttempts++;
            console.log(`Attempting to reconnect (${this.reconnectAttempts}/${this.maxReconnectAttempts})...`);
            setTimeout(() => {
                this.initWebSocket();
            }, this.reconnectInterval);
        } else {
            console.error('Max reconnection attempts reached');
        }
    }

    // Register a message handler for a specific type
    onMessage(type, handler) {
        if (!this.messageHandlers[type]) {
            this.messageHandlers[type] = [];
        }
        this.messageHandlers[type].push(handler);
    }

    // Remove a message handler
    offMessage(type, handler) {
        if (this.messageHandlers[type]) {
            const index = this.messageHandlers[type].indexOf(handler);
            if (index !== -1) {
                this.messageHandlers[type].splice(index, 1);
            }
        }
    }

    // Handle incoming WebSocket messages
    handleMessage(message) {
        if (this.messageHandlers[message.type]) {
            this.messageHandlers[message.type].forEach(handler => {
                try {
                    handler(message);
                } catch (error) {
                    console.error('Error in message handler:', error);
                }
            });
        }
    }

    // Send a WebSocket message
    sendWebSocket(message) {
        if (this.wsConnection && this.wsConnection.readyState === WebSocket.OPEN) {
            try {
                const messageWithTimestamp = {
                    ...message,
                    timestamp: new Date().toISOString(),
                    session_id: this.getSessionId()
                };
                this.wsConnection.send(JSON.stringify(messageWithTimestamp));
                return true;
            } catch (error) {
                console.error('Failed to send WebSocket message:', error);
                return false;
            }
        }
        console.warn('WebSocket not connected');
        return false;
    }

    // Get or generate session ID
    getSessionId() {
        if (!window.cozenSessionId) {
            window.cozenSessionId = 'session_' + Date.now() + '_' + Math.random().toString(36).substr(2, 9);
        }
        return window.cozenSessionId;
    }

    // Dispatch custom events
    dispatchEvent(type, data) {
        const event = new CustomEvent(type, { detail: data });
        window.dispatchEvent(event);
    }

    // GET request
    async get(endpoint) {
        try {
            const response = await fetch(this.baseUrl + endpoint);
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            return await response.json();
        } catch (error) {
            console.error('GET request failed:', error);
            throw error;
        }
    }

    // POST request
    async post(endpoint, data) {
        try {
            const response = await fetch(this.baseUrl + endpoint, {
                method: 'POST',
                headers: {
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify(data),
            });
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            return await response.json();
        } catch (error) {
            console.error('POST request failed:', error);
            throw error;
        }
    }

    // DELETE request
    async delete(endpoint) {
        try {
            const response = await fetch(this.baseUrl + endpoint, {
                method: 'DELETE',
            });
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            return await response.json();
        } catch (error) {
            console.error('DELETE request failed:', error);
            throw error;
        }
    }

    // Proxy API methods
    async getProxyStatus() {
        return this.get('/proxy');
    }

    async startProxy() {
        return this.post('/proxy/start');
    }

    async stopProxy() {
        return this.post('/proxy/stop');
    }

    async restartProxy() {
        return this.post('/proxy/restart');
    }

    async getProxyConfig() {
        return this.get('/proxy/config');
    }

    async updateProxyConfig(config) {
        return this.post('/proxy/config', config);
    }

    async getProxyStats() {
        return this.get('/proxy/stats');
    }

    async getCaptures(filters = {}) {
        const query = new URLSearchParams(filters);
        return this.get('/proxy/captures?' + query.toString());
    }

    async getCapture(id) {
        return this.get(`/proxy/captures/${id}`);
    }

    async searchCaptures(filters = {}) {
        const query = new URLSearchParams(filters);
        return this.get('/proxy/captures/search?' + query.toString());
    }

    async clearCaptures() {
        return this.delete('/proxy/captures');
    }

    async getSessions() {
        return this.get('/proxy/sessions');
    }

    async getSessionCaptures(sessionId) {
        return this.get(`/proxy/sessions/${sessionId}/captures`);
    }

    async getCACert() {
        const response = await fetch(this.baseUrl + '/proxy/ca');
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.text();
    }

    async getCAStats() {
        return this.get('/proxy/ca/stats');
    }

    // Agent API methods
    async getAgents() {
        return this.get('/agents');
    }

    async getAgent(id) {
        return this.get(`/agents/${id}`);
    }

    async getAgentStatus(id) {
        return this.get(`/agents/${id}/status`);
    }

    async getAgentState(id) {
        return this.get(`/agents/${id}/state`);
    }

    async startAgent(id) {
        return this.post(`/agents/${id}/start`);
    }

    async stopAgent(id) {
        return this.post(`/agents/${id}/stop`);
    }

    // Health check
    async healthCheck() {
        return this.get('/health');
    }

    // WebSocket status
    async wsHealthCheck() {
        return this.get('/ws/health');
    }

    // Close WebSocket connection
    closeWebSocket() {
        if (this.wsConnection) {
            this.wsConnection.close();
            this.wsConnection = null;
        }
    }
}

// Initialize API client
window.cozenAPI = new CozenAPI();
