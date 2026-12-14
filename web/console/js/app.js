// Cozen Console - Main Application
// Initializes the console and manages page navigation

class CozenApp {
    constructor() {
        this.currentPage = 'dashboard';
        this.api = window.cozenAPI;
        this.init();
    }

    // Initialize the application
    init() {
        console.log('Initializing Cozen Console...');
        
        // Show loading overlay
        this.showLoading('Loading Cozen Console...');
        
        // Setup page navigation
        this.setupNavigation();
        
        // Setup WebSocket message handlers
        this.setupWebSocketHandlers();
        
        // Load initial data
        this.loadInitialData().finally(() => {
            // Hide loading overlay when initial data is loaded
            this.hideLoading();
        });
        
        // Setup periodic updates
        this.setupPeriodicUpdates();
        
        // Setup window events
        this.setupWindowEvents();
    }

    // Setup page navigation
    setupNavigation() {
        const navItems = document.querySelectorAll('.nav-item');
        const pages = document.querySelectorAll('.page');
        
        navItems.forEach(item => {
            item.addEventListener('click', (e) => {
                e.preventDefault();
                const page = item.dataset.page;
                this.navigateTo(page);
            });
        });
    }

    // Navigate to a page
    navigateTo(page) {
        // Update nav items
        document.querySelectorAll('.nav-item').forEach(item => {
            item.classList.remove('active');
            if (item.dataset.page === page) {
                item.classList.add('active');
            }
        });

        // Update pages
        document.querySelectorAll('.page').forEach(p => {
            p.classList.remove('active');
        });
        
        const targetPage = document.getElementById(`page-${page}`);
        if (targetPage) {
            targetPage.classList.add('active');
            this.currentPage = page;
            
            // Load page-specific data
            this.loadPageData(page);
        }
    }

    // Load initial data for all pages
    async loadInitialData() {
        const loadingOverlay = document.getElementById('globalLoading');
        const steps = [
            { name: 'Proxy status', fn: () => this.api.getProxyStatus() },
            { name: 'Proxy config', fn: () => this.api.getProxyConfig() },
            { name: 'Proxy stats', fn: () => this.api.getProxyStats() },
            { name: 'Agents', fn: () => this.api.getAgents() },
            { name: 'Captures', fn: () => this.api.getCaptures() },
            { name: 'Sessions', fn: () => this.api.getSessions() }
        ];
        
        let completed = 0;
        const total = steps.length;
        
        // Update loading message with progress
        const updateProgress = () => {
            completed++;
            if (loadingOverlay) {
                const msgEl = loadingOverlay.querySelector('p');
                if (msgEl) {
                    const percent = Math.round((completed / total) * 100);
                    msgEl.textContent = `Loading ${steps[Math.min(completed-1, steps.length-1)].name}... (${completed}/${total})`;
                }
            }
        };
        
        try {
            // Load proxy status
            const proxyStatus = await steps[0].fn();
            this.updateProxyStatus(proxyStatus);
            updateProgress();
            
            // Load proxy config
            const proxyConfig = await steps[1].fn();
            this.updateProxyConfig(proxyConfig);
            updateProgress();
            
            // Load proxy stats
            const proxyStats = await steps[2].fn();
            this.updateProxyStats(proxyStats);
            updateProgress();
            
            // Load agents
            const agents = await steps[3].fn();
            this.updateAgents(agents);
            updateProgress();
            
            // Load captures
            const captures = await steps[4].fn();
            this.updateCaptures(captures);
            updateProgress();
            
            // Load sessions
            const sessions = await steps[5].fn();
            this.updateSessions(sessions);
            updateProgress();
        } catch (error) {
            console.error('Failed to load initial data:', error);
            const errorMsg = error.message || String(error);
            // Check for authentication errors
            if (errorMsg.includes('Authentication') || errorMsg.includes('Unauthorized') || errorMsg.includes('401')) {
                this.showNotification('Authentication failed. Please check your credentials and refresh the page.', 'error');
                // Update UI to show offline/auth failed state
                document.querySelectorAll('.status-dot').forEach(el => {
                    el.classList.remove('online', 'offline');
                    el.classList.add('offline');
                });
                document.querySelectorAll('.status-value').forEach(el => {
                    if (el.textContent.includes('Stopped') || el.textContent.includes('Offline')) {
                        el.textContent = 'Authentication required';
                    }
                });
            } else {
                this.showNotification('Error loading initial data: ' + errorMsg, 'error');
            }
        }
    }

