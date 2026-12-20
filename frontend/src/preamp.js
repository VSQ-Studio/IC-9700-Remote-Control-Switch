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
  if (el && el.textContent !== String(value ?? '') ) el.textContent = String(value ?? '');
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
  if (event.key === UI_SCALE_KEY) syncUIScale();
});

function formatFrequency(hz) {
  const value = Number(hz || 0);
  return value > 0 ? (value / 1e6).toFixed(6) : '—';
}

function setStateValue(id, known, enabled, unavailableText = '—') {
  const el = $(id);
  if (!el) return;
  if (!known) {
    el.textContent = unavailableText;
    el.className = 'preamp-state-value';
    return;
  }
  el.textContent = enabled ? 'ON' : 'OFF';
  el.className = `preamp-state-value ${enabled ? 'on' : 'off'}`;
}

function setControlButton(button, enabled, isOn, active) {
  button.disabled = !enabled || controlInFlight;
  if (button.dataset.control === 'bias') {
    button.textContent = isOn ? '关闭偏置' : '开启偏置';
  } else {
    button.textContent = isOn ? '关闭' : '开启';
  }
  button.classList.toggle('selected', !!isOn && active);
}

function render9700(state) {
  $('ic9700Panel').hidden = false;
  $('ic705Panel').hidden = true;
  const byBand = new Map((state.bands || []).map((item) => [item.band, item]));
  for (const band of ['144M', '430M', '1200M']) {
    const data = byBand.get(band) || {};
    const card = document.querySelector(`[data-band-card="${band}"]`);
    card?.classList.toggle('is-current', !!data.current);
    const suffix = band === '144M' ? '144' : band === '430M' ? '430' : '1200';
    setStateValue(`internalState${suffix}`, !!data.internalKnown, !!data.internalEnabled,
      data.current ? '未知' : '非当前频段');
    setStateValue(`externalState${suffix}`, !!data.externalKnown, !!data.externalEnabled,
      data.current ? '未知' : '非当前频段');
    setStateValue(`biasState${suffix}`, !!data.biasKnown, !!data.biasEnabled, '读取失败');

    const buttons = card?.querySelectorAll('.preamp-switch') || [];
    for (const button of buttons) {
      const control = button.dataset.control;
      if (control === 'bias') {
        setControlButton(button, !!state.connected && !!data.biasKnown, !!data.biasEnabled, true);
      } else {
        const known = control === 'internal' ? !!data.internalKnown : !!data.externalKnown;
        const enabled = control === 'internal' ? !!data.internalEnabled : !!data.externalEnabled;
        setControlButton(button, !!state.connected && !!data.current && known, enabled, !!data.current);
      }
    }
  }
}

function render705(state) {
  $('ic9700Panel').hidden = true;
  $('ic705Panel').hidden = false;
  const choices = [...document.querySelectorAll('.ic705-choice')];
  const bandKnown = !!state.currentBandKnown;
  const allowed = !bandKnown ? [] : (state.ic705TwoState ? [0, 1] : [0, 1, 2]);
  $('ic705BandRule').textContent = !bandKnown
    ? '当前频率未知，暂不可操作'
    : state.ic705TwoState
      ? '144 MHz / 430 MHz：OFF / ON'
      : '其他频段：OFF / P.AMP1 / P.AMP2';
  $('ic705BandNote').textContent = !bandKnown
    ? '无法读取当前频率，程序无法确认是否处于 144 MHz 或 430 MHz 频段。为避免误发 P.AMP2，当前档位选择已锁定，请刷新状态。'
    : state.ic705TwoState
      ? '当前处于 144 MHz 或 430 MHz 频段，IC-705 仅支持 OFF / ON。P.AMP2 不可用。'
      : '当前频段支持 OFF、P.AMP1、P.AMP2 三种选择。切换频段后会自动按对应规则重新显示。';
  choices.forEach((button) => {
    const value = Number(button.dataset.value);
    const title = button.querySelector('span');
    const subtitle = button.querySelector('small');
    if (state.ic705TwoState && value === 1) {
      title.textContent = 'ON';
      subtitle.textContent = '开启前放';
    } else if (value === 1) {
      title.textContent = 'P.AMP1';
      subtitle.textContent = '前放档位 1';
    } else if (value === 2) {
      title.textContent = 'P.AMP2';
      subtitle.textContent = '前放档位 2';
    } else {
      title.textContent = 'OFF';
      subtitle.textContent = '关闭前放';
    }
    button.hidden = !allowed.includes(value);
    button.disabled = !state.connected || !state.preampKnown || controlInFlight || !allowed.includes(value);
    button.classList.toggle('selected', bandKnown && !!state.preampKnown && Number(state.preampValue) === value);
  });
}

function renderState(state) {
  currentState = state || null;
  const connected = !!state?.connected;
  const model = state?.model || '—';
  setText('modelLabel', model);
  setText('frequencyValue', formatFrequency(state?.frequency));
  setText('currentBandLabel', state?.currentBandKnown ? state.currentBand : '频段未知');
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
  else if (model === 'IC-9700') showMessage('已读取当前频段前放状态及 144M / 430M / 1200M 三路外置偏置。');
  else showMessage('已读取 IC-705 当前频段的内置前放状态。');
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
  if (controlInFlight) return;
  controlInFlight = true;
  renderState(currentState || {});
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
    await refreshAfterFailure();
  } finally {
    controlInFlight = false;
    if (currentState) renderState(currentState);
  }
}

async function refreshAfterFailure() {
  try {
    const data = await rpc('/api/preamp/state', { method: 'GET', headers: {} });
    renderState(data.state || {});
  } catch (_) {}
}

for (const button of document.querySelectorAll('.preamp-switch')) {
  button.addEventListener('click', () => {
    if (!currentState?.connected) return;
    const control = button.dataset.control;
    const band = button.dataset.band;
    const data = currentState.bands?.find((item) => item.band === band);
    if (control === 'bias') {
      if (!data?.biasKnown) return;
      void setControl({ control, band, enabled: !data.biasEnabled }, `${band} 外置前放偏置`);
      return;
    }
    if (!data?.current) return;
    const enabled = control === 'internal' ? !data.internalEnabled : !data.externalEnabled;
    const label = control === 'internal' ? `${band} 内置 P.AMP` : `${band} EXT-P.AMP`;
    void setControl({ control, band, enabled }, label);
  });
}

for (const button of document.querySelectorAll('.ic705-choice')) {
  button.addEventListener('click', () => {
    if (!currentState?.connected) return;
    const value = Number(button.dataset.value);
    const labels = ['OFF', 'P.AMP1 / ON', 'P.AMP2'];
    void setControl({ control: 'internal', value }, `IC-705 前放 ${labels[value]}`);
  });
}

$('refreshBtn').onclick = refresh;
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
try {
  applyUIScale(Number(injected.scale || localStorage.getItem(UI_SCALE_KEY) || 100));
} catch (_) {
  applyUIScale(100);
}
void syncUIScale();
renderState({ connected: false, model: '—', bands: [] });
void refresh();
window.setInterval(() => refresh(), 3500);
window.setInterval(() => syncUIScale(), 1500);
