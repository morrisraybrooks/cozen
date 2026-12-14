// Agents Page for Cozen Console
// Manages agent-specific functionality

class CozenAgentsPage {
    constructor() {
        this.api = window.cozenAPI;
        this.agentsGrid = document.getElementById('agentsGrid');
        this.init();
    }

    init() {
        if (!this.agentsGrid) return;

        this.renderAgents([]);
        this.refresh();
    }

    // Render agents in the grid
    renderAgents(agents) {
        if (!this.agentsGrid) return;

        this.agentsGrid.innerHTML = agents.map(agent => this.createAgentCard(agent)).join('');
    }

    // Create an agent card
    createAgentCard(agent) {
        const statusColor = this.getStatusColor(agent.status);
        
        return `
            <div class="agent-card" data-agent-id="${agent.id}">
                <div class="agent-card-header">
                    <h3>${agent.type} Agent</h3>
                    <span class="agent-status-badge ${statusColor}">${agent.status || 'Offline'}</span>
                </div>
                <div class="agent-card-body">
                    <p><strong>ID:</strong> ${agent.id}</p>
                    <p><strong>Type:</strong> ${agent.type}</p>
                    <p><strong>State:</strong> ${this.formatState(agent.state)}</p>
                </div>
                <div class="agent-card-footer">
                    <button class="btn btn-primary btn-sm" onclick="startAgent('${agent.id}')">Start</button>
                    <button class="btn btn-secondary btn-sm" onclick="stopAgent('${agent.id}')">Stop</button>
                    <button class="btn btn-secondary btn-sm" onclick="getAgentStatus('${agent.id}')">Status</button>
                </div>
            </div>
        `;
    }

    // The API sends state as an object, which rendered as "[object Object]".
    // Show the phase plus the counts that are actually useful at a glance.
    formatState(state) {
        if (!state) {
            return 'Unknown';
        }
        if (typeof state !== 'object') {
            return String(state);
        }

        const parts = [];
        if (state.phase) {
            parts.push(String(state.phase).replace(/_/g, ' '));
        }
        if (typeof state.messages_handled === 'number') {
            parts.push(`${state.messages_handled} msg`);
        }
        if (typeof state.uptime_seconds === 'number') {
            parts.push(`up ${this.formatDuration(state.uptime_seconds)}`);
        }
        if (state.last_error) {
            parts.push(`error: ${state.last_error}`);
        }

        return parts.length ? parts.join(' \u00b7 ') : 'Unknown';
    }

    formatDuration(totalSeconds) {
        const s = Math.max(0, Math.floor(totalSeconds));
        if (s < 60) {
            return `${s}s`;
        }
        if (s < 3600) {
            return `${Math.floor(s / 60)}m`;
        }
        if (s < 86400) {
            return `${Math.floor(s / 3600)}h`;
        }
        return `${Math.floor(s / 86400)}d`;
    }

    // Get status color class
    getStatusColor(status) {
        switch (status?.toLowerCase()) {
            case 'running':
            case 'online':
                return 'online';
            case 'stopped':
            case 'offline':
                return 'offline';
            case 'busy':
            case 'working':
                return 'busy';
            case 'idle':
                return 'idle';
            default:
                return 'offline';
        }
    }

    // Refresh agents data
    async refresh() {
        try {
            const agents = await this.api.getAgents();
            this.renderAgents(agents);
        } catch (error) {
            console.error('Failed to refresh agents:', error);
            if (window.cozenApp) {
                window.cozenApp.showNotification('Failed to load agents: ' + error.message, 'error');
            }
        }
    }
}

// Initialize agents page when DOM is loaded
if (document.getElementById('page-agents')) {
    window.cozenAgentsPage = new CozenAgentsPage();
}

// Global functions for HTML onclick
function startAgent(agentId) {
    if (window.cozenApp) {
        const card = document.querySelector(`[data-agent-id="${agentId}"]`);
        const startBtn = card ? card.querySelector('.btn-primary') : null;
        if (startBtn) {
            window.cozenApp.showButtonLoading(startBtn, 'Starting...');
            startBtn.disabled = true;
        }
        window.cozenApp.api.startAgent(agentId).then(() => {
            window.cozenApp.showNotification(`Agent ${agentId} started`, 'success');
            if (window.cozenAgentsPage) {
                window.cozenAgentsPage.refresh();
            }
            if (startBtn) {
                window.cozenApp.hideButtonLoading(startBtn);
                startBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to start agent: ' + error.message, 'error');
            if (startBtn) {
                window.cozenApp.hideButtonLoading(startBtn);
                startBtn.disabled = false;
            }
        });
    }
}

function stopAgent(agentId) {
    if (window.cozenApp) {
        const card = document.querySelector(`[data-agent-id="${agentId}"]`);
        const stopBtn = card ? card.querySelector('.btn-secondary:nth-of-type(1)') : null;
        if (stopBtn) {
            window.cozenApp.showButtonLoading(stopBtn, 'Stopping...');
            stopBtn.disabled = true;
        }
        window.cozenApp.api.stopAgent(agentId).then(() => {
            window.cozenApp.showNotification(`Agent ${agentId} stopped`, 'success');
            if (window.cozenAgentsPage) {
                window.cozenAgentsPage.refresh();
            }
            if (stopBtn) {
                window.cozenApp.hideButtonLoading(stopBtn);
                stopBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to stop agent: ' + error.message, 'error');
            if (stopBtn) {
                window.cozenApp.hideButtonLoading(stopBtn);
                stopBtn.disabled = false;
            }
        });
    }
}

function getAgentStatus(agentId) {
    if (window.cozenApp) {
        const card = document.querySelector(`[data-agent-id="${agentId}"]`);
        const statusBtn = card ? card.querySelector('.btn-secondary:nth-of-type(2)') : null;
        if (statusBtn) {
            window.cozenApp.showButtonLoading(statusBtn, 'Checking...');
            statusBtn.disabled = true;
        }
        window.cozenApp.api.getAgentStatus(agentId).then(status => {
            window.cozenApp.showNotification(`Agent ${agentId} status: ${status.status}`, 'info');
            if (statusBtn) {
                window.cozenApp.hideButtonLoading(statusBtn);
                statusBtn.disabled = false;
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to get agent status: ' + error.message, 'error');
            if (statusBtn) {
                window.cozenApp.hideButtonLoading(statusBtn);
                statusBtn.disabled = false;
            }
        });
    }
}