    // Update proxy status
    updateProxyStatus(status) {
        const proxyStatusEl = document.getElementById('proxyStatus');
        const proxyStatusValueEl = document.getElementById('proxyStatusValue');
        const proxyStatusWidgetEl = document.getElementById('proxyStatusWidget');
        const startProxyBtn = document.getElementById('startProxyBtn');
        const stopProxyBtn = document.getElementById('stopProxyBtn');
        
        if (!proxyStatusEl || !proxyStatusValueEl) return;

        const isStarted = status.status === 'running';
        
        // Update header status
        const statusDot = proxyStatusEl.querySelector('.status-dot');
        const statusText = proxyStatusEl.querySelector('span:last-child');
        
        if (statusDot) {
            statusDot.className = `status-dot ${isStarted ? 'online' : 'offline'}`;
        }
        if (statusText) {
            statusText.textContent = isStarted ? 'Online' : 'Offline';
        }

        // Update dashboard widget
        if (proxyStatusWidgetEl) {
            const icon = proxyStatusWidgetEl.querySelector('.status-icon');
            const value = proxyStatusWidgetEl.querySelector('.status-value');
            
            if (icon) {
                icon.className = `status-icon ${isStarted ? 'online' : 'offline'}`;
            }
            if (value) {
                value.textContent = isStarted ? 'Running' : 'Stopped';
            }
        }

        // Update button states
        if (startProxyBtn) {
            startProxyBtn.disabled = isStarted;
        }
        if (stopProxyBtn) {
            stopProxyBtn.disabled = !isStarted;
        }

        // Update value
        proxyStatusValueEl.textContent = isStarted ? 'Running' : 'Stopped';
    }

    // Update proxy configuration
    updateProxyConfig(config) {
        // Map each element to the API's own field name. These used to be
        // derived from the on-screen label, which turned "HTTPS Enabled"
        // into "https_enabled" while /api/proxy/config sends "enable_https",
        // so the field always fell back to "-".
        const elements = {
            proxyHost: 'host',
            proxyPort: 'port',
            proxyHTTPS: 'enable_https',
            proxyMaxCaptures: 'max_captures'
        };

        for (const [id, key] of Object.entries(elements)) {
            const el = document.getElementById(id);
            if (el) {
                let value = config ? config[key] : undefined;
                if (typeof value === 'boolean') {
                    value = value ? 'Yes' : 'No';
                }
                el.textContent = (value !== undefined && value !== null) ? value : '-';
            }
        }
    }

    // Update proxy statistics
    updateProxyStats(stats) {
        const elements = {
            totalCaptures: 'total_captures',
            totalSessions: 'total_sessions',
            sensitiveCaptures: 'sensitive_captures'
        };

        for (const [id, key] of Object.entries(elements)) {
            const el = document.getElementById(id);
            if (el) {
                el.textContent = stats[key] ?? 0;
            }
        }
    }

    // Update agents
    updateAgents(agents) {
        // Update dashboard agents list
        const agentsList = document.getElementById('agentsList');
        if (agentsList) {
            agentsList.innerHTML = agents.map(agent => `
                <div class="agent-item">
                    <span class="agent-name">${agent.type} Agent</span>
                    <span class="agent-status ${agent.status || 'offline'}">${agent.status || 'Offline'}</span>
                </div>
            `).join('');
        }
    }

