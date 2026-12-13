// Captures Page for Cozen Console
// Manages capture-specific functionality

class CozenCapturesPage {
    constructor() {
        this.api = window.cozenAPI;
        this.init();
    }

    init() {
        // Captures-specific initialization
        console.log('Captures page initialized');
        
        // Setup event listeners
        this.setupEventListeners();
    }

    setupEventListeners() {
        // Search input
        const searchInput = document.getElementById('captureSearch');
        if (searchInput) {
            searchInput.addEventListener('keypress', (e) => {
                if (e.key === 'Enter') {
                    searchCaptures();
                }
            });
        }

        // Filter select
        const filterSelect = document.getElementById('captureFilter');
        if (filterSelect) {
            filterSelect.addEventListener('change', () => {
                searchCaptures();
            });
        }
    }

    // Refresh captures data
    async refresh() {
        if (window.cozenApp) {
            await window.cozenApp.refreshCaptures();
        }
    }
}

// Initialize captures page when DOM is loaded
if (document.getElementById('page-captures')) {
    window.cozenCapturesPage = new CozenCapturesPage();
}
