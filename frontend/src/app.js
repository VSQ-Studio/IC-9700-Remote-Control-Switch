import {
  ListSerialPorts,
  Connect,
  ConnectSkyCAT,
  ConnectWiFi,
  Disconnect,
  RefreshStatus,
  RefreshRadioAssist,
  SetDataOffInput,
  SetDataInput,
  SetAllLAN,
  SetAllWLAN,
  SetAllUSB,
  SetRadioModel,
  SetUSBOutput,
  SetSpeechCompressor,
  SetCompLevel,
  SetCWKeyingSpeed,
  SetRFPower,
  CheckForUpdates,
  DownloadAndInstall,
  Exit,
  OpenSatelliteWindow,
  OpenPreampWindow,
  OpenModLevelWindow,
  SetUIScale,
} from './wailsjs/go/main/App.js';

import {
  DEFAULT_SKYCAT_ADDRESS,
  DEFAULT_WIFI_HOST,
  DEFAULT_RSBA1_CONTROL_PORT,
  DEFAULT_RSBA1_SERIAL_PORT,
  isValidSkyCATAddress,
  upgradeConnectionConfig,
  DEFAULT_RADIO_MODEL,
  normalizeRadioModel,
  transportsForModel,
} from './connection-settings.mjs';

const INPUTS_IC9700 = ['MIC', 'ACC', 'MIC + ACC', 'USB', 'MIC + USB', 'LAN'];
const INPUTS_IC705 = ['MIC', 'USB', 'MIC + USB', 'WLAN'];
let activeRadioModel = DEFAULT_RADIO_MODEL;
const STORAGE_KEY = 'ic9700-remote-io-connection';
const THEME_KEY = 'ic9700-remote-io-theme';
const UI_SCALE_KEY = 'ic9700-remote-io-ui-scale';
const UI_SCALE_OPTIONS = [100, 125];
let refreshingMain = false;
let refreshingAssist = false;
let assistState = null;
let lastSatelliteMode = null;
let connectedInUI = false;
let connectActionBusy = false;

const $ = (id) => document.getElementById(id);

function showMessage(text, kind = '') {
  const el = $('message');
  el.textContent = text;
  el.className = `message ${kind}`;
}

function showSatMessage(text, kind = '') {
  const el = $('satMessage');
  el.textContent = text;
  el.className = `message ${kind}`;
}

function setConnectionUI(connected, port = '', saved = null) {
  connectedInUI = !!connected;
  $('connectionLamp').className = `lamp ${connected ? 'online' : 'offline'}`;
  $('connectionText').textContent = connected ? '已连接' : '未连接';
  $('connectionDetail').textContent = connected
    ? `${port} · CI-V`
    : saved?.transport === 'skycat'
      ? `SkyCAT ${saved.address || DEFAULT_SKYCAT_ADDRESS} · 已保存`
      : saved?.transport === 'wifi'
        ? `IC-705 Wi-Fi ${saved.wifiHost || DEFAULT_WIFI_HOST} · 已保存`
        : saved?.port ? `${saved.port} · ${saved.baud} bps · 已保存` : '未配置端口';
  $('mainConnectBtn').textContent = connected ? '断开连接' : '连接';
}

function makeChoiceButtons(containerId, setter) {
  const host = $(containerId);
  host.innerHTML = '';
  const choices = activeRadioModel === 'IC-705' ? INPUTS_IC705 : INPUTS_IC9700;
  for (const value of choices) {
    const button = document.createElement('button');
    button.className = 'choice-btn';
    button.textContent = value;
    button.onclick = async () => {
      await perform(async () => {
        await requireConnected();
        await setter(value);
        await refresh();
      }, `设置 ${value}`);
    };
    host.appendChild(button);
  }
}

function setSelected(containerId, value) {
  for (const b of $(containerId).querySelectorAll('.choice-btn')) {
    b.classList.toggle('selected', b.textContent === value);
  }
}

function setStatePill(id, value, extra = '') {
  const el = $(id);
  el.textContent = value || '—';
  el.className = `state-pill ${value ? 'known' : 'unknown'} ${extra}`.trim();
}

