// Model pool: endpoints and per-agent assignment, on the Settings page.
//
// API keys never leave the server in plain text. The server sends a mask
// in their place, and sending the mask back means "keep the stored key".
const POOL_MASK = '__COZEN_KEEP__';

class CozenPoolPage {
    constructor(api) {
        this.api = api;
        this.config = { models: [], assignments: {}, default_cooldown_seconds: 60 };
        this.health = [];
        this.roles = [];
        this.loaded = false;
    }

    async refresh() {
        try {
            const data = await this.api.getLLMPool();
            this.config = data.config || { models: [], assignments: {} };
            this.config.models = this.config.models || [];
            this.config.assignments = this.config.assignments || {};
            this.health = data.health || [];
            this.roles = data.roles || [];
            this.loaded = true;
            this.render();
        } catch (error) {
            this.setStatus('Could not load the models: ' + error.message, 'error');
        }
    }

    setStatus(text, kind) {
        const el = document.getElementById('poolStatus');
        if (!el) {
            return;
        }
        el.textContent = text || '';
        el.className = 'pool-status' + (kind ? ' ' + kind : '');
    }

    healthFor(name) {
        return this.health.find((h) => h.name === name);
    }

    escape(value) {
        const div = document.createElement('div');
        div.textContent = value === undefined || value === null ? '' : String(value);
        return div.innerHTML;
    }

    render() {
        this.renderModels();
        this.renderAssignments();
    }

    renderModels() {
        const host = document.getElementById('poolModels');
        if (!host) {
            return;
        }

        if (this.config.models.length === 0) {
            host.innerHTML = '<p class="pool-empty">No models yet. ' +
                'Add one to let the agents think.</p>';
            return;
        }

        host.innerHTML = this.config.models.map((m, i) => {
            const health = this.healthFor(m.name);
            let badge = '<span class="pool-badge unknown">not used yet</span>';
            if (health && (health.successes || health.failures)) {
                badge = health.available
                    ? '<span class="pool-badge ok">ready</span>'
                    : '<span class="pool-badge cooling">cooling down</span>';
            }
            if (!m.enabled) {
                badge = '<span class="pool-badge off">off</span>';
            }

            const counts = health
                ? `${health.successes || 0} ok / ${health.failures || 0} failed`
                : '';
            const lastError = health && health.last_error
                ? `<p class="pool-error">Last error: ${this.escape(health.last_error)}</p>`
                : '';

            return `
            <div class="pool-model" data-index="${i}">
                <div class="pool-model-head">
                    <input class="pool-input pool-name" type="text" value="${this.escape(m.name)}"
                           placeholder="name, e.g. runpod-cheap"
                           oninput="poolField(${i}, 'name', this.value)">
                    ${badge}
                    <span class="pool-counts">${this.escape(counts)}</span>
                    <button class="btn btn-secondary btn-sm" onclick="testPoolModel(${i})">Test</button>
                    <button class="btn btn-secondary btn-sm" onclick="removePoolModel(${i})">Remove</button>
                </div>
                <div class="pool-model-grid">
                    <label>Endpoint URL
                        <input class="pool-input" type="text" value="${this.escape(m.base_url)}"
                               placeholder="https://xxxx-8000.proxy.runpod.net/v1"
                               oninput="poolField(${i}, 'base_url', this.value)">
                    </label>
                    <label>Model name
                        <input class="pool-input" type="text" value="${this.escape(m.model)}"
                               placeholder="e.g. Qwen/Qwen2.5-7B-Instruct"
                               oninput="poolField(${i}, 'model', this.value)">
                    </label>
                    <label><span class="pool-label-line">API key from this env var <span class="pool-pref">preferred</span></span>
                        <input class="pool-input" type="text" value="${this.escape(m.api_key_env)}"
                               placeholder="e.g. ANTHROPIC_API_KEY"
                               oninput="poolField(${i}, 'api_key_env', this.value)">
                    </label>
                    <label>API key, typed in
                        <input class="pool-input" type="password" value="${this.escape(m.api_key)}"
                               placeholder="${m.api_key_env ? 'not used: the env var wins' : 'blank if the pod needs none'}"
                               oninput="poolField(${i}, 'api_key', this.value)">
                    </label>
                    <label>API style
                        <select class="pool-input" onchange="poolField(${i}, 'kind', this.value)">
                            <option value="openai" ${m.kind !== 'anthropic' ? 'selected' : ''}>OpenAI compatible</option>
                            <option value="anthropic" ${m.kind === 'anthropic' ? 'selected' : ''}>Anthropic</option>
                        </select>
                    </label>
                    <label>Priority
                        <input class="pool-input" type="number" value="${this.escape(m.priority)}"
                               oninput="poolField(${i}, 'priority', this.value)">
                    </label>
                    <label>Cooldown (seconds)
                        <input class="pool-input" type="number" value="${this.escape(m.cooldown_seconds)}"
                               placeholder="0 = default"
                               oninput="poolField(${i}, 'cooldown_seconds', this.value)">
                    </label>
                    <label class="pool-check">
                        <input type="checkbox" ${m.enabled ? 'checked' : ''}
                               onchange="poolField(${i}, 'enabled', this.checked)">
                        Use this model
                    </label>
                </div>
                ${lastError}
                <p class="pool-test-result" id="poolTest${i}"></p>
            </div>`;
        }).join('');
    }