    // Update captures
    updateCaptures(captures) {
        const tbody = document.getElementById('capturesTableBody');
        if (tbody) {
            if (captures.length === 0) {
                tbody.innerHTML = '<tr class="no-data"><td colspan="8">No captures yet</td></tr>';
            } else {
                tbody.innerHTML = captures.map(capture => `
                    <tr onclick="cozenApp.showCaptureDetails('${capture.id}')">
                        <td>${capture.id.substring(0, 8)}...</td>
                        <td>${capture.session_id ? capture.session_id.substring(0, 8) + '...' : '-'}</td>
                        <td><span class="badge">${capture.request_method || '-'}</span></td>
                        <td>${capture.request_url ? capture.request_url.substring(0, 30) + '...' : '-'}</td>
                        <td><span class="badge">${capture.response_status || '-'}</span></td>
                        <td>${capture.is_sensitive ? '<span class="badge badge-sensitive">Yes</span>' : '<span class="badge">No</span>'}</td>
                        <td>${capture.captured_at ? new Date(capture.captured_at).toLocaleTimeString() : '-'}</td>
                        <td><button class="btn btn-secondary btn-sm" onclick="event.stopPropagation(); cozenApp.showCaptureDetails('${capture.id}')">View</button></td>
                    </tr>
                `).join('');
            }
        }
    }

    // Update sessions
    updateSessions(sessions) {
        const sessionList = document.getElementById('sessionList');
        if (sessionList) {
            sessionList.innerHTML = sessions.sessions.map(session => `
                <div class="session-item" data-session="${session}" onclick="cozenApp.switchSession('${session}')">
                    <span class="session-name">${session}</span>
                </div>
            `).join('');
        }

        // Update WebSocket client count
        const wsClientsEl = document.getElementById('wsClients');
        if (wsClientsEl) {
            this.api.wsHealthCheck().then(data => {
                wsClientsEl.textContent = data.ws_clients || 0;
            }).catch(() => {
                wsClientsEl.textContent = 0;
            });
        }
    }

    // Load page-specific data
    async loadPageData(page) {
        try {
            switch (page) {
                case 'dashboard':
                    await this.refreshDashboard();
                    break;
                case 'agents':
                    await this.refreshAgents();
                    break;
                case 'proxy':
                    await this.refreshProxy();
                    break;
                case 'captures':
                    await this.refreshCaptures();
                    break;
                case 'chat':
                    await this.refreshChat();
                    break;
                case 'targets':
                    await this.refreshTargets();
                    break;
                case 'reports':
                    await this.refreshReports();
                    break;
                case 'settings':
                    await this.refreshSettings();
                    break;
            }
        } catch (error) {
            console.error(`Failed to load ${page} data:`, error);
        }
    }

    // Refresh dashboard
    async refreshDashboard() {
        const [proxyStatus, proxyStats, agents, captures, sessions] = await Promise.all([
            this.api.getProxyStatus(),
            this.api.getProxyStats(),
            this.api.getAgents(),
            this.api.getCaptures(),
            this.api.getSessions()
        ]);

        this.updateProxyStatus(proxyStatus);
        this.updateProxyStats(proxyStats);
        this.updateAgents(agents);
        this.updateCaptures(captures);
        this.updateSessions(sessions);
    }

    // Refresh agents page
    async refreshAgents() {
        const agents = await this.api.getAgents();
        // The agents page will handle rendering
        if (window.cozenAgentsPage) {
            window.cozenAgentsPage.renderAgents(agents);
        }
    }

    // Refresh proxy page
    async refreshProxy() {
        const [config, stats, caStats] = await Promise.all([
            this.api.getProxyConfig(),
            this.api.getProxyStats(),
            this.api.getCAStats()
        ]);

        this.updateProxyConfig(config);
        this.updateProxyStats(stats);
        
        const caStatsEl = document.getElementById('caStats');
        if (caStatsEl) {
            caStatsEl.innerHTML = `
                <p><strong>Cached Certificates:</strong> ${caStats.cached_certs || 0}</p>
                <p><strong>Root CA:</strong> ${caStats.root_ca || '-'}</p>
                <p><strong>Cert Directory:</strong> ${caStats.cert_dir || '-'}</p>
            `;
        }
    }

    // Refresh captures page
    async refreshCaptures() {
        const captures = await this.api.getCaptures();
        this.updateCaptures(captures);
    }

    // Refresh chat page
    async refreshChat() {
        // Chat page manages its own state
        if (window.cozenChatPage) {
            await window.cozenChatPage.refresh();
        }
    }

