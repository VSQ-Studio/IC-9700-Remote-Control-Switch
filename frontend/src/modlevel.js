const params = new URLSearchParams(location.search);
const injected = window.__MOD_LEVEL_CONFIG__ || {};
const rpcPort = Number(params.get('port') || injected.port || 0);
const rpcToken = params.get('token') || injected.token || '';
const configuredTheme = (params.get('theme') || injected.theme) === 'dark' ? 'dark' : 'day';
const UI_SCALE_KEY = 'ic9700-remote-io-ui-scale';
const UI_SCALE_OPTIONS = [100, 125];
const $ = (id) => document.getElementById(id);

let refreshInFlight = false;
let controlInFlight = false;
let topmost = false;
let activeUIScale = null;
let currentState = null;
let currentInputsKey = '';

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
}

function showMessage(message, kind = '') {
  const el = $('modLevelMessage');
  el.textContent = message;
  el.className = `message ${kind}`.trim();
}

function applyUIScale(value) {
  const numeric = Number(value);
  const scale = UI_SCALE_OPTIONS.includes(numeric) ? numeric : 100;
  if (activeUIScale === scale) return;
  activeUIScale = scale;
  const shell = document.querySelector('.modlevel-shell');
  if (shell) {
    shell.style.width = '100%';
    shell.style.marginInline = 'auto';
    shell.style.zoom = scale === 100 ? '' : `${scale}%`;
  }
  const resize = window.go?.main?.ModLevelShell?.SetUIScale;
  if (typeof resize === 'function') {
    Promise.resolve().then(() => resize(scale)).catch((err) => console.warn('MOD Level 窗口缩放失败：', err));
  }
}

async function rpc(path, options = {}) {
  if (!rpcPort || !rpcToken) throw new Error('MOD Level 窗口通信参数无效');
  const response = await fetch(`http://127.0.0.1:${rpcPort}${path}`, {
    ...options,
    headers: {
      ...(options.headers || {}),
      'X-IC9700-MODLEVEL-TOKEN': rpcToken,
      'Content-Type': 'application/json',
    },
    cache: 'no-store',
  });
  let data = {};
  try { data = await response.json(); } catch (_) {}
  if (!response.ok || !data.ok) throw new Error(data.error || `RPC ${response.status}`);
  return data;
}

async function syncUIScale() {
  try {
    const data = await rpc('/api/mod-level/ui-scale', { method: 'GET', headers: {} });
    if (UI_SCALE_OPTIONS.includes(Number(data.scale))) {
      applyUIScale(Number(data.scale));
      return;
    }
  } catch (_) {
    // The scale injected at startup remains the fallback.
  }
  try { applyUIScale(Number(injected.scale || localStorage.getItem(UI_SCALE_KEY))); }
  catch (_) { applyUIScale(100); }
}

window.addEventListener('storage', (event) => {
  if (event.key === UI_SCALE_KEY) void syncUIScale();
});

function makeControlCard(item) {
  const row = document.createElement('div');
  row.className = 'modlevel-control';
  row.dataset.input = item.input;

  const title = document.createElement('strong');
  title.className = 'modlevel-control-title';
  title.textContent = item.label;

  const zone = document.createElement('div');
  zone.className = 'modlevel-slider-zone';
  const slider = document.createElement('input');
  slider.type = 'range';
  slider.min = '0';
  slider.max = '100';
  slider.step = '1';
  slider.value = '0';
  slider.dataset.input = item.input;
  slider.setAttribute('aria-label', `${item.label} 百分比`);

  const value = document.createElement('output');
  value.className = 'modlevel-value';
  value.dataset.role = 'value';
  value.textContent = '—%';

  slider.addEventListener('input', () => {
    value.textContent = `${slider.value}%`;
  });
  slider.addEventListener('change', () => {
    void setValue(item.input, Number(slider.value), item.label);
  });

  zone.appendChild(slider);
  row.append(title, zone, value);
  return row;
}

