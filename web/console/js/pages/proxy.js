// Proxy Page for Cozen Console
// Manages proxy-specific functionality

class CozenProxyPage {
    constructor() {
        this.api = window.cozenAPI;
        this.init();
    }

    init() {
        // Proxy-specific initialization
        console.log('Proxy page initialized');
        
        // Setup event listeners
        this.setupEventListeners();
    }

    setupEventListeners() {
        // Proxy control buttons
        const startProxyBtn = document.querySelector('#page-proxy .btn.btn-primary');
        const stopProxyBtn = document.querySelector('#page-proxy .btn.btn-secondary');
        
        if (startProxyBtn && !startProxyBtn.onclick) {
            startProxyBtn.addEventListener('click', (e) => {
                e.preventDefault();
                startProxy();
            });
        }

        if (stopProxyBtn && !stopProxyBtn.onclick) {
            stopProxyBtn.addEventListener('click', (e) => {
                e.preventDefault();
                stopProxy();
            });
        }
    }

    // Refresh proxy data
    async refresh() {
        if (window.cozenApp) {
            await window.cozenApp.refreshProxy();
        }
    }
}

// Initialize proxy page when DOM is loaded
if (document.getElementById('page-proxy')) {
    window.cozenProxyPage = new CozenProxyPage();
}
