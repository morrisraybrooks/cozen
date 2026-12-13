// Chat Page for Cozen Console
// Manages real-time chat functionality

class CozenChatPage {
    constructor() {
        this.api = window.cozenAPI;
        this.messagesContainer = document.getElementById('chatMessages');
        this.input = document.getElementById('chatInput');
        this.currentSession = 'default';
        // The server broadcasts a chat message back to every client, the
        // sender included. We render our own message immediately, so remember
        // what we sent and skip the echo when it returns.
        this.sentEchoIds = new Set();
        this.init();
    }

    init() {
        if (!this.messagesContainer || !this.input) return;

        // Setup input handlers
        this.input.addEventListener('keypress', (e) => {
            if (e.key === 'Enter') {
                this.sendMessage();
            }
        });

        // Setup message handlers
        this.api.onMessage('chat', (message) => {
            const echoId = message && message.data && message.data.client_msg_id;
            if (echoId && this.sentEchoIds.has(echoId)) {
                // Our own message coming back; already on screen.
                this.sentEchoIds.delete(echoId);
                return;
            }
            this.addMessage(message);
        });

        // Setup custom message handlers for different types
        this.api.onMessage('finding', (message) => {
            this.addFindingMessage(message);
        });

        this.api.onMessage('progress', (message) => {
            this.addProgressMessage(message);
        });

        this.api.onMessage('agent_status', (message) => {
            this.addAgentStatusMessage(message);
        });

        this.api.onMessage('task_update', (message) => {
            this.addTaskUpdateMessage(message);
        });
    }

    // Send a message
    sendMessage() {
        const text = this.input.value.trim();
        if (!text) return;

        // Tag this message so we can recognise the server's echo of it.
        const echoId = 'c' + Date.now() + '-' + Math.random().toString(36).slice(2, 8);
        this.sentEchoIds.add(echoId);

        // Add user message to UI
        this.addMessage({
            type: 'chat',
            data: { message: text, from: 'user', client_msg_id: echoId },
            timestamp: new Date().toISOString(),
            session_id: this.currentSession
        });

        // Send via WebSocket
        window.cozenWebSocket.send({
            type: 'chat',
            data: { message: text, client_msg_id: echoId }
        });

        // Clear input
        this.input.value = '';
    }

    // Add a message to the chat
    addMessage(message) {
        const messageEl = this.createMessageElement(message);
        this.messagesContainer.appendChild(messageEl);
        this.scrollToBottom();
    }

    // Add a finding message
    addFindingMessage(message) {
        const messageEl = this.createMessageElement({
            ...message,
            type: 'finding',
            data: { ...message.data, from: 'agent' }
        });
        this.messagesContainer.appendChild(messageEl);
        this.scrollToBottom();
    }

    // Add a progress message
    addProgressMessage(message) {
        const messageEl = this.createMessageElement({
            ...message,
            type: 'progress',
            data: { ...message.data, from: 'agent' }
        });
        this.messagesContainer.appendChild(messageEl);
        this.scrollToBottom();
    }

    // Add an agent status message
    addAgentStatusMessage(message) {
        const messageEl = this.createMessageElement({
            ...message,
            type: 'agent_status',
            data: { ...message.data, from: 'agent' }
        });
        this.messagesContainer.appendChild(messageEl);
        this.scrollToBottom();
    }

    // Add a task update message
    addTaskUpdateMessage(message) {
        const messageEl = this.createMessageElement({
            ...message,
            type: 'task_update',
            data: { ...message.data, from: 'agent' }
        });
        this.messagesContainer.appendChild(messageEl);
        this.scrollToBottom();
    }

    // Create a message element
    createMessageElement(message) {
        const div = document.createElement('div');
        const timestamp = new Date(message.timestamp).toLocaleTimeString();
        const from = message.data.from || (message.type === 'chat' && !message.data.from ? 'user' : 'agent');
        
        let messageType = message.type;
        if (message.data.from === 'user') {
            messageType = 'user';
        }

        const content = message.data.message || message.data.hint || 
                       message.data.description || message.data.title || 
                       JSON.stringify(message.data);

        div.className = `message ${messageType}`;
        div.innerHTML = `
            <span class="timestamp">${timestamp}</span>
            <span class="content">${this.escapeHtml(content)}</span>
        `;

        return div;
    }

    // Scroll to bottom of messages
    scrollToBottom() {
        this.messagesContainer.scrollTop = this.messagesContainer.scrollHeight;
    }

    // Switch session
    switchSession(sessionId) {
        this.currentSession = sessionId;
        
        // Add system message
        this.addMessage({
            type: 'system',
            data: { message: `Switched to session: ${sessionId}` },
            timestamp: new Date().toISOString(),
            session_id: sessionId
        });
    }

    // Refresh chat
    async refresh() {
        // Could load recent chat history from API if available
    }

    // Escape HTML to prevent XSS
    escapeHtml(text) {
        const div = document.createElement('div');
        div.textContent = text;
        return div.innerHTML;
    }
}

// Initialize chat page when DOM is loaded
if (document.getElementById('page-chat')) {
    window.cozenChatPage = new CozenChatPage();
}

// Global function for HTML onclick
function sendChatMessage() {
    if (window.cozenChatPage) {
        window.cozenChatPage.sendMessage();
    }
}
