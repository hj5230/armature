import assert from 'node:assert/strict';
import test from 'node:test';
import { formatShortcut, parseShortcut, ShortcutRegistry } from '../src/index.js';

test('mf-sticker shortcut parser, formatter, and registry', () => {
  const p = parseShortcut('mod+shift+k');
  assert.deepEqual(p, { meta: true, ctrl: false, alt: false, shift: true, key: 'k' });
  assert.equal(formatShortcut('mod+k', true), '⌘K');
  assert.equal(formatShortcut('mod+k', false), 'Ctrl+K');

  const reg = new ShortcutRegistry();
  let fired = 0;
  const off = reg.register('mod+k', () => { fired++; });
  assert.equal(reg.matchEvent({ key: 'k', metaKey: true }), true);
  assert.equal(fired, 1);
  assert.equal(reg.matchEvent({ key: 'k', metaKey: false }), false);
  off();
  assert.equal(reg.matchEvent({ key: 'k', metaKey: true }), false);
});