async function perform(action, label) {
  try {
    showMessage(`${label}…`);
    await action();
    showMessage(`${label}完成`, 'ok');
  } catch (err) {
    console.error(err);
    showMessage(String(err?.message || err), 'error');
  }
}

function getSavedConnection() {
  let saved;
  try {
    saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || 'null');
  } catch {
    return null;
  }
  const upgraded = upgradeConnectionConfig(saved);
  if (upgraded !== saved) {
    try { localStorage.setItem(STORAGE_KEY, JSON.stringify(upgraded)); } catch {}
  }
  return upgraded;
}

function saveConnection(port, baud, transport = 'serial', address = DEFAULT_SKYCAT_ADDRESS, model = activeRadioModel, wifi = {}) {
  const config = { port, baud, transport, address, model: normalizeRadioModel(model), ...wifi };
  localStorage.setItem(STORAGE_KEY, JSON.stringify(config));
  return config;
}

async function refreshPorts(selected = '') {
  const ports = await ListSerialPorts();
  const select = $('portSelect');
  select.innerHTML = '';
  if (!ports.length) {
    const option = document.createElement('option');
    option.value = '';
    option.textContent = '未发现串口';
    select.appendChild(option);
    return;
  }
  for (const port of ports) {
    const option = document.createElement('option');
    option.value = port;
    option.textContent = port;
    select.appendChild(option);
  }
  const preferred = selected || getSavedConnection()?.port;
  if (preferred && ports.includes(preferred)) select.value = preferred;
}

function updateTransportOptions(model, selected = '') {
  const select = $('transportSelect');
  const choices = normalizeRadioModel(model) === 'IC-705'
    ? [
      ['usb', 'USB CI-V（虚拟 COM）'],
      ['bluetooth', 'Bluetooth SPP（虚拟 COM）'],
      ['wifi', 'Wi-Fi（RS-BA1 UDP）'],
      ['skycat', 'SkyCAT TCP（原始 CI-V）'],
    ]
    : [
      ['serial', '本地 CI-V 串口（原方式）'],
      ['skycat', 'SkyCAT 独立 TCP 辅助端口'],
    ];
  select.innerHTML = '';
  for (const [value, label] of choices) {
    const option = document.createElement('option');
    option.value = value;
    option.textContent = label;
    select.appendChild(option);
  }
  const preferred = selected || choices[0][0];
  select.value = choices.some(([value]) => value === preferred && !select.querySelector(`option[value="${value}"]`)?.disabled)
    ? preferred : choices[0][0];
  updateTransportFields();
}

function updateTransportFields() {
  const transport = $('transportSelect').value;
  const serial = ['serial', 'usb', 'bluetooth'].includes(transport);
  $('serialConnectionFields').style.display = serial ? 'grid' : 'none';
  $('skycatConnectionFields').style.display = transport === 'skycat' ? 'grid' : 'none';
  $('wifiConnectionFields').style.display = transport === 'wifi' ? 'grid' : 'none';
  $('transportHint').textContent = transport === 'bluetooth'
    ? '请先在 Windows 蓝牙设置中配对 IC-705，再选择配对设备创建的 CI-V 虚拟 COM 端口。'
    : transport === 'wifi'
      ? '使用 IC-705 WLAN Remote Settings 的用户名和密码建立 RS-BA1 UDP 会话，仅启用 CI-V 控制数据流。'
      : transport === 'skycat'
        ? (activeRadioModel === 'IC-705' ? '通过本机 SkyCAT TCP 端口直接交换完整 CI-V 帧，默认 127.0.0.1:4537。' : '连接现有 SkyCAT 独立 TCP 辅助端口。')
        : 'USB 与 Bluetooth SPP 均通过 Windows 虚拟 COM 串口传输 CI-V。';
}

