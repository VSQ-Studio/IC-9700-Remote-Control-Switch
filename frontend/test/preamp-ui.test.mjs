import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const html = await readFile(new URL('../src/preamp.html', import.meta.url), 'utf8');
const css = await readFile(new URL('../src/preamp.css', import.meta.url), 'utf8');
const js = await readFile(new URL('../src/preamp.js', import.meta.url), 'utf8');

function sectionById(source, id) {
  const start = source.indexOf(`id="${id}"`);
  assert.notEqual(start, -1, `missing section ${id}`);
  const end = source.indexOf('</section>', start);
  assert.notEqual(end, -1, `unterminated section ${id}`);
  return source.slice(start, end);
}

test('IC-9700 panel exposes two independent binary preamp switches', () => {
  const panel = sectionById(html, 'ic9700Panel');
  assert.match(panel, /id="internalToggle"/);
  assert.match(panel, /id="externalToggle"/);
  assert.doesNotMatch(panel, /P\.AMP1|P\.AMP2/);
  assert.equal((panel.match(/class="preamp-toggle assist-toggle bias-toggle"/g) || []).length, 3);
  for (const band of ['144M', '430M', '1200M']) {
    assert.match(panel, new RegExp(`data-band="${band}"`));
  }
});

test('hidden model panel is not overridden by the responsive display rule', () => {
  assert.match(css, /\.preamp-model-panel\[hidden\]\s*\{\s*display:\s*none\s*!important;/);
  assert.match(html, /id="ic9700Panel" class="preamp-model-panel" hidden/);
  assert.match(html, /id="ic705Panel" class="preamp-model-panel" hidden/);
});

test('preamp switches display the current state and expose toggle semantics', () => {
  assert.match(html, /<span class="assist-state unknown">—<\/span>/);
  assert.match(js, /button\.setAttribute\('aria-pressed', known && enabled \? 'true' : 'false'\)/);
  assert.match(js, /stateBadge\.textContent = state/);
  assert.match(css, /\.preamp-control-list\s*\{[^}]*border:\s*0;[^}]*background:\s*transparent;/s);
});

test('IC-705 panel remains separate from IC-9700 controls while offline', () => {
  const panel705 = sectionById(html, 'ic705Panel');
  assert.match(html, /id="ic9700Panel" class="preamp-model-panel" hidden/);
  assert.match(html, /id="ic705Panel" class="preamp-model-panel" hidden/);
  assert.equal((panel705.match(/class="ic705-choice"/g) || []).length, 3);
  assert.doesNotMatch(panel705, /bias-toggle|144M|430M|1200M/);
  assert.match(js, /button\.disabled = !state\.connected \|\| !known \|\| controlInFlight/);
  assert.match(css, /\.preamp-model-panel\[hidden\]\s*\{\s*display:\s*none !important;/);
});
