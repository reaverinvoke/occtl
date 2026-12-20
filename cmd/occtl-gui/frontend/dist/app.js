// occtl GUI — vanilla JS sobre los bindings de Wails (window.go.main.GUI).
// Sin build step: Wails sirve frontend/dist tal cual.

let GUI;
let agentSel = '';
async function init() {
  GUI = window.go.main.GUI;
  await refreshAll();
  setInterval(refreshAll, 5000);
}

// ---------- helpers ----------
const $ = (sel) => document.querySelector(sel);
const esc = (s) => String(s).replace(/[&<>"']/g, (c) =>
  ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

async function refreshAll() {
  if (!GUI) return;
  try {
    const st = await GUI.Status();
    $('#modeBadge').textContent = 'modo: ' + st.mode + (st.mode === 'warp' ? ` (${st.warp_default})` : '');
    $('#egressInfo').innerHTML =
      `router: <span class="${st.router_up ? 'ok' : 'warn'}">${st.router_up ? 'arriba' : 'abajo'}</span>` +
      ` · 127.0.0.1:${st.router_port}<br>proxy activo: ${esc(st.proxy || 'directo')}`;
    $('#ocInfo').textContent = '';
    // agentes CLI soportados (opencode, pi, oh-my-pi)
    const agents = st.agents || [];
    agentSel = st.agent_default || agentSel || (agents[0] && agents[0].id) || 'opencode';
    document.querySelectorAll('#agentSel button').forEach((b) =>
      b.classList.toggle('active', b.dataset.agent === agentSel));
    $('#agentInfo').innerHTML = agents.map((a) =>
      `<span class="${a.found ? 'ok' : 'warn'}">${esc(a.id)}</span>: ${esc(a.bin || 'FALTA')}`).join(' · ');
    const r = await GUI.RouterInfo();
    $('#routerInfo').innerHTML =
      `puerto ${r.port || '—'} · upstream: ${esc(r.upstream || 'directo')} · ` +
      `<span class="${r.up ? 'ok' : 'warn'}">${r.up ? 'escuchando' : 'parado'}</span>`;
    // modo activo en botones
    document.querySelectorAll('.modes button').forEach((b) =>
      b.classList.toggle('active', b.dataset.mode === st.mode));
    renderTor(await GUI.TorStatus());
    renderWarp(st.warp || []);
    if ($('#configTable tbody').children.length === 0) renderConfig(await GUI.GetConfig());
  } catch (e) { /* la ventana puede estar cerrándose */ }
}

// ---------- tabs ----------
document.querySelectorAll('.tab').forEach((b) => b.addEventListener('click', () => {
  document.querySelectorAll('.tab').forEach((x) => x.classList.remove('active'));
  document.querySelectorAll('section').forEach((x) => x.classList.remove('active'));
  b.classList.add('active');
  $('#' + b.dataset.tab).classList.add('active');
}));

// ---------- egress ----------
document.querySelectorAll('.modes button').forEach((b) =>
  b.addEventListener('click', async () => {
    const mode = b.dataset.mode;
    let warpName = '';
    if (mode === 'warp') warpName = prompt('Nombre del servicio WARP (vacío = default)', '') || '';
    if (mode === 'custom') {
      const url = $('#customProxy').value.trim();
      if (url) await GUI.SetConfigKV('custom_proxy', url);
    }
    try {
      await GUI.SwitchMode(mode, warpName);
    } catch (e) { alert('SwitchMode: ' + e); }
    refreshAll();
  }));

$('#btnProbe').addEventListener('click', async () => {
  $('#probeOut').textContent = 'probando…';
  try {
    const p = await GUI.Probe();
    $('#probeOut').innerHTML = p.err
      ? `<span class="bad">error: ${esc(p.err)}</span>`
      : `ip=<b>${esc(p.ip)}</b> warp=${esc(p.warp)} vía ${esc(p.through || 'directo')}`;
  } catch (e) { $('#probeOut').textContent = String(e); }
});

// ---------- agente ----------
document.querySelectorAll('#agentSel button').forEach((b) =>
  b.addEventListener('click', async () => {
    agentSel = b.dataset.agent;
    try { await GUI.SetConfigKV('agent', agentSel); } catch (e) { alert('SetConfigKV: ' + e); }
    refreshAll();
  }));

$('#btnLaunch').addEventListener('click', async () => {
  const cwd = $('#autoCwd').checked ? (await GUI.GetConfig()).cwd_hint || '.' : $('#cwd').value.trim();
  const args = $('#ocArgs').value.trim() ? $('#ocArgs').value.trim().split(/\s+/) : [];
  $('#ocInfo').textContent = 'corriendo ' + agentSel + '… (la ventana abre en tu terminal)';
  try {
    const res = await GUI.Launch('', '', cwd, args, agentSel);
    $('#ocInfo').innerHTML = `${esc(res.Agent)} · modo: ${res.Mode}${res.FellBack ? ' <span class="warn">(cayó a directo)</span>' : ''} · ${esc(res.Detail || '')}`;
  } catch (e) { $('#ocInfo').innerHTML = `<span class="bad">${esc(String(e))}</span>`; }
});

// ---------- warp ----------
function renderWarp(list) {
  const tb = $('#warpTable tbody');
  tb.innerHTML = '';
  (list || []).forEach((s) => {
    const tr = document.createElement('tr');
    tr.innerHTML = `<td>${esc(s.name)}</td><td>${s.port}</td>` +
      `<td class="${s.running ? 'ok' : 'warn'}">${s.running ? 'corriendo' : 'parado'}</td>` +
      `<td>
        <button data-act="up" data-name="${esc(s.name)}">subir</button>
        <button data-act="down" data-name="${esc(s.name)}">bajar</button>
        <button data-act="rotate" data-name="${esc(s.name)}">rotar</button>
        <button data-act="default" data-name="${esc(s.name)}">default</button>
      </td>`;
    tb.appendChild(tr);
  });
  tb.querySelectorAll('button[data-act]').forEach((b) => b.addEventListener('click', warpAction));
}

async function warpAction(e) {
  const name = e.target.dataset.name, act = e.target.dataset.act;
  try {
    if (act === 'up') await GUI.WarpUp(name);
    if (act === 'down') await GUI.WarpDown(name);
    if (act === 'rotate') await GUI.WarpRotate(name);
    if (act === 'default') await GUI.WarpSetDefault(name);
  } catch (err) { alert('warp ' + act + ': ' + err); }
  refreshAll();
}

$('#btnWarpAdd').addEventListener('click', async () => {
  const name = $('#newWarpName').value.trim();
  if (!name) return alert('pone un nombre');
  try { await GUI.WarpAdd(name); } catch (e) { alert('WarpAdd: ' + e); }
  refreshAll();
});
$('#btnWarpRefresh').addEventListener('click', refreshAll);

// ---------- tor ----------
function renderTor(st) {
  $('#torInfo').innerHTML =
    `running: <span class="${st.Running ? 'ok' : 'warn'}">${st.Running}</span>` +
    (st.Proxy ? ` · ${esc(st.Proxy)}` : '') + (st.Detail ? ` · ${esc(st.Detail)}` : '');
}
$('#btnTorOn').addEventListener('click', async () => {
  try { await GUI.TorUp(); } catch (e) { alert('TorUp: ' + e); }
  refreshAll();
});
$('#btnTorOff').addEventListener('click', async () => { await GUI.TorDown(); refreshAll(); });
$('#btnTorRotate').addEventListener('click', async () => {
  try { await GUI.TorRotate(); } catch (e) { alert('TorRotate: ' + e); }
  refreshAll();
});

// ---------- logs ----------
let logSel = 'main';
document.querySelectorAll('.logBtn').forEach((b) => b.addEventListener('click', () => {
  document.querySelectorAll('.logBtn').forEach((x) => x.classList.remove('active'));
  b.classList.add('active');
  logSel = b.dataset.log;
  loadLogs();
}));
$('#btnLogsRefresh').addEventListener('click', loadLogs);
async function loadLogs() {
  try {
    const lines = logSel === 'tor' ? await GUI.TorLog(200) : await GUI.Logs(200);
    $('#logOut').textContent = (lines || []).join('\n') || '(vacío)';
  } catch (e) { $('#logOut').textContent = String(e); }
}

// ---------- doctor ----------
$('#btnDoctor').addEventListener('click', async () => {
  $('#doctorOut').innerHTML = 'corriendo…';
  try {
    const checks = await GUI.Doctor();
    $('#doctorOut').innerHTML = '<table><tbody>' + checks.map((c) =>
      `<tr><td class="${c.ok ? 'ok' : (c.status === 'fail' ? 'bad' : 'warn')}">${c.ok ? 'OK' : '!!'}</td>` +
      `<td>${esc(c.check)}</td><td class="mono small">${esc(c.detail)}</td></tr>`).join('') +
      '</tbody></table>';
  } catch (e) { $('#doctorOut').textContent = String(e); }
});

// ---------- config ----------
function renderConfig(c) {
  const tb = $('#configTable tbody');
  const rows = [
    ['modo', c.mode], ['agente', c.agent || '(auto: primero instalado)'],
    ['warp_default', c.warp_default],
    ['router_port', c.router_port], ['tor_socks', c.tor_socks],
    ['tor_control', c.tor_control], ['custom_proxy', c.custom_proxy || ''],
    ['opencode_bin', c.opencode_bin || '(auto)'],
    ['pi_bin', (c.agent_bins && c.agent_bins.pi) || '(auto)'],
    ['omp_bin', (c.agent_bins && c.agent_bins['oh-my-pi']) || '(auto)'],
    ['fallback_direct', String(c.fallback_direct)],
  ];
  tb.innerHTML = rows.map(([k, v]) => `<tr><td>${k}</td><td class="mono">${esc(v)}</td></tr>`).join('');
}

init();