function buildControls(items) {
  const key = items.map((item) => item.input).join('|');
  if (key === currentInputsKey) return;
  currentInputsKey = key;
  const host = $('modLevelControls');
  host.replaceChildren();
  if (!items.length) return;
  for (const item of items) host.appendChild(makeControlCard(item));
}

function renderState(state) {
  currentState = state || null;
  const connected = !!state?.connected;
  $('modelLabel').textContent = state?.model || '—';
  $('transportLabel').textContent = state?.transport === 'skycat'
    ? 'SkyCAT TCP'
    : state?.transport === 'wifi'
      ? 'Wi-Fi / RS-BA1'
      : state?.transport === 'serial'
        ? 'USB / Bluetooth / 串口'
        : '—';
  $('connectionState').textContent = connected ? '已连接' : '未连接';
  $('connectionState').className = `sat-state-pill ${connected ? 'sat-on' : 'sat-off'}`;
  $('refreshBtn').disabled = !connected || refreshInFlight || controlInFlight;

  const items = state?.levels || [];
  buildControls(items);
  for (const item of items) {
    const card = $('modLevelControls').querySelector(`[data-input="${item.input}"]`);
    if (!card) continue;
    const slider = card.querySelector('input[type="range"]');
    const value = card.querySelector('[data-role="value"]');
    const isEditing = document.activeElement === slider;
    if (item.known && !isEditing) {
      slider.value = String(item.level);
      value.textContent = `${item.level}%`;
    } else if (!item.known && !isEditing) {
      value.textContent = '—%';
    }
    value.classList.toggle('known', !!item.known);
    slider.disabled = !connected || !item.known || controlInFlight;
  }

  if (state.error) showMessage(state.error, 'error');
}

async function refresh() {
  if (refreshInFlight || controlInFlight) return;
  refreshInFlight = true;
  $('refreshBtn').disabled = true;
  try {
    const data = await rpc('/api/mod-level/state', { method: 'GET', headers: {} });
    const nextState = data.state || {};
    if (!nextState.error) showMessage('');
    renderState(nextState);
  } catch (err) {
    showMessage(String(err?.message || err), 'error');
  } finally {
    refreshInFlight = false;
    $('refreshBtn').disabled = !currentState?.connected || controlInFlight;
  }
}

async function setValue(input, level, label) {
  if (!currentState?.connected || controlInFlight) return;
  controlInFlight = true;
  renderState(currentState);
  showMessage(`正在设置 ${label} ${level}%…`);
  try {
    const data = await rpc('/api/mod-level/value', {
      method: 'POST',
      body: JSON.stringify({ input, level }),
    });
    if (data.state) renderState(data.state);
    showMessage(`${label} 已设置为 ${level}%`, 'ok');
  } catch (err) {
    showMessage(String(err?.message || err), 'error');
    try {
      const data = await rpc('/api/mod-level/state', { method: 'GET', headers: {} });
      renderState(data.state || {});
    } catch (_) {}
  } finally {
    controlInFlight = false;
    if (currentState) renderState(currentState);
  }
}

$('refreshBtn').onclick = () => void refresh();
$('topmostBtn').onclick = async () => {
  try {
    const fn = window.runtime?.WindowSetAlwaysOnTop;
    if (typeof fn !== 'function') throw new Error('当前 Wails Runtime 不支持窗口置顶');
    await fn(!topmost);
    topmost = !topmost;
    const button = $('topmostBtn');
    button.classList.toggle('active', topmost);
    button.setAttribute('aria-pressed', topmost ? 'true' : 'false');
    button.querySelector('.pin-icon').textContent = topmost ? '◆' : '⌖';
    button.querySelector('span:last-child').textContent = topmost ? '已置顶' : '置顶';
  } catch (err) {
    showMessage(String(err?.message || err), 'error');
  }
};

applyTheme(configuredTheme);
applyUIScale(Number(injected.scale || 100));
renderState({ connected: false, model: '—', levels: [] });
void syncUIScale();
void refresh();
window.setInterval(() => void refresh(), 3500);
window.setInterval(() => void syncUIScale(), 1500);
