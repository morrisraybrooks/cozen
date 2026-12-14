// Targets page: submit a goal (the front door to the agent pipeline) and
// watch its intents progress.
class CozenTargetsPage {
    constructor(api) {
        this.api = api;
    }

    setStatus(text, kind) {
        const el = document.getElementById('goalStatus');
        if (!el) {
            return;
        }
        el.textContent = text || '';
        el.className = 'pool-status' + (kind ? ' ' + kind : '');
    }

    async submit() {
        const title = document.getElementById('goalTitle').value.trim();
        const target = document.getElementById('goalTarget').value.trim();
        const targetType = document.getElementById('goalTargetType').value;
        const scope = document.getElementById('goalScope').value.trim();
        const authorized = document.getElementById('goalAuthorized').checked;

        if (!title) {
            this.setStatus('Give it something to do.', 'error');
            return;
        }
        if (!target) {
            this.setStatus('Enter a target.', 'error');
            return;
        }
        if (!authorized) {
            this.setStatus('Tick the authorization box first.', 'error');
            return;
        }

        this.setStatus('Launching...', '');
        try {
            await this.api.createGoal({
                title: title,
                target: target,
                target_type: targetType,
                scope: scope,
                authorized: true
            });
            this.setStatus('Launched. The Planner will pick it up.', 'ok');
            document.getElementById('goalTitle').value = '';
            document.getElementById('goalTarget').value = '';
            document.getElementById('goalScope').value = '';
            document.getElementById('goalAuthorized').checked = false;
            this.refresh();
        } catch (error) {
            this.setStatus(error.message, 'error');
        }
    }

    escape(value) {
        const div = document.createElement('div');
        div.textContent = value === undefined || value === null ? '' : String(value);
        return div.innerHTML;
    }

    async refresh() {
        const host = document.getElementById('goalsList');
        if (!host) {
            return;
        }
        try {
            const data = await this.api.listGoals();
            const goals = (data && data.goals) || [];
            if (goals.length === 0) {
                host.innerHTML = '<p class="goals-empty">No targets yet.</p>';
                return;
            }
            host.innerHTML = goals.map((g) => {
                const progress = g.intents > 0
                    ? `${g.completed}/${g.intents} done` + (g.failed ? `, ${g.failed} failed` : '')
                    : 'waiting for the Planner';
                return `
                <div class="goal-row">
                    <div class="goal-main">
                        <span class="goal-title">${this.escape(g.title)}</span>
                        <span class="goal-target">${this.escape(g.target)}</span>
                    </div>
                    <div class="goal-meta">
                        <span class="goal-badge status-${this.escape(g.status)}">${this.escape(g.status)}</span>
                        <span class="goal-progress">${this.escape(progress)}</span>
                        <span class="goal-time">${this.escape(g.created_at)}</span>
                    </div>
                </div>`;
            }).join('');
        } catch (error) {
            host.innerHTML = '<p class="goals-empty">Could not load targets: ' +
                this.escape(error.message) + '</p>';
        }
    }
}

function submitGoal() {
    if (window.cozenTargetsPage) {
        window.cozenTargetsPage.submit();
    }
}

function reloadGoals() {
    if (window.cozenTargetsPage) {
        window.cozenTargetsPage.refresh();
    }
}

document.addEventListener('DOMContentLoaded', () => {
    if (window.cozenAPI) {
        window.cozenTargetsPage = new CozenTargetsPage(window.cozenAPI);
        console.log('Targets page initialized');
    }
});