    // Refresh settings page
    async refreshTargets() {
        if (window.cozenTargetsPage) {
            await window.cozenTargetsPage.refresh();
        }
    }

    async refreshReports() {
        if (window.cozenReportsPage) {
            await window.cozenReportsPage.refresh();
        }
    }

    async refreshSettings() {
        const setText = (id, value) => {
            const el = document.getElementById(id);
            if (el) {
                el.textContent = (value !== undefined && value !== null && value !== '')
                    ? value
                    : '-';
            }
        };

        try {
            // This used to be an empty stub, so every field stayed at "-".
            const config = await this.api.getSystemConfig();
            const db = (config && config.database) || {};
            const server = (config && config.server) || {};

            setText('dbHost', db.host);
            setText('dbPort', db.port);
            setText('dbName', db.database);
            setText('serverHost', server.host);
            setText('serverPort', server.port);

            // The model pool lives on this page too.
            if (window.cozenPoolPage) {
                window.cozenPoolPage.refresh();
            }
        } catch (error) {
            console.error('Failed to load settings:', error);
            ['dbHost', 'dbPort', 'dbName', 'serverHost', 'serverPort']
                .forEach((id) => setText(id, null));
        }
    }

    // Show capture details modal
    async showCaptureDetails(id) {
        try {
            const capture = await this.api.getCapture(id);
            const modal = document.getElementById('captureModal');
            const modalBody = document.getElementById('captureModalBody');
            
            if (modal && modalBody) {
                modalBody.innerHTML = `
                    <div class="capture-detail">
                        <h3>Request</h3>
                        <div class="detail-section">
                            <p><strong>ID:</strong> ${capture.id}</p>
                            <p><strong>Session:</strong> ${capture.session_id || '-'}</p>
                            <p><strong>Method:</strong> ${capture.request_method || '-'}</p>
                            <p><strong>URL:</strong> ${capture.request_url || '-'}</p>
                            <p><strong>Headers:</strong></p>
                            <pre>${JSON.stringify(capture.request_headers || {}, null, 2)}</pre>
                            ${capture.request_body ? `<p><strong>Body:</strong></p><pre>${capture.request_body.substring(0, 1000)}${capture.request_body.length > 1000 ? '...' : ''}</pre>` : ''}
                        </div>
                        
                        <h3>Response</h3>
                        <div class="detail-section">
                            <p><strong>Status:</strong> ${capture.response_status || '-'}</p>
                            <p><strong>Headers:</strong></p>
                            <pre>${JSON.stringify(capture.response_headers || {}, null, 2)}</pre>
                            ${capture.response_body ? `<p><strong>Body:</strong></p><pre>${capture.response_body.substring(0, 1000)}${capture.response_body.length > 1000 ? '...' : ''}</pre>` : ''}
                        </div>
                        
                        <h3>Metadata</h3>
                        <div class="detail-section">
                            <p><strong>Is HTTPS:</strong> ${capture.is_https ? 'Yes' : 'No'}</p>
                            <p><strong>Is Sensitive:</strong> ${capture.is_sensitive ? 'Yes' : 'No'}</p>
                            ${capture.sensitive_fields && capture.sensitive_fields.length > 0 ? `<p><strong>Sensitive Fields:</strong> ${capture.sensitive_fields.join(', ')}</p>` : ''}
                            <p><strong>Captured At:</strong> ${capture.captured_at ? new Date(capture.captured_at).toLocaleString() : '-'}</p>
                            <p><strong>Duration:</strong> ${capture.duration || '-'}</p>
                        </div>
                    </div>
                `;
                
                modal.classList.add('active');
            }
        } catch (error) {
            console.error('Failed to load capture details:', error);
            this.showNotification('Failed to load capture details', 'error');
        }
    }

    // Close capture details modal
    closeCaptureDetails() {
        const modal = document.getElementById('captureModal');
        if (modal) {
            modal.classList.remove('active');
        }
    }

