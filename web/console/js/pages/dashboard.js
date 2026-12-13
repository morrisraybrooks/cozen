// Dashboard Page for Cozen Console
// Manages dashboard-specific functionality

class CozenDashboardPage {
    constructor() {
        this.api = window.cozenAPI;
        this.init();
    }

    init() {
        // Dashboard-specific initialization
        console.log('Dashboard page initialized');
        
        // Setup event listeners
        this.setupEventListeners();
    }

    setupEventListeners() {
        // Proxy control buttons
        const startProxyBtn = document.getElementById('startProxyBtn');
        const stopProxyBtn = document.getElementById('stopProxyBtn');
        
        if (startProxyBtn) {
            startProxyBtn.addEventListener('click', (e) => {
                e.preventDefault();
                startProxy();
            });
        }

        if (stopProxyBtn) {
            stopProxyBtn.addEventListener('click', (e) => {
                e.preventDefault();
                stopProxy();
            });
        }
    }

    // Refresh dashboard data
    async refresh() {
        if (window.cozenApp) {
            await window.cozenApp.refreshDashboard();
        }
    }
}

// Initialize dashboard page when DOM is loaded
if (document.getElementById('page-dashboard')) {
    window.cozenDashboardPage = new CozenDashboardPage();
}
