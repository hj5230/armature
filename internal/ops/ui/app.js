const state = {
  tab: 'overview',
  overview: null,
  catalog: null,
  logSource: null,
};

function setTheme(t) {
  document.documentElement.setAttribute('data-theme', t === 'dark' ? 'dark' : 'light');
}

// Adopt system theme and participate in @armature/xframe guest handshake if embedded.
setTheme(window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
window.addEventListener('message', (ev) => {
  const msg = ev.data;
  if (!msg || typeof msg.type !== 'string') return;
  if (msg.type === 'context' && msg.payload?.appearance) setTheme(msg.payload.appearance);
  if (msg.type === 'set-appearance' && msg.payload?.appearance) setTheme(msg.payload.appearance);
});
if (window.parent && window.parent !== window) {
  window.parent.postMessage({ type: 'ready', payload: { app: 'armature-ops' } }, '*');
}

async function api(path, opts = {}) {
  const res = await fetch(`./api${path}`, opts);
  if (!res.ok) throw new Error(`HTTP ${res.status}: ${await res.text()}`);
  return res.json();
}

function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

async function loadOverview() {
  state.overview = await api('/overview');
  document.getElementById('brand-project').textContent = state.overview.project || 'Armature';
  document.getElementById('brand-mode').textContent = `mode: ${state.overview.mode || 'local'}`;
  const h = state.overview.host || {};
  document.getElementById('pill-host').textContent =
    `RAM ${h.mem_used_mb || 0}/${h.mem_total_mb || 0} MB · Disk ${h.disk_used_pct || 0}% · Load ${(h.cpu_load1 || 0).toFixed(2)}`;
}

function closeLogStream() {
  if (state.logSource) {
    state.logSource.close();
    state.logSource = null;
  }
}

async function render() {
  closeLogStream();
  const root = document.getElementById('view');
  const titleMap = { overview: 'Overview', apm: 'Traffic & APM', logs: 'Live Logs', releases: 'Releases & Runs', explorer: 'Proto & MCP Explorer' };
  document.getElementById('page-title').textContent = titleMap[state.tab] || 'Overview';

  if (state.tab === 'overview') return renderOverview(root);
  if (state.tab === 'apm') return renderAPM(root);
  if (state.tab === 'logs') return renderLogs(root);
  if (state.tab === 'releases') return renderReleases(root);
  if (state.tab === 'explorer') return renderExplorer(root);
}

function renderOverview(root) {
  const ov = state.overview;
  if (!ov) { root.innerHTML = '<div class="card">Loading…</div>'; return; }
  const svcs = ov.services || [];
  const t = ov.traffic || {};
  root.innerHTML = `
    <div class="cards">
      <div class="card"><div class="kv-label">Managed RPC Services</div><div class="kv-val">${svcs.length}</div><div class="kv-label">${svcs.filter((s) => s.state === 'sleeping').length} sleeping (0 MB RAM)</div></div>
      <div class="card"><div class="kv-label">Total Requests</div><div class="kv-val">${t.total_requests || 0}</div><div class="kv-label">Errors: ${t.total_errors || 0}</div></div>
      <div class="card"><div class="kv-label">Auto-Exposed MCP Tools</div><div class="kv-val">${ov.mcp_tools || 0}</div><div class="kv-label">Endpoint: POST /mcp</div></div>
      <div class="card"><div class="kv-label">Disk Free</div><div class="kv-val">${(ov.host?.disk_avail_gb || 0).toFixed(2)} GB</div><div class="kv-label">${ov.host?.disk_used_pct || 0}% used</div></div>
    </div>
    <div class="card">
      <h2>Services &amp; Scale-to-Zero Lifecycle</h2>
      <table>
        <thead><tr><th>Service</th><th>Lang</th><th>Port</th><th>Lifecycle</th><th>State</th><th>Restarts</th><th>Actions</th></tr></thead>
        <tbody>
          ${svcs.map((s) => `
            <tr>
              <td><code>${esc(s.name)}</code></td>
              <td>${esc(s.lang || '—')}</td>
              <td><code>127.0.0.1:${s.port}</code></td>
              <td>${esc(s.lifecycle)}</td>
              <td><span class="badge st-${esc(s.state)}">${esc(s.state)}</span></td>
              <td>${s.restarts || 0}</td>
              <td>
                <button class="btn-sm" data-act="wake" data-svc="${esc(s.name)}">Wake</button>
                <button class="btn-sm" data-act="sleep" data-svc="${esc(s.name)}">Sleep</button>
                <button class="btn-sm" data-act="restart" data-svc="${esc(s.name)}">Restart</button>
              </td>
            </tr>`).join('')}
        </tbody>
      </table>
    </div>`;

  root.querySelectorAll('button[data-act]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      await api('/service-action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ service: btn.dataset.svc, action: btn.dataset.act }),
      });
      await loadOverview();
      await render();
    });
  });
}