function openConnectDialog(message = '') {
  const saved = getSavedConnection();
  $('connectOverlay').classList.remove('hidden');
  const model = normalizeRadioModel(saved?.model);
  $('modelSelect').value = model;
  activeRadioModel = model;
  updateTransportOptions(model, saved?.transport || '');
  $('skycatAddress').value = saved?.address || DEFAULT_SKYCAT_ADDRESS;
  $('wifiHost').value = saved?.wifiHost || DEFAULT_WIFI_HOST;
  $('wifiUsername').value = saved?.wifiUsername || '';
  $('wifiPassword').value = saved?.wifiPassword || '';
  $('wifiControlPort').value = String(saved?.wifiControlPort || DEFAULT_RSBA1_CONTROL_PORT);
  $('wifiSerialPort').value = String(saved?.wifiSerialPort || DEFAULT_RSBA1_SERIAL_PORT);
  $('baudSelect').value = String(saved?.baud || 115200);
  $('connectDialogMessage').textContent = message || '选择端口和波特率后点击“保存”。保存后请手动点击主界面的“连接”。';
  // RS-BA1 virtual COM enumeration can take time; do not enumerate serial
  // ports merely because the SkyCAT TCP dialog was opened.
  if (['serial', 'usb', 'bluetooth'].includes($('transportSelect').value)) {
    refreshPorts(saved?.port).catch((err) => {
      if (['serial', 'usb', 'bluetooth'].includes($('transportSelect').value))
        $('connectDialogMessage').textContent = `串口扫描失败：${err?.message || err}`;
    });
  }
}

function closeConnectDialog() {
  $('connectOverlay').classList.add('hidden');
}

async function attemptConnectFromSaved() {
  const saved = getSavedConnection();
  if (!saved || (!['skycat', 'wifi'].includes(saved.transport) && !saved.port)) {
    openConnectDialog('请先配置 USB / Bluetooth 串口、IC-705 Wi-Fi 或 SkyCAT TCP。');
    return false;
  }
  try {
    const model = normalizeRadioModel(saved.model);
    await SetRadioModel(model);
    const isSkyCAT = saved.transport === 'skycat';
    const isWiFi = saved.transport === 'wifi';
    if (isWiFi) {
      if (model !== 'IC-705') throw new Error('RS-BA1 Wi-Fi is only available for IC-705');
      if (!saved.wifiUsername || !saved.wifiPassword) {
        openConnectDialog('请填写 IC-705 WLAN Remote Settings 中的用户名和密码。');
        return false;
      }
    }
    showMessage(`正在连接 ${isSkyCAT ? saved.address : isWiFi ? saved.wifiHost : saved.port}…`);
    if (isSkyCAT) await ConnectSkyCAT(saved.address || DEFAULT_SKYCAT_ADDRESS);
    else if (isWiFi) await ConnectWiFi(
      saved.wifiHost || DEFAULT_WIFI_HOST,
      saved.wifiUsername,
      saved.wifiPassword,
      Number(saved.wifiControlPort || DEFAULT_RSBA1_CONTROL_PORT),
      Number(saved.wifiSerialPort || DEFAULT_RSBA1_SERIAL_PORT),
    );
    else await Connect(saved.port, Number(saved.baud || 115200));
    // Connection success should not wait on serial CI-V queries.
    const detail = isSkyCAT ? `SkyCAT ${saved.address || DEFAULT_SKYCAT_ADDRESS}`
      : isWiFi ? `IC-705 Wi-Fi ${saved.wifiHost || DEFAULT_WIFI_HOST}`
        : `${saved.transport === 'bluetooth' ? 'Bluetooth' : 'USB'} ${saved.port}`;
    setConnectionUI(true, detail, saved);
    showMessage('连接成功，正在读取电台设置…', 'ok');
    void refreshAll().then(() => {
      showMessage('电台状态读取完成', 'ok');
    }).catch(err => {
      showMessage(`读取电台状态失败：${err?.message || err}`, 'error');
    });
    return true;
  } catch (err) {
    showMessage(`连接失败：${err?.message || err}`, 'error');
    return false;
  }
}