    renderAssignments() {
        const host = document.getElementById('poolAssignments');
        if (!host) {
            return;
        }

        const options = (selected) => {
            const blank = `<option value="" ${!selected ? 'selected' : ''}>- none -</option>`;
            return blank + this.config.models.map((m) =>
                `<option value="${this.escape(m.name)}" ${m.name === selected ? 'selected' : ''}>` +
                `${this.escape(m.name)}</option>`).join('');
        };

        host.innerHTML = this.roles.map((role) => {
            const chain = this.config.assignments[role] || [];
            return `
            <div class="pool-assignment">
                <span class="pool-role">${this.escape(role)}</span>
                <label>First choice
                    <select class="pool-input" onchange="poolAssign('${this.escape(role)}', 0, this.value)">
                        ${options(chain[0])}
                    </select>
                </label>
                <label>Falls back to
                    <select class="pool-input" onchange="poolAssign('${this.escape(role)}', 1, this.value)">
                        ${options(chain[1])}
                    </select>
                </label>
            </div>`;
        }).join('');
    }

    setField(index, field, value) {
        const model = this.config.models[index];
        if (!model) {
            return;
        }
        if (field === 'priority' || field === 'cooldown_seconds') {
            model[field] = parseInt(value, 10) || 0;
        } else {
            model[field] = value;
        }
        // Names appear in the assignment dropdowns.
        if (field === 'name' || field === 'enabled') {
            this.renderAssignments();
        }
    }

    setAssignment(role, slot, name) {
        const chain = (this.config.assignments[role] || []).slice();
        chain[slot] = name;

        const cleaned = chain.filter((n) => n);
        if (cleaned.length === 0) {
            delete this.config.assignments[role];
        } else {
            this.config.assignments[role] = cleaned;
        }
    }

    addModel() {
        this.config.models.push({
            name: 'model-' + (this.config.models.length + 1),
            kind: 'openai',
            base_url: '',
            model: '',
            api_key_env: '',
            api_key: '',
            priority: (this.config.models.length + 1) * 10,
            cooldown_seconds: 0,
            enabled: true
        });
        this.render();
    }

    removeModel(index) {
        const removed = this.config.models[index];
        this.config.models.splice(index, 1);

        // Drop it from any agent that pointed at it, or saving would fail.
        if (removed) {
            Object.keys(this.config.assignments).forEach((role) => {
                const left = this.config.assignments[role].filter((n) => n !== removed.name);
                if (left.length === 0) {
                    delete this.config.assignments[role];
                } else {
                    this.config.assignments[role] = left;
                }
            });
        }
        this.render();
    }

    async testModel(index) {
        const model = this.config.models[index];
        const out = document.getElementById('poolTest' + index);
        const testBtn = document.querySelector(`.pool-model[data-index="${index}"] .btn:first-of-type`);
        if (!model || !out) {
            return;
        }

        out.textContent = 'Testing...';
        out.className = 'pool-test-result';
        if (testBtn) {
            testBtn.classList.add('loading');
            testBtn.disabled = true;
        }
        try {
            const result = await this.api.testLLMModel(model);
            if (result.ok) {
                out.textContent = `Answered in ${result.elapsed_ms} ms: ${result.reply}`;
                out.className = 'pool-test-result ok';
            } else {
                out.textContent = 'No answer: ' + result.error;
                out.className = 'pool-test-result error';
            }
        } catch (error) {
            out.textContent = 'No answer: ' + error.message;
            out.className = 'pool-test-result error';
        } finally {
            if (testBtn) {
                testBtn.classList.remove('loading');
                testBtn.disabled = false;
            }
        }
    }

    async save() {
        const saveBtn = document.querySelector('.pool-actions .btn-primary');
        this.setStatus('Saving...', '');
        if (saveBtn) {
            saveBtn.classList.add('loading');
            saveBtn.disabled = true;
        }
        try {
            const data = await this.api.saveLLMPool(this.config);
            this.config = data.config;
            this.config.models = this.config.models || [];
            this.config.assignments = this.config.assignments || {};
            this.health = data.health || [];
            this.render();
            this.setStatus('Saved. Agents use it on their next request.', 'ok');
        } catch (error) {
            this.setStatus(error.message, 'error');
        } finally {
            if (saveBtn) {
                saveBtn.classList.remove('loading');
                saveBtn.disabled = false;
            }
        }
    }
}

// Handlers used by the markup above.
function poolField(index, field, value) {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.setField(index, field, value);
    }
}

function poolAssign(role, slot, name) {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.setAssignment(role, slot, name);
    }
}

function addPoolModel() {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.addModel();
    }
}

function removePoolModel(index) {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.removeModel(index);
    }
}

function testPoolModel(index) {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.testModel(index);
    }
}

function savePool() {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.save();
    }
}

function reloadPool() {
    if (window.cozenPoolPage) {
        window.cozenPoolPage.refresh();
    }
}

document.addEventListener('DOMContentLoaded', () => {
    if (window.cozenAPI) {
        window.cozenPoolPage = new CozenPoolPage(window.cozenAPI);
        console.log('Pool page initialized');
    }
});