    // Switch session in chat
    switchSession(sessionId) {
        // Update active session in UI
        document.querySelectorAll('.session-item').forEach(item => {
            item.classList.remove('active');
            if (item.dataset.session === sessionId) {
                item.classList.add('active');
            }
        });

        // Update session ID
        window.cozenSessionId = sessionId;
        
        // Notify chat page
        if (window.cozenChatPage) {
            window.cozenChatPage.switchSession(sessionId);
        }
    }

    // Setup WebSocket message handlers
    setupWebSocketHandlers() {
        // Agent status updates
        this.api.onMessage('agent_status', (message) => {
            this.updateAgentStatus(message);
        });

        // Task updates
        this.api.onMessage('task_update', (message) => {
            this.updateTaskStatus(message);
        });

        // Findings
        this.api.onMessage('finding', (message) => {
            this.showFinding(message);
        });

        // Progress updates
        this.api.onMessage('progress', (message) => {
            this.showProgress(message);
        });

        // Chat messages are handled by CozenChatPage, which registers its own
        // 'chat' handler. Registering a second one here rendered every
        // incoming message twice.

        // Connection events
        this.api.onMessage('ws_connect', (message) => {
            this.showNotification('Connected to WebSocket', 'success');
        });

        this.api.onMessage('ws_disconnect', (message) => {
            this.showNotification('Disconnected from WebSocket', 'warning');
        });

        this.api.onMessage('ws_error', (message) => {
            this.showNotification('WebSocket error: ' + (message.error || 'Unknown'), 'error');
        });
    }

    // Update agent status from WebSocket
    updateAgentStatus(message) {
        const agentsList = document.getElementById('agentsList');
        if (agentsList) {
            const agentItems = agentsList.querySelectorAll('.agent-item');
            agentItems.forEach(item => {
                const name = item.querySelector('.agent-name').textContent;
                if (name.includes(message.data.agent_id)) {
                    const statusEl = item.querySelector('.agent-status');
                    if (statusEl) {
                        statusEl.className = `agent-status ${message.data.status}`;
                        statusEl.textContent = message.data.status;
                    }
                }
            });
        }
    }

    // Update task status from WebSocket
    updateTaskStatus(message) {
        // Could be enhanced to update task lists in UI
        console.log('Task update:', message);
    }

    // Show finding from WebSocket
    showFinding(message) {
        this.showNotification(`New Finding: ${message.data.severity || 'Unknown'} - ${message.data.title || message.data.id || 'Unknown'}`, 'warning');
    }

    // Show progress from WebSocket
    showProgress(message) {
        // Could be enhanced to show progress bars in UI
        console.log('Progress:', message);
    }

    // Setup periodic updates
    setupPeriodicUpdates() {
        // Refresh stats every 10 seconds
        this.statsInterval = setInterval(async () => {
            try {
                const stats = await this.api.getProxyStats();
                this.updateProxyStats(stats);
                
                const sessions = await this.api.getSessions();
                this.updateSessions(sessions);
            } catch (error) {
                console.error('Periodic stats update failed:', error);
            }
        }, 10000);

        // Refresh captures every 15 seconds
        this.capturesInterval = setInterval(async () => {
            try {
                const captures = await this.api.getCaptures();
                this.updateCaptures(captures);
            } catch (error) {
                console.error('Periodic captures update failed:', error);
            }
        }, 15000);
    }

    // Setup window events
    setupWindowEvents() {
        // Close modal on escape key
        window.addEventListener('keydown', (e) => {
            if (e.key === 'Escape') {
                this.closeCaptureDetails();
            }
        });
    }