async function requireConnected() {
  const status = await RefreshStatus();
  if (status.connected) return status;
  throw new Error('请先点击“连接”按钮连接电台');
}

function applyAssistEnabled(connected) {
  for (const element of document.querySelectorAll('.assist-control')) {
    element.querySelectorAll('button, input').forEach((control) => {
      control.disabled = !connected;
    });
  }
}

function setAssistState(data) {
  assistState = data || null;
  const connected = !!data?.connected;
  const knownConnected = !!data?.speechCompressorKnown;
  const stateEl = $('compressorState');
  stateEl.textContent = knownConnected ? (data.speechCompressor ? 'ON' : 'OFF') : '—';
  stateEl.className = `assist-state ${knownConnected ? (data.speechCompressor ? 'on' : 'off') : 'unknown'}`;

  const overallKnown = knownConnected ||
    (Number.isInteger(data?.compLevel) && data.compLevel >= 0 && data.compLevel <= 10) ||
    (Number.isInteger(data?.cwKeyingSpeed) && data.cwKeyingSpeed >= 6 && data.cwKeyingSpeed <= 48) ||
    (Number.isInteger(data?.rfPower) && data.rfPower >= 0 && data.rfPower <= 100);
  $('assistStatePill').textContent = overallKnown ? '已同步' : '—';
  $('assistStatePill').className = `state-pill ${overallKnown ? 'known' : 'unknown'}`;

  $('compressorToggleBtn').textContent = knownConnected
    ? (data.speechCompressor ? '关闭压缩' : '开启压缩')
    : '压缩开关';

  $('compLevelValue').textContent = Number.isInteger(data?.compLevel) && data.compLevel >= 0
    ? `LEVEL ${data.compLevel}`
    : 'LEVEL —';
  $('compLevelValue').classList.toggle('known', Number.isInteger(data?.compLevel) && data.compLevel >= 0);

  if (Number.isInteger(data?.cwKeyingSpeed) && data.cwKeyingSpeed >= 6 && data.cwKeyingSpeed <= 48) {
    $('cwSpeedValue').textContent = `${data.cwKeyingSpeed} WPM`;
    $('cwSpeedSlider').value = String(data.cwKeyingSpeed);
  } else {
    $('cwSpeedValue').textContent = '— WPM';
  }

  if (Number.isInteger(data?.rfPower) && data.rfPower >= 0 && data.rfPower <= 100) {
    $('rfPowerValue').textContent = `${data.rfPower}%`;
    $('rfPowerSlider').value = String(data.rfPower);
  } else {
    $('rfPowerValue').textContent = '—%';
  }

  applyAssistEnabled(connected);
}

async function refresh() {
  if (refreshingMain) return null;
  refreshingMain = true;
  try {
    const status = await RefreshStatus();
    const saved = getSavedConnection();
    setConnectionUI(status.connected, status.port, saved);
    setStatePill('dataOffState', status.dataOffInput);
    setStatePill('dataState', status.dataInput);
    setStatePill('usbState', status.usbOutput);
    setSelected('dataOffButtons', status.dataOffInput);
    setSelected('dataButtons', status.dataInput);
    $('lastTX').textContent = status.lastTX || 'No data';
    $('lastRX').textContent = status.lastRX || 'No data';

    // Entering/exiting SAT changes the active CI-V context. The RF power
    // control uses command 14/0A against that current context, so stale UI
    // values are unsafe. Detect the SAT transition in the normal lightweight
    // status poll and immediately re-read the full radio-assist state.
    const satelliteModeChanged = status.connected &&
      status.satelliteModeKnown &&
      lastSatelliteMode !== null &&
      status.satelliteMode !== lastSatelliteMode;

    if (status.connected && status.satelliteModeKnown) {
      lastSatelliteMode = !!status.satelliteMode;
    } else if (!status.connected) {
      lastSatelliteMode = null;
    }

    for (const button of document.querySelectorAll('.choice-btn, .output-btn, .wide-action')) {
      button.disabled = !status.connected;
    }
    $('refreshState').disabled = !status.connected;
    $('satMenuBtn').disabled = status.transport === 'skycat' || activeRadioModel === 'IC-705';
    $('preampMenuBtn').disabled = !status.connected;
    $('preampMenuBtn').title = '前放控制（支持 SkyCAT TCP）';
    $('modLevelMenuBtn').disabled = !status.connected;
    $('modLevelMenuBtn').title = 'MOD Input 电平控制（支持 SkyCAT TCP）';
    $('satMenuBtn').title = activeRadioModel === 'IC-705'
      ? '当前 SAT 控制命令仅适配 IC-9700'
      : status.transport === 'skycat'
        ? 'SkyCAT 辅助端口不允许修改卫星 VFO 或模式，请使用 SkyRoof'
        : '卫星控制';
    if (!status.connected) {
      setAssistState(null);
    }
    if (status.error && status.connected) showMessage(status.error, 'error');
    if (satelliteModeChanged) {
      await refreshRadioAssist();
    }
    return status;
  } finally {
    refreshingMain = false;
  }
}

