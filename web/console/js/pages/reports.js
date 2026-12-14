// Reports page: list the reports the Reporter compiled for finished goals,
// and show the findings of whichever one you open.
class CozenReportsPage {
    constructor(api) {
        this.api = api;
    }

    escape(value) {
        const div = document.createElement('div');
        div.textContent = value === undefined || value === null ? '' : String(value);
        return div.innerHTML;
    }

    sevBadges(r) {
        const bits = [];
        if (r.critical_findings) bits.push(`<span class="sev sev-critical">${r.critical_findings} critical</span>`);
        if (r.high_findings) bits.push(`<span class="sev sev-high">${r.high_findings} high</span>`);
        if (r.medium_findings) bits.push(`<span class="sev sev-medium">${r.medium_findings} medium</span>`);
        if (r.low_findings) bits.push(`<span class="sev sev-low">${r.low_findings} low</span>`);
        if (bits.length === 0) bits.push(`<span class="sev sev-info">${r.total_findings || 0} findings</span>`);
        return bits.join(' ');
    }

    async refresh() {
        const host = document.getElementById('reportsList');
        if (!host) return;
        try {
            const data = await this.api.listReports();
            const reports = (data && data.reports) || [];
            if (reports.length === 0) {
                host.innerHTML = '<p class="goals-empty">No reports yet. Launch a scan on the Targets page; a report appears when it finishes.</p>';
                return;
            }
            host.innerHTML = reports.map((r) => `
                <div class="goal-row report-row" onclick="openReport('${this.escape(r.goal_id)}')">
                    <div class="goal-main">
                        <span class="goal-title">${this.escape(r.title)}</span>
                        <span class="goal-target">${this.sevBadges(r)}</span>
                    </div>
                    <div class="goal-meta">
                        <span class="goal-progress">${r.total_findings || 0} findings</span>
                        <span class="goal-time">${this.escape(r.generated_at)}</span>
                    </div>
                </div>`).join('');
        } catch (error) {
            host.innerHTML = '<p class="goals-empty">Could not load reports: ' + this.escape(error.message) + '</p>';
        }
    }

    async open(goalID) {
        const card = document.getElementById('reportDetailCard');
        const title = document.getElementById('reportDetailTitle');
        const host = document.getElementById('reportDetail');
        if (!card || !host) return;
        card.style.display = '';
        host.innerHTML = '<p class="goals-empty">Loading...</p>';
        try {
            const r = await this.api.getReport(goalID);
            if (title) title.textContent = r.title || 'Findings';
            const findings = r.findings || [];
            const summary = r.executive_summary
                ? `<p class="report-summary">${this.escape(r.executive_summary)}</p>` : '';
            if (findings.length === 0) {
                host.innerHTML = summary + '<p class="goals-empty">No findings recorded.</p>';
                return;
            }
            host.innerHTML = summary + findings.map((f) => {
                const cves = (f.cve_ids && f.cve_ids.length)
                    ? `<div class="finding-cves">${f.cve_ids.map((c) => this.escape(c)).join(', ')}</div>` : '';
                const assets = (f.affected_assets && f.affected_assets.length)
                    ? `<div class="finding-assets">${f.affected_assets.map((a) => this.escape(a)).join(', ')}</div>` : '';
                return `
                <div class="finding-row sevbar-${this.escape(f.severity)}">
                    <div class="finding-head">
                        <span class="sev sev-${this.escape(f.severity)}">${this.escape(f.severity)}</span>
                        <span class="finding-title">${this.escape(f.title)}</span>
                    </div>
                    ${f.description ? `<div class="finding-desc">${this.escape(f.description)}</div>` : ''}
                    ${assets}
                    ${cves}
                </div>`;
            }).join('');
        } catch (error) {
            host.innerHTML = '<p class="goals-empty">Could not load report: ' + this.escape(error.message) + '</p>';
        }
    }
}

function reloadReports() {
    if (window.cozenReportsPage) window.cozenReportsPage.refresh();
}

function openReport(goalID) {
    if (window.cozenReportsPage) window.cozenReportsPage.open(goalID);
}

document.addEventListener('DOMContentLoaded', () => {
    if (window.cozenAPI) {
        window.cozenReportsPage = new CozenReportsPage(window.cozenAPI);
        console.log('Reports page initialized');
    }
});
