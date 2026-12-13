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
                    <p><strong>State:</strong> ${agent.state || 'Unknown'}</p>
                </div>
                <div class="agent-card-footer">
                    <button class="btn btn-primary btn-sm" onclick="startAgent('${agent.id}')">Start</button>
                    <button class="btn btn-secondary btn-sm" onclick="stopAgent('${agent.id}')">Stop</button>
                    <button class="btn btn-secondary btn-sm" onclick="getAgentStatus('${agent.id}')">Status</button>
                </div>
            </div>
        `;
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
        window.cozenApp.api.startAgent(agentId).then(() => {
            window.cozenApp.showNotification(`Agent ${agentId} started`, 'success');
            if (window.cozenAgentsPage) {
                window.cozenAgentsPage.refresh();
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to start agent: ' + error.message, 'error');
        });
    }
}

function stopAgent(agentId) {
    if (window.cozenApp) {
        window.cozenApp.api.stopAgent(agentId).then(() => {
            window.cozenApp.showNotification(`Agent ${agentId} stopped`, 'success');
            if (window.cozenAgentsPage) {
                window.cozenAgentsPage.refresh();
            }
        }).catch(error => {
            window.cozenApp.showNotification('Failed to stop agent: ' + error.message, 'error');
        });
    }
}

function getAgentStatus(agentId) {
    if (window.cozenApp) {
        window.cozenApp.api.getAgentStatus(agentId).then(status => {
            window.cozenApp.showNotification(`Agent ${agentId} status: ${status.status}`, 'info');
        }).catch(error => {
            window.cozenApp.showNotification('Failed to get agent status: ' + error.message, 'error');
        });
    }
}