async function refreshRadioAssist() {
  if (refreshingAssist) return null;
  refreshingAssist = true;
  try {
    const data = await RefreshRadioAssist();
    setAssistState(data);
    if (data.lastTX) $('lastTX').textContent = data.lastTX;
    if (data.lastRX) $('lastRX').textContent = data.lastRX;
    if (data.error && data.speechCompressorKnown) showMessage(data.error, 'error');
    return data;
  } finally {
    refreshingAssist = false;
  }
}

async function refreshAll() {
  const status = await refresh();
  if (status?.connected) await refreshRadioAssist();
  else setAssistState(null);
  return status;
}

async function writeAssist(action, label) {
  await perform(async () => {
    await requireConnected();
    await action();
    await refreshRadioAssist();
  }, label);
}

function setupWheelSlider(wrapperId, sliderId, min, max, step, valueWriter) {
  const wrapper = $(wrapperId);
  const slider = $(sliderId);
  wrapper.addEventListener('wheel', (event) => {
    if (slider.disabled) return;
    event.preventDefault();
    const direction = event.deltaY < 0 ? 1 : -1;
    const current = Number(slider.value);
    const next = Math.max(min, Math.min(max, current + direction * step));
    if (next === current) return;
    slider.value = String(next);
    valueWriter(next);
  }, { passive: false });
}

function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  $('themeBtn').textContent = theme === 'day' ? '☀' : '☾';
  localStorage.setItem(THEME_KEY, theme);
}

function getUIScale() {
  try {
    const saved = Number(localStorage.getItem(UI_SCALE_KEY));
    return UI_SCALE_OPTIONS.includes(saved) ? saved : 100;
  } catch (_) {
    return 100;
  }
}

function applyUIScale(scale, persist = true) {
  const safeScale = UI_SCALE_OPTIONS.includes(Number(scale)) ? Number(scale) : 100;
  const inversePercent = 10000 / safeScale;
  const shell = document.querySelector('.app-shell');
  if (shell) {
    // Keep the shell at the full available width. A reciprocal width here
    // caused a large unused strip on the right on some Windows DPI settings.
    // WebView2 already applies the OS display scale to CSS pixels; this zoom
    // is only the optional application-level preference selected by the user.
    shell.style.width = '100%';
    shell.style.marginInline = 'auto';
    shell.style.zoom = safeScale === 100 ? '' : `${safeScale}%`;
  }
  const overlay = $('connectOverlay');
  if (overlay) {
    if (safeScale === 100) {
      overlay.style.zoom = '';
      overlay.style.width = '';
      const dialog = overlay.querySelector('.connection-dialog');
      if (dialog) dialog.style.maxHeight = '';

      overlay.style.height = '';
      overlay.style.inset = '';
      overlay.style.left = '';
      overlay.style.top = '';
    } else {
      overlay.style.inset = 'auto';
      overlay.style.left = '0';
      overlay.style.top = '0';
      overlay.style.width = `${inversePercent}vw`;
      overlay.style.height = `${inversePercent}vh`;
      const dialog = overlay.querySelector('.connection-dialog');
      if (dialog) dialog.style.maxHeight = `calc(${inversePercent}vh - 40px)`;
      overlay.style.zoom = `${safeScale}%`;
    }
  }
  const selector = $('uiScaleSelect');
  if (selector) selector.value = String(safeScale);
  if (persist) {
    try { localStorage.setItem(UI_SCALE_KEY, String(safeScale)); } catch (err) {
      console.warn('无法保存界面放大倍率：', err);
    }
  }
  // Resize the native window border/frame as well as synchronizing the SAT window.
  void SetUIScale(safeScale).catch((err) => {
    console.warn('调整原生窗口大小失败：', err);
  });
  return safeScale;
}

