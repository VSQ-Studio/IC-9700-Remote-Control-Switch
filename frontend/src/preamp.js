const params = new URLSearchParams(location.search);
const injected = window.__PREAMP_CONFIG__ || {};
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

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
}

function setText(id, value) {
  const el = $(id);
  if (el && el.textContent !== String(value ?? '')) el.textContent = String(value ?? '');
}

function showMessage(message, kind = '') {
  const el = $('preampMessage');
  if (!el) return;
  el.textContent = message;
  el.className = `message ${kind}`.trim();
}

function applyUIScale(value) {
  const numeric = Number(value);
  const scale = UI_SCALE_OPTIONS.includes(numeric) ? numeric : 100;
  if (activeUIScale === scale) return;
  activeUIScale = scale;
  const shell = document.querySelector('.preamp-shell');
  if (shell) {
    const inversePercent = 10000 / scale;
    shell.style.width = `${inversePercent}%`;
    shell.style.marginInline = '0';
    shell.style.zoom = `${scale}%`;
  }
  const resize = window.go?.main?.PreampShell?.SetUIScale;
  if (typeof resize === 'function') {
    Promise.resolve().then(() => resize(scale)).catch((err) => console.warn('前放窗口缩放失败：', err));
  }
}

async function rpc(path, options = {}) {
  if (!rpcPort || !rpcToken) throw new Error('前放窗口通信参数无效');
  const response = await fetch(`http://127.0.0.1:${rpcPort}${path}`, {
    ...options,
    headers: {
      ...(options.headers || {}),
      'X-IC9700-PREAMP-TOKEN': rpcToken,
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
    const data = await rpc('/api/preamp/ui-scale', { method: 'GET', headers: {} });
    if (UI_SCALE_OPTIONS.includes(Number(data.scale))) {
      applyUIScale(Number(data.scale));
      return;
    }
  } catch (_) {
    // The scale injected at startup remains a safe fallback.
  }
  try {
    applyUIScale(Number(injected.scale || localStorage.getItem(UI_SCALE_KEY)));
  } catch (_) {
    applyUIScale(100);
  }
}

window.addEventListener('storage', (event) => {
  if (event.key === UI_SCALE_KEY) void syncUIScale();
});

function setStateValue(id, known, enabled) {
  const el = $(id);
  if (!el) return;
  el.textContent = known ? (enabled ? 'ON' : 'OFF') : '读取失败';
  el.className = `preamp-state-value ${known ? (enabled ? 'on' : 'off') : 'unknown'}`;
}

function updateToggle(button, connected, known, enabled, onLabel = '关闭', offLabel = '开启') {
  button.disabled = !connected || !known || controlInFlight;
  button.textContent = enabled ? onLabel : offLabel;
  button.classList.toggle('selected', !!enabled);
}

function render9700(state) {
  $('ic9700Panel').hidden = false;
  $('ic705Panel').hidden = true;

  const known = !!state.preampKnown;
  setStateValue('internalState', known, !!state.internalEnabled);
  setStateValue('externalState', known, !!state.externalEnabled);
  updateToggle($('internalToggle'), !!state.connected, known, !!state.internalEnabled);
  updateToggle($('externalToggle'), !!state.connected, !!state.externalKnown, !!state.externalEnabled);

  const byBand = new Map((state.bands || []).map((item) => [item.band, item]));
  for (const [band, suffix] of [['144M', '144'], ['430M', '430'], ['1200M', '1200']]) {
    const data = byBand.get(band) || {};
    setStateValue(`biasState${suffix}`, !!data.biasKnown, !!data.biasEnabled);
    const button = document.querySelector(`.bias-toggle[data-band="${band}"]`);
    if (button) updateToggle(button, !!state.connected, !!data.biasKnown, !!data.biasEnabled, '关闭偏置', '开启偏置');
  }
}

function render705(state) {
  $('ic9700Panel').hidden = true;
  $('ic705Panel').hidden = false;
  const known = !!state.preampKnown;
  document.querySelectorAll('.ic705-choice').forEach((button) => {
    const value = Number(button.dataset.value);
    button.disabled = !state.connected || !known || controlInFlight;
    button.classList.toggle('selected', known && Number(state.preampValue) === value);
  });
}

function renderState(state) {
  currentState = state || null;
  const connected = !!state?.connected;
  const model = state?.model || '—';
  setText('modelLabel', model);
  setText('transportLabel', state?.transport === 'skycat'
    ? 'SkyCAT TCP'
    : state?.transport === 'wifi'
      ? 'Wi-Fi / RS-BA1'
      : state?.transport === 'serial'
        ? 'USB / Bluetooth / 串口'
        : '—');
  $('connectionState').textContent = connected ? '已连接' : '未连接';
  $('connectionState').className = `sat-state-pill ${connected ? 'sat-on' : 'sat-off'}`;
  $('refreshBtn').disabled = !connected || refreshInFlight || controlInFlight;

  if (model === 'IC-9700') render9700(state);
  else if (model === 'IC-705') render705(state);
  else {
    $('ic9700Panel').hidden = true;
    $('ic705Panel').hidden = true;
  }

  setText('lastTX', state?.lastTX || 'No data');
  setText('lastRX', state?.lastRX || 'No data');
  if (!connected) showMessage('请先连接 IC-9700 或 IC-705，再读取前放状态。');
  else if (state.error) showMessage(state.error, 'error');
  else if (model === 'IC-9700') showMessage('已同步当前操作频段的前放选择及 144M / 430M / 1200M 三路独立偏置。');
  else showMessage('已同步 IC-705 内置前放状态。144 / 430 MHz 请使用 OFF / ON。');
}

async function refresh() {
  if (refreshInFlight || controlInFlight) return;
  refreshInFlight = true;
  $('refreshBtn').disabled = true;
  try {
    const data = await rpc('/api/preamp/state', { method: 'GET', headers: {} });
    renderState(data.state || {});
  } catch (err) {
    showMessage(String(err?.message || err), 'error');
  } finally {
    refreshInFlight = false;
    $('refreshBtn').disabled = !currentState?.connected || controlInFlight;
  }
}

async function setControl(payload, label) {
  if (!currentState?.connected || controlInFlight) return;
  controlInFlight = true;
  renderState(currentState);
  showMessage(`${label}…`);
  try {
    const data = await rpc('/api/preamp/control', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    if (data.state) renderState(data.state);
    showMessage(`${label}完成`, 'ok');
  } catch (err) {
    showMessage(String(err?.message || err), 'error');
    try {
      const data = await rpc('/api/preamp/state', { method: 'GET', headers: {} });
      renderState(data.state || {});
    } catch (_) {}
  } finally {
    controlInFlight = false;
    if (currentState) renderState(currentState);
  }
}

$('internalToggle').addEventListener('click', () => {
  const state = currentState;
  if (!state?.preampKnown) return;
  void setControl({ control: 'internal', enabled: !state.internalEnabled }, `${state.internalEnabled ? '关闭' : '开启'}内置 P.AMP`);
});

$('externalToggle').addEventListener('click', () => {
  const state = currentState;
  if (!state?.externalKnown) return;
  void setControl({ control: 'external', enabled: !state.externalEnabled }, `${state.externalEnabled ? '关闭' : '开启'} EXT-P.AMP`);
});

document.querySelectorAll('.bias-toggle').forEach((button) => {
  button.addEventListener('click', () => {
    const band = button.dataset.band;
    const item = currentState?.bands?.find((entry) => entry.band === band);
    if (!item?.biasKnown) return;
    void setControl({ control: 'bias', band, enabled: !item.biasEnabled }, `${band} 外置前放偏置`);
  });
});

document.querySelectorAll('.ic705-choice').forEach((button) => {
  button.addEventListener('click', () => {
    const value = Number(button.dataset.value);
    const labels = ['OFF', 'P.AMP1 / ON', 'P.AMP2'];
    void setControl({ control: 'internal', value }, `IC-705 前放 ${labels[value]}`);
  });
});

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
renderState({ connected: false, model: '—', preampKnown: false, bands: [] });
void syncUIScale();
void refresh();
window.setInterval(() => void refresh(), 3500);
window.setInterval(() => void syncUIScale(), 1500);