    // Show notification
    showNotification(message, type = 'info') {
        // Create notification element
        const notification = document.createElement('div');
        notification.className = `notification notification-${type}`;
        notification.innerHTML = `
            <span class="notification-icon">
                ${type === 'success' ? '✓' : type === 'error' ? '✗' : type === 'warning' ? '⚠' : 'ℹ'}
            </span>
            <span class="notification-message">${message}</span>
        `;

        // Style the notification
        Object.assign(notification.style, {
            position: 'fixed',
            bottom: '20px',
            right: '20px',
            padding: '1rem 1.5rem',
            background: type === 'success' ? '#10b981' : type === 'error' ? '#ef4444' : type === 'warning' ? '#f59e0b' : '#3b82f6',
            color: 'white',
            borderRadius: '8px',
            fontSize: '0.875rem',
            fontWeight: '500',
            zIndex: '10000',
            boxShadow: '0 4px 12px rgba(0, 0, 0, 0.3)',
            animation: 'slideIn 0.3s ease'
        });

        // Add to body
        document.body.appendChild(notification);

        // Auto remove after 5 seconds
        setTimeout(() => {
            notification.style.animation = 'slideOut 0.3s ease';
            setTimeout(() => notification.remove(), 300);
        }, 5000);

        // Add animation keyframes if not exists
        if (!document.getElementById('notificationStyles')) {
            const style = document.createElement('style');
            style.id = 'notificationStyles';
            style.textContent = `
                @keyframes slideIn {
                    from { transform: translateX(100%); opacity: 0; }
                    to { transform: translateX(0); opacity: 1; }
                }
                @keyframes slideOut {
                    from { transform: translateX(0); opacity: 1; }
                    to { transform: translateX(100%); opacity: 0; }
                }
                .notification {
                    display: flex;
                    align-items: center;
                    gap: 0.5rem;
                }
                .notification-icon {
                    font-size: 1.25rem;
                }
            `;
            document.head.appendChild(style);
        }
    }

    // Show global loading overlay
    showLoading(message = 'Loading...') {
        const overlay = document.getElementById('globalLoading');
        if (overlay) {
            const msgEl = overlay.querySelector('p');
            if (msgEl) msgEl.textContent = message;
            overlay.classList.add('active');
        }
    }

    // Hide global loading overlay
    hideLoading() {
        const overlay = document.getElementById('globalLoading');
        if (overlay) {
            overlay.classList.remove('active');
        }
    }

    // Show loading on a button
    showButtonLoading(button, message = 'Loading...') {
        if (!button) return;
        button.classList.add('loading');
        const originalText = button.textContent || button.innerText;
        button.dataset.originalText = originalText;
    }

    // Hide loading on a button
    hideButtonLoading(button) {
        if (!button) return;
        button.classList.remove('loading');
        if (button.dataset.originalText) {
            button.textContent = button.dataset.originalText;
            delete button.dataset.originalText;
        }
    }

    // Show loading on a card/element
    showElementLoading(element) {
        if (element) {
            element.classList.add('loading');
        }
    }

    // Hide loading on a card/element
    hideElementLoading(element) {
        if (element) {
            element.classList.remove('loading');
        }
    }
}