$('exitBtn').onclick = async () => {
  try { await Exit(); } catch (err) { console.error(err); }
};

$('connectMenuBtn').onclick = () => openConnectDialog();
$('uiScaleSelect').onchange = () => {
  const scale = applyUIScale(Number($('uiScaleSelect').value));
  showMessage(`界面放大倍率已设置为 ${scale}%`, 'ok');
};
$('closeConnectBtn').onclick = closeConnectDialog;
$('cancelConnectBtn').onclick = closeConnectDialog;
$('connectOverlay').addEventListener('click', (event) => {
  if (event.target === $('connectOverlay')) closeConnectDialog();
});
$('modelSelect').onchange = () => {
  if (connectedInUI) {
    $('modelSelect').value = activeRadioModel;
    showMessage('请先断开当前电台连接，再切换型号。', 'error');
    return;
  }
  activeRadioModel = normalizeRadioModel($('modelSelect').value);
  updateTransportOptions(activeRadioModel);
  makeChoiceButtons('dataOffButtons', SetDataOffInput);
  makeChoiceButtons('dataButtons', SetDataInput);
  $('setLanBtn').style.display = activeRadioModel === 'IC-9700' ? '' : 'none';
  $('setWlanBtn').style.display = activeRadioModel === 'IC-705' ? '' : 'none';
};
$('transportSelect').onchange = () => {
  updateTransportFields();
  if (['serial', 'usb', 'bluetooth'].includes($('transportSelect').value)) {
    refreshPorts($('portSelect').value).catch((err) => {
      if (['serial', 'usb', 'bluetooth'].includes($('transportSelect').value))
        $('connectDialogMessage').textContent = `串口扫描失败：${err?.message || err}`;
    });
  }
};
$('refreshPorts').onclick = () => refreshPorts($('portSelect').value).catch((err) => {
  $('connectDialogMessage').textContent = `串口扫描失败：${err?.message || err}`;
});
$('applyConnectBtn').onclick = async () => {
  const port = $('portSelect').value;
  const baud = Number($('baudSelect').value);
  const transport = $('transportSelect').value;
  const model = normalizeRadioModel($('modelSelect').value);
  const address = $('skycatAddress').value.trim() || DEFAULT_SKYCAT_ADDRESS;
  const wifiHost = $('wifiHost').value.trim() || DEFAULT_WIFI_HOST;
  const wifiUsername = $('wifiUsername').value.trim();
  const wifiPassword = $('wifiPassword').value;
  const wifiControlPort = Number($('wifiControlPort').value || DEFAULT_RSBA1_CONTROL_PORT);
  const wifiSerialPort = Number($('wifiSerialPort').value || DEFAULT_RSBA1_SERIAL_PORT);
  if (['serial', 'usb', 'bluetooth'].includes(transport) && !port) {
    $('connectDialogMessage').textContent = '请先选择有效串口。';
    return;
  }
  if (transport === 'skycat' && !isValidSkyCATAddress(address)) {
    $('connectDialogMessage').textContent = '请输入有效的本机 SkyCAT 地址，如 127.0.0.1:4537。';
    return;
  }
  if (transport === 'wifi' && model !== 'IC-705') {
    $('connectDialogMessage').textContent = 'RS-BA1 Wi-Fi 仅适用于 IC-705。';
    return;
  }
  if (transport === 'wifi' && (!wifiHost || !wifiUsername || !wifiPassword ||
      !Number.isInteger(wifiControlPort) || wifiControlPort < 1 || wifiControlPort > 65535 ||
      !Number.isInteger(wifiSerialPort) || wifiSerialPort < 1 || wifiSerialPort > 65535)) {
    $('connectDialogMessage').textContent = '请填写有效的电台地址、RS-BA1 用户名、密码及 UDP 端口。';
    return;
  }
  try {
    $('applyConnectBtn').disabled = true;
    $('connectDialogMessage').textContent = '正在保存连接设置…';
    const wifi = transport === 'wifi' ? { wifiHost, wifiUsername, wifiPassword, wifiControlPort, wifiSerialPort } : {};
    const saved = saveConnection(port, baud, transport, address, model, wifi);
    closeConnectDialog();
    // Saving config is a local operation; never await radio readback here.
    showMessage(transport === 'skycat'
      ? `已保存 SkyCAT CI-V TCP 地址 ${address}，请手动点击“连接”`
      : transport === 'wifi'
        ? `已保存 IC-705 Wi-Fi / RS-BA1 配置 ${wifiHost}，请手动点击“连接”`
        : `已保存 ${model} ${transport.toUpperCase()} 配置：${port} · ${baud} bps，请手动点击“连接”`, 'ok');
    if (!$('connectionLamp').classList.contains('online'))
      setConnectionUI(false, '', saved);
  } catch (err) {
    $('connectDialogMessage').textContent = `无法保存设置：${err?.message || err}`;
  } finally {
    $('applyConnectBtn').disabled = false;
  }
};

