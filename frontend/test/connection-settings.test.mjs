import test from 'node:test';
import assert from 'node:assert/strict';
import {
  DEFAULT_SKYCAT_ADDRESS,
  isValidSkyCATAddress,
  upgradeConnectionConfig,
  normalizeRadioModel,
  transportsForModel,
} from '../src/connection-settings.mjs';

test('accepts real loopback addresses and port 4537', () => {
  assert.equal(DEFAULT_SKYCAT_ADDRESS, '127.0.0.1:4537');
  for (const value of ['127.0.0.1:4537', 'localhost:4537', '[::1]:4537', '127.0.0.1:4536']) {
    assert.equal(isValidSkyCATAddress(value), true, value);
  }
});

test('rejects non-loopback, missing or invalid ports', () => {
  for (const value of ['127x0x0x1:4537', '127\\0\\0\\1:4537', '192.168.1.1:4537',
    '127.0.0.2:4537', '127.0.0.1:0', 'localhost:65536',
    'localhost:-1', 'localhost', '127.0.0.1:4537/path']) {
    assert.equal(isValidSkyCATAddress(value), false, value);
  }
});

test('model selection normalizes unknown models to IC-9700 and exposes model transports', () => {
  assert.equal(normalizeRadioModel('IC-705'), 'IC-705');
  assert.equal(normalizeRadioModel('unknown'), 'IC-9700');
  assert.deepEqual(transportsForModel('IC-705'), ['usb', 'bluetooth', 'wifi', 'skycat']);
  assert.deepEqual(transportsForModel('IC-9700'), ['serial', 'skycat']);
});

test('migrates old connection configuration while preserving model and COM settings', () => {
  const oldSerial = { transport: 'serial', port: 'COM8', baud: 115200 };
  assert.equal(upgradeConnectionConfig(oldSerial), oldSerial);
  const bluetooth = { model: 'IC-705', transport: 'bluetooth', port: 'COM9', baud: 115200 };
  assert.equal(upgradeConnectionConfig(bluetooth), bluetooth);
});

test('preserves IC-705 Wi-Fi connection settings', () => {
  const wifi = {
    model: 'IC-705', transport: 'wifi', wifiHost: '192.168.59.1',
    wifiUsername: 'remote', wifiPassword: 'secret',
    wifiControlPort: 50001, wifiSerialPort: 50002,
  };
  assert.equal(upgradeConnectionConfig(wifi), wifi);
  assert.deepEqual(transportsForModel('IC-705'), ['usb', 'bluetooth', 'wifi', 'skycat']);
});

test('migrates only old SkyCAT default 4536 without overwriting custom port', () => {
  for (const oldAddr of ['127.0.0.1:4536', 'localhost:4536', '[::1]:4536', '']) {
    const old = { transport: 'skycat', address: oldAddr, port: '', baud: 115200 };
    const updated = upgradeConnectionConfig(old);
    assert.deepEqual(updated, { ...old, address: '127.0.0.1:4537' });
    assert.equal(old.address, oldAddr);
  }
  const custom = { transport: 'skycat', address: 'localhost:9999' };
  assert.equal(upgradeConnectionConfig(custom), custom);
  const serial = { transport: 'serial', port: 'COM9', address: '127.0.0.1:4536' };
  assert.equal(upgradeConnectionConfig(serial), serial);
});