async function renderAPM(root) {
  const data = await api('/metrics?hours=24');
  const methods = data.live_traffic?.methods || [];
  const callers = data.live_traffic?.callers || [];
  root.innerHTML = `
    <div class="card">
      <h2>Per-Procedure RPC Latency &amp; Throughput</h2>
      <table>
        <thead><tr><th>Service</th><th>Procedure</th><th>Requests</th><th>Errors</th><th>P50 (ms)</th><th>P95 (ms)</th></tr></thead>
        <tbody>
          ${methods.length === 0 ? '<tr><td colspan="6">No RPC traffic recorded yet.</td></tr>' : methods.map((m) => `
            <tr>
              <td><code>${esc(m.service)}</code></td>
              <td><code>${esc(m.procedure)}</code></td>
              <td>${m.requests}</td>
              <td>${m.errors}</td>
              <td>${m.p50_ms}</td>
              <td>${m.p95_ms}</td>
            </tr>`).join('')}
        </tbody>
      </table>
    </div>
    <div class="card">
      <h2>Authenticated Callers</h2>
      <table>
        <thead><tr><th>Identity</th><th>Requests</th><th>Last Seen</th></tr></thead>
        <tbody>
          ${callers.length === 0 ? '<tr><td colspan="3">No caller identities recorded yet.</td></tr>' : callers.map((c) => `
            <tr><td><code>${esc(c.email)}</code></td><td>${c.requests}</td><td>${esc(c.last_seen)}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>`;
}

async function renderLogs(root) {
  const svcs = (state.overview?.services || []).map((s) => s.name);
  const first = svcs[0] || '';
  root.innerHTML = `
    <div class="card">
      <div class="row-controls">
        <select id="log-svc">${svcs.map((s) => `<option value="${esc(s)}">${esc(s)}</option>`).join('')}</select>
        <input id="log-grep" placeholder="Filter keyword…">
        <label><input type="checkbox" id="log-live"> Live Tail (SSE)</label>
        <button class="btn-sm" id="log-reload">Reload</button>
      </div>
      <pre class="terminal" id="log-out">(select a service)</pre>
    </div>`;

  const svcSel = document.getElementById('log-svc');
  const grepIn = document.getElementById('log-grep');
  const liveChk = document.getElementById('log-live');
  const out = document.getElementById('log-out');

  async function pull() {
    closeLogStream();
    if (!svcSel.value) return;
    if (liveChk.checked) {
      out.textContent = '';
      const q = new URLSearchParams({ service: svcSel.value, grep: grepIn.value });
      state.logSource = new EventSource(`./api/logs/stream?${q}`);
      state.logSource.addEventListener('line', (ev) => {
        const d = JSON.parse(ev.data);
        out.textContent += d.line + '\n';
        out.scrollTop = out.scrollHeight;
      });
      return;
    }
    const q = new URLSearchParams({ service: svcSel.value, n: '200', grep: grepIn.value });
    const data = await api(`/logs?${q}`);
    out.textContent = (data.lines || []).join('\n') || '(no log lines)';
  }

  svcSel.value = first;
  svcSel.addEventListener('change', pull);
  liveChk.addEventListener('change', pull);
  document.getElementById('log-reload').addEventListener('click', pull);
  await pull();
}

async function renderReleases(root) {
  const [runs, rels] = await Promise.all([api('/runs?limit=20'), api('/releases')]);
  root.innerHTML = `
    <div class="card">
      <h2>Release Audit Ledger (${(rels || []).length})</h2>
      <table>
        <thead><tr><th>Release ID</th><th>Service</th><th>Env</th><th>Git SHA</th><th>Status</th><th>Created</th></tr></thead>
        <tbody>
          ${(rels || []).length === 0 ? '<tr><td colspan="6">No releases recorded yet.</td></tr>' : rels.map((r) => `
            <tr><td><code>${esc(r.id)}</code></td><td><code>${esc(r.service)}</code></td><td>${esc(r.env)}</td><td><code>${esc(r.git_sha || '—')}</code></td><td>${esc(r.status)}</td><td>${esc(r.created_at)}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>
    <div class="card">
      <h2>Recent Workflow Runs (${(runs || []).length})</h2>
      <table>
        <thead><tr><th>Run ID</th><th>Kind</th><th>Env</th><th>Status</th><th>Summary</th></tr></thead>
        <tbody>
          ${(runs || []).length === 0 ? '<tr><td colspan="5">No workflow runs recorded yet.</td></tr>' : runs.map((r) => `
            <tr><td><code>${esc(r.id)}</code></td><td>${esc(r.kind)}</td><td>${esc(r.target_env)}</td><td>${esc(r.status)}</td><td>${esc(r.summary || '')}</td></tr>`).join('')}
        </tbody>
      </table>
    </div>`;
}

async function renderExplorer(root) {
  state.catalog = await api('/catalog');
  const svcs = state.catalog.services || [];
  const methods = state.catalog.methods || [];
  const tools = state.catalog.mcp_tools || [];
  root.innerHTML = `
    <div class="card">
      <h2>Interactive RPC Tester</h2>
      <div class="row-controls">
        <select id="exp-svc">${svcs.map((s) => `<option value="${esc(s.name)}">${esc(s.name)} (:${s.port})</option>`).join('')}</select>
        <input id="exp-proc" style="flex:1" placeholder="pkg.v1.Service/Method" value="${esc(methods[0]?.procedure || '')}">
        <button class="btn-primary" id="exp-send">Invoke</button>
      </div>
      <textarea id="exp-body">${esc(JSON.stringify(methods[0]?.sample_input || {}, null, 2))}</textarea>
      <pre class="terminal" id="exp-out" style="height:180px;margin-top:10px">(click Invoke to test)</pre>
    </div>
    <div class="card">
      <h2>Discovered Protobuf Methods (${methods.length}) &amp; MCP Tools (${tools.length})</h2>
      <div class="row-controls">
        ${methods.map((m, i) => `<button class="btn-sm" data-m="${i}">${esc(m.procedure)}</button>`).join('') || '<span class="kv-label">Load descriptors.binpb to populate methods and MCP tools.</span>'}
      </div>
    </div>`;

  root.querySelectorAll('button[data-m]').forEach((b) => {
    b.addEventListener('click', () => {
      const m = methods[Number(b.dataset.m)];
      document.getElementById('exp-proc').value = m.procedure;
      document.getElementById('exp-body').value = JSON.stringify(m.sample_input || {}, null, 2);
    });
  });
  document.getElementById('exp-send').addEventListener('click', async () => {
    const out = document.getElementById('exp-out');
    out.textContent = 'Sending…';
    const res = await api('/invoke', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        service: document.getElementById('exp-svc').value,
        procedure: document.getElementById('exp-proc').value,
        body_json: document.getElementById('exp-body').value,
      }),
    });
    out.textContent = `HTTP ${res.status} · ${res.duration_ms} ms\n${res.error || res.body || ''}`;
  });
}

document.getElementById('nav').addEventListener('click', (ev) => {
  const btn = ev.target.closest('button[data-tab]');
  if (!btn) return;
  state.tab = btn.dataset.tab;
  document.querySelectorAll('#nav button').forEach((b) => b.classList.toggle('active', b === btn));
  void render();
});
document.getElementById('btn-theme').addEventListener('click', () => {
  const cur = document.documentElement.getAttribute('data-theme');
  setTheme(cur === 'dark' ? 'light' : 'dark');
});
document.getElementById('btn-refresh').addEventListener('click', async () => {
  await loadOverview();
  await render();
});

loadOverview().then(render);
