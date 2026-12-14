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

        // --- auth ---
        // The API requires a JWT on every /api route except the public ones.
        // Log in once, cache the token, and attach it to every request.
        this.tokenKey = 'cozen_access_token';
        this.token = null;
        try {
            this.token = window.localStorage.getItem(this.tokenKey);
        } catch (e) {
            // localStorage can be blocked; fall back to in-memory only.
        }
        // Credentials come from window.COZEN_CREDENTIALS when set, so the
        // defaults are not baked into this file for a real deployment.
        const creds = window.COZEN_CREDENTIALS || {};
        this.username = creds.username || 'admin';
        this.password = creds.password || 'admin';
        // Every request awaits this, so nothing fires before we hold a token.
        this.authReady = this.ensureAuth();

        this.authReady.finally(() => this.initWebSocket());
    }

    // Store a token in memory and, when allowed, in localStorage.
    setToken(token) {
        this.token = token;
        try {
            if (token) {
                window.localStorage.setItem(this.tokenKey, token);
            } else {
                window.localStorage.removeItem(this.tokenKey);
            }
        } catch (e) {
            // in-memory only
        }
    }

    // Exchange username/password for a JWT.
    async login() {
        const response = await fetch(this.baseUrl + '/auth/login', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                username: this.username,
                password: this.password,
            }),
        });
        if (!response.ok) {
            this.setToken(null);
            throw new Error(`Login failed! status: ${response.status}`);
        }
        const data = await response.json();
        if (!data.access_token) {
            this.setToken(null);
            throw new Error('Login response carried no access_token');
        }
        this.setToken(data.access_token);
        this.dispatchEvent('auth_ok', { username: this.username });
        return this.token;
    }

    // Log in only if we do not already have a token.
    async ensureAuth() {
        if (this.token) {
            return this.token;
        }
        try {
            return await this.login();
        } catch (error) {
            console.error('Authentication failed:', error);
            this.dispatchEvent('auth_error', { error: error.message });
            throw error;
        }
    }

    // Headers for an authenticated request.
    authHeaders(extra) {
        const headers = Object.assign({}, extra || {});
        if (this.token) {
            headers['Authorization'] = 'Bearer ' + this.token;
        }
        return headers;
    }

    // Run a fetch with the token attached. A 401 means the token expired or
    // was rejected, so drop it, log in again and retry the call exactly once.
    async authedFetch(url, options = {}, retry = true) {
        // Wait for auth to be ready - if it fails, throw so caller knows
        const authOk = await this.ensureAuthReady();
        if (!authOk) {
            throw new Error('Authentication failed - cannot make API requests');
        }
        
        let response = await fetch(url, Object.assign({}, options, {
            headers: this.authHeaders(options.headers),
        }));
        if (response.status === 401 && retry) {
            this.setToken(null);
            this.authReady = this.ensureAuth();
            const retryAuthOk = await this.ensureAuthReady();
            if (!retryAuthOk) {
                throw new Error('Re-authentication failed');
            }
            response = await fetch(url, Object.assign({}, options, {
                headers: this.authHeaders(options.headers),
            }));
        }
        return response;
    }

    // Get WebSocket URL based on current location.
    // The handshake cannot carry an Authorization header, so the token rides
    // in the query string; the server validates it before upgrading.
    getWebSocketUrl() {
        const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
        let url = protocol + '//' + window.location.host + '/ws/chat';
        if (this.token) {
            url += '?token=' + encodeURIComponent(this.token);
        }
        return url;
    }

    // Check if authentication is ready and valid
    async ensureAuthReady() {
        try {
            await this.authReady;
            return true;
        } catch (error) {
            console.error('Authentication failed:', error);
            this.dispatchEvent('auth_error', { error: error.message });
            return false;
        }
    }

    // Initialize WebSocket connection
    initWebSocket() {
        try {
            // Recompute each time: the token may have arrived (or been
            // refreshed) since the constructor ran.
            this.wsUrl = this.getWebSocketUrl();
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
            const response = await this.authedFetch(this.baseUrl + endpoint);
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
            const response = await this.authedFetch(this.baseUrl + endpoint, {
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

    // POST that surfaces the server's own error text, for endpoints that
    // explain which field is wrong (goals, pool). Plain post() throws that
    // away.
    async postWithError(endpoint, data) {
        const response = await this.authedFetch(this.baseUrl + endpoint, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(data),
        });
        const body = await response.json().catch(() => null);
        if (!response.ok) {
            throw new Error((body && body.error) || `HTTP error! status: ${response.status}`);
        }
        return body;
    }

    // PUT request.
    // Unlike post(), this surfaces the server's own error text: the pool
    // endpoint explains exactly which field is wrong, and "HTTP error!
    // status: 400" would throw that away.
    async put(endpoint, data) {
        const response = await this.authedFetch(this.baseUrl + endpoint, {
            method: 'PUT',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify(data),
        });

        const body = await response.json().catch(() => null);
        if (!response.ok) {
            throw new Error((body && body.error) || `HTTP error! status: ${response.status}`);
        }
        return body;
    }

    // DELETE request
    async delete(endpoint) {
        try {
            const response = await this.authedFetch(this.baseUrl + endpoint, {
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

    // Sanitized server/database settings. Carries no password or key.
    async getSystemConfig() {
        return this.get('/config');
    }

    // Goals: the front door to the agent pipeline.
    async createGoal(goal) {
        return this.postWithError('/goals', goal);
    }

    async listGoals() {
        return this.get('/goals');
    }

    async listReports() {
        return this.get('/reports');
    }

    async getReport(goalID) {
        return this.get('/reports/' + encodeURIComponent(goalID));
    }

    // Model pool. API keys come back masked, never in plain text.
    async getLLMPool() {
        return this.get('/llm/pool');
    }

    async saveLLMPool(config) {
        return this.put('/llm/pool', config);
    }

    async testLLMModel(model) {
        return this.post('/llm/pool/test', model);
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
        const response = await this.authedFetch(this.baseUrl + '/proxy/ca');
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
