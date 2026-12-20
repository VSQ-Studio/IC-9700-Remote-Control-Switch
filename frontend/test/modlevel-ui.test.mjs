import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const html = await readFile(new URL('../src/modlevel.html', import.meta.url), 'utf8');
const js = await readFile(new URL('../src/modlevel.js', import.meta.url), 'utf8');

test('MOD Level window renders rows from the selected model state', () => {
  assert.match(js, /const items = state\?\.levels \|\| \[\]/);
  assert.match(js, /slider\.disabled = !connected \|\| !item\.known \|\| controlInFlight/);
  assert.match(js, /if \(!currentState\?\.connected \|\| controlInFlight\) return/);
  assert.match(html, /id="modLevelControls" class="modlevel-controls"/);
});

test('backend model profiles define the correct MOD Level inputs', async () => {
  const profile = await readFile(new URL('../../internal/civ/mod_level.go', import.meta.url), 'utf8');
  assert.match(profile, /if c\.Model\(\) == ModelIC705 \{\s*return \[\]ModLevelInput\{ModLevelUSB, ModLevelWLAN\}/s);
  assert.match(profile, /return \[\]ModLevelInput\{ModLevelACC, ModLevelUSB, ModLevelLAN\}/);
});
