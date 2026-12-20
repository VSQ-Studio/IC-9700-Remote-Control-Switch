// Pure connection-settings helpers so validation and upgrades are testable
// without a radio, Wails runtime, localStorage or UI.
export const DEFAULT_SKYCAT_ADDRESS = '127.0.0.1:4537';
export const DEFAULT_RADIO_MODEL = 'IC-9700';
export const DEFAULT_WIFI_HOST = '192.168.59.1';
export const DEFAULT_RSBA1_CONTROL_PORT = 50001;
export const DEFAULT_RSBA1_SERIAL_PORT = 50002;

export function normalizeRadioModel(model) {
  return model === 'IC-705' ? 'IC-705' : DEFAULT_RADIO_MODEL;
}

export function transportsForModel(model) {
  return normalizeRadioModel(model) === 'IC-705'
    ? ['usb', 'bluetooth', 'wifi', 'skycat']
    : ['serial', 'skycat'];
}

export function isValidSkyCATAddress(value) {
  const match = /^(localhost|127\.0\.0\.1|\[::1\]):([0-9]{1,5})$/i.exec(value?.trim() || '');
  if (!match) return false;
  const port = Number(match[2]);
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

export function upgradeConnectionConfig(config) {
  if (!config) return config;
  const model = normalizeRadioModel(config.model);
  let upgraded = config;
  const edit = () => {
    if (upgraded === config) upgraded = { ...config };
  };
  if (config.model && config.model !== model) {
    edit();
    upgraded.model = model;
  }
  // IC-705 USB and Bluetooth SPP both use the operating system virtual COM port.
  if (model === 'IC-705' && config.transport === 'serial') {
    edit();
    upgraded.transport = 'usb';
  }
  if (model === 'IC-9700' && config.transport === 'usb') {
    edit();
    upgraded.transport = 'serial';
  }
  if (config.transport === 'skycat') {
    const address = (config.address || '').trim();
    // 4536 was the old hardcoded default and collided with an existing node.exe.
    if (!address || /^(localhost|127\.0\.0\.1|\[::1\]):4536$/i.test(address)) {
      edit();
      upgraded.address = DEFAULT_SKYCAT_ADDRESS;
    }
  }
  return upgraded;
}