// Global functions for HTML onclick handlers
function startProxy() {
    if (window.cozenApp) {
        const btn = document.getElementById('startProxyBtn');
        if (btn) {
            window.cozenApp.showButtonLoading(btn, 'Starting...');
            btn.disabled = true;
        }
        window.cozenApp.api.startProxy().then(() => {
            window.cozenApp.showNotification('Proxy started', 'success');
            window.cozenApp.refreshDashboard();
            if (btn) {
                window.cozenApp.hideButtonLoading(btn);
                btn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to start proxy: ' + error.message, 'error');
            if (btn) {
                window.cozenApp.hideButtonLoading(btn);
                btn.disabled = false;
            }
        });
    }
}

function stopProxy() {
    if (window.cozenApp) {
        const btn = document.getElementById('stopProxyBtn');
        if (btn) {
            window.cozenApp.showButtonLoading(btn, 'Stopping...');
            btn.disabled = true;
        }
        window.cozenApp.api.stopProxy().then(() => {
            window.cozenApp.showNotification('Proxy stopped', 'success');
            window.cozenApp.refreshDashboard();
            if (btn) {
                window.cozenApp.hideButtonLoading(btn);
                btn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to stop proxy: ' + error.message, 'error');
            if (btn) {
                window.cozenApp.hideButtonLoading(btn);
                btn.disabled = false;
            }
        });
    }
}

function restartProxy() {
    if (window.cozenApp) {
        const restartBtn = document.querySelector('.action-buttons button:nth-child(3)');
        if (restartBtn && restartBtn.textContent.includes('Restart')) {
            window.cozenApp.showButtonLoading(restartBtn, 'Restarting...');
            restartBtn.disabled = true;
        }
        window.cozenApp.api.restartProxy().then(() => {
            window.cozenApp.showNotification('Proxy restarting...', 'success');
            setTimeout(() => window.cozenApp.refreshDashboard(), 1000);
            if (restartBtn) {
                window.cozenApp.hideButtonLoading(restartBtn);
                restartBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to restart proxy: ' + error.message, 'error');
            if (restartBtn) {
                window.cozenApp.hideButtonLoading(restartBtn);
                restartBtn.disabled = false;
            }
        });
    }
}

function downloadCACert() {
    if (window.cozenApp) {
        const downloadBtn = document.querySelector('.ca-info .btn-primary');
        if (downloadBtn) {
            window.cozenApp.showButtonLoading(downloadBtn, 'Downloading...');
            downloadBtn.disabled = true;
        }
        window.cozenApp.api.getCACert().then(cert => {
            const blob = new Blob([cert], { type: 'application/x-pem-file' });
            const url = URL.createObjectURL(blob);
            const a = document.createElement('a');
            a.href = url;
            a.download = 'cozen-root-ca.crt';
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
            window.cozenApp.showNotification('CA certificate downloaded', 'success');
            if (downloadBtn) {
                window.cozenApp.hideButtonLoading(downloadBtn);
                downloadBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to download CA certificate: ' + error.message, 'error');
            if (downloadBtn) {
                window.cozenApp.hideButtonLoading(downloadBtn);
                downloadBtn.disabled = false;
            }
        });
    }
}

function searchCaptures() {
    if (window.cozenApp) {
        const searchBtn = document.querySelector('.search-bar .btn-primary');
        if (searchBtn) {
            window.cozenApp.showButtonLoading(searchBtn, 'Searching...');
            searchBtn.disabled = true;
        }
        
        const query = document.getElementById('captureSearch').value;
        const filter = document.getElementById('captureFilter').value;
        
        const filters = {};
        if (query) filters.url = query;
        if (filter === 'sensitive') filters.is_sensitive = true;
        if (filter === 'https') filters.is_https = true;
        
        window.cozenApp.api.searchCaptures(filters).then(captures => {
            window.cozenApp.updateCaptures(captures);
            if (searchBtn) {
                window.cozenApp.hideButtonLoading(searchBtn);
                searchBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Search failed: ' + error.message, 'error');
            if (searchBtn) {
                window.cozenApp.hideButtonLoading(searchBtn);
                searchBtn.disabled = false;
            }
        });
    }
}

function clearCaptureSearch() {
    document.getElementById('captureSearch').value = '';
    document.getElementById('captureFilter').value = '';
    if (window.cozenApp) {
        window.cozenApp.refreshCaptures();
    }
}

function clearAllCaptures() {
    if (window.cozenApp) {
        const clearBtn = document.querySelector('.action-bar .btn-danger');
        if (confirm('Are you sure you want to clear all captures?')) {
            if (clearBtn) {
                window.cozenApp.showButtonLoading(clearBtn, 'Clearing...');
                clearBtn.disabled = true;
            }
            window.cozenApp.api.clearCaptures().then(() => {
                window.cozenApp.showNotification('All captures cleared', 'success');
                window.cozenApp.refreshCaptures();
                if (clearBtn) {
                    window.cozenApp.hideButtonLoading(clearBtn);
                    clearBtn.disabled = false;
                }
            }).catch(error => {
                window.cozenApp.showNotification('Failed to clear captures: ' + error.message, 'error');
                if (clearBtn) {
                    window.cozenApp.hideButtonLoading(clearBtn);
                    clearBtn.disabled = false;
                }
            });
        }
    }
}

function closeCaptureModal() {
    if (window.cozenApp) {
        window.cozenApp.closeCaptureDetails();
    }
}

// Initialize app when DOM is loaded
document.addEventListener('DOMContentLoaded', () => {
    window.cozenApp = new CozenApp();
});