$('mainConnectBtn').onclick = async () => {
  // A status request may be waiting for the radio; pressing Connect must
  // never wait on a redundant RefreshStatus before beginning the action.
  if (connectActionBusy) return;
  connectActionBusy = true;
  $('mainConnectBtn').disabled = true;
  try {
    if (connectedInUI) {
      await Disconnect();
      setConnectionUI(false, '', getSavedConnection());
      assistState = null;
      setAssistState(null);
      showMessage('已断开连接', 'ok');
    } else {
      await attemptConnectFromSaved();
    }
  } catch (err) {
    showMessage(`连接操作失败：${err?.message || err}`, 'error');
  } finally {
    connectActionBusy = false;
    $('mainConnectBtn').disabled = false;
  }
};

$('refreshState').onclick = () => perform(refreshAll, '读取状态');
$('setLanBtn').onclick = () => perform(async () => {
  await requireConnected();
  await SetAllLAN();
  await refreshAll();
}, '设置 LAN');
$('setWlanBtn').onclick = () => perform(async () => {
  await requireConnected();
  await SetAllWLAN();
  await refreshAll();
}, '设置 WLAN');
$('setUsbBtn').onclick = () => perform(async () => {
  await requireConnected();
  await SetAllUSB();
  await refreshAll();
}, '设置 USB');
$('usbAfBtn').onclick = () => perform(async () => {
  await requireConnected();
  await SetUSBOutput('AF');
  await refresh();
}, '切换 AF');
$('usbIfBtn').onclick = () => perform(async () => {
  await requireConnected();
  await SetUSBOutput('IF');
  await refresh();
}, '切换 IF');

$('compressorToggleBtn').onclick = async () => {
  if (!assistState?.speechCompressorKnown) {
    showMessage('请先连接电台并读取辅助设置', 'error');
    return;
  }
  await writeAssist(
    () => SetSpeechCompressor(!assistState.speechCompressor),
    assistState.speechCompressor ? '关闭话音压缩' : '开启话音压缩',
  );
};

$('compLevelMinusBtn').onclick = async () => {
  const level = Number(assistState?.compLevel);
  if (!Number.isInteger(level)) return;
  await writeAssist(() => SetCompLevel(Math.max(0, level - 1)), `COMP LEVEL ${Math.max(0, level - 1)}`);
};

$('compLevelPlusBtn').onclick = async () => {
  const level = Number(assistState?.compLevel);
  if (!Number.isInteger(level)) return;
  await writeAssist(() => SetCompLevel(Math.min(10, level + 1)), `COMP LEVEL ${Math.min(10, level + 1)}`);
};

$('cwSpeedSlider').addEventListener('change', async (event) => {
  const value = Number(event.target.value);
  await writeAssist(() => SetCWKeyingSpeed(value), `CW ${value} WPM`);
});

$('rfPowerSlider').addEventListener('change', async (event) => {
  const value = Number(event.target.value);
  await writeAssist(() => SetRFPower(value), `RF POWER ${value}%`);
});

setupWheelSlider('cwSpeedWheelZone', 'cwSpeedSlider', 6, 48, 1, (value) => {
  writeAssist(() => SetCWKeyingSpeed(value), `CW ${value} WPM`);
});

setupWheelSlider('rfPowerWheelZone', 'rfPowerSlider', 0, 100, 1, (value) => {
  writeAssist(() => SetRFPower(value), `RF POWER ${value}%`);
});

$('satMenuBtn').onclick = async () => {
  try {
    await OpenSatelliteWindow(document.documentElement.dataset.theme || 'day', getUIScale());
  } catch (err) {
    showMessage(`打开 SAT 窗口失败：${err?.message || err}`, 'error');
  }
};

$('preampMenuBtn').onclick = async () => {
  try {
    await OpenPreampWindow(document.documentElement.dataset.theme || 'day', getUIScale());
  } catch (err) {
    showMessage(`打开前放控制窗口失败：${err?.message || err}`, 'error');
  }
};

$('modLevelMenuBtn').onclick = async () => {
  try {
    await OpenModLevelWindow(document.documentElement.dataset.theme || 'day', getUIScale());
  } catch (err) {
    showMessage(`打开 MOD Level 控制窗口失败：${err?.message || err}`, 'error');
  }
};

$('themeBtn').onclick = () => {
  applyTheme(document.documentElement.dataset.theme === 'day' ? 'dark' : 'day');
};

$('updateBtn').onclick = async () => {
  const btn = $('updateBtn');
  if (btn.disabled) return;
  btn.disabled = true;
  const original = btn.textContent;
  try {
    btn.textContent = '检查中…';
    const info = await CheckForUpdates();
    if (!info.hasUpdate) {
      showMessage(`已是最新版本 v${info.currentVersion}`, 'ok');
      return;
    }
    btn.textContent = '更新中…';
    showMessage(`发现新版本 v${info.latestVersion}，正在下载更新…`);
    await DownloadAndInstall();
    showMessage('更新已下载，正在重启应用…', 'ok');
  } catch (err) {
    console.error(err);
    showMessage(`检查更新失败：${err?.message || err}`, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = original;
  }
};

makeChoiceButtons('dataOffButtons', SetDataOffInput);
makeChoiceButtons('dataButtons', SetDataInput);
$('setWlanBtn').style.display = 'none';
applyTheme(localStorage.getItem(THEME_KEY) === 'dark' ? 'dark' : 'day');
applyUIScale(getUIScale());

const savedOnStartup = getSavedConnection();
if (savedOnStartup) {
  activeRadioModel = normalizeRadioModel(savedOnStartup.model);
  void SetRadioModel(activeRadioModel).catch(() => {});
  if (activeRadioModel === 'IC-705') {
    $('setLanBtn').style.display = 'none';
    $('setWlanBtn').style.display = '';
    makeChoiceButtons('dataOffButtons', SetDataOffInput);
    makeChoiceButtons('dataButtons', SetDataInput);
  }
}
if (savedOnStartup?.transport !== 'skycat')
  void refreshPorts(savedOnStartup?.port).catch(() => {});
void refresh().catch(() => {});
// Connection is always a manual action. Auxiliary settings are read immediately
// after a successful connection or explicit full-state refresh, not by auto-connect.
setInterval(() => refresh().catch(() => {}), 5000);
