import assert from 'node:assert/strict';
import test from 'node:test';
import { IframeController, IframeGuest } from '../src/index.js';

function createMockWindowPair() {
  const hostListeners = new Set();
  const guestListeners = new Set();

  const hostWin = {
    addEventListener(_t, fn) { hostListeners.add(fn); },
    removeEventListener(_t, fn) { hostListeners.delete(fn); },
    postMessage(data, _origin) {
      for (const fn of hostListeners) fn({ data, origin: 'https://app.example.com', source: guestWin });
    },
  };
  const guestWin = {
    parent: hostWin,
    addEventListener(_t, fn) { guestListeners.add(fn); },
    removeEventListener(_t, fn) { guestListeners.delete(fn); },
    postMessage(data, _origin) {
      for (const fn of guestListeners) fn({ data, origin: 'https://shell.example.com', source: hostWin });
    },
  };
  return { hostWin, guestWin, iframe: { contentWindow: guestWin } };
}

test('IframeController and IframeGuest exchange typed messages with origin check', () => {
  const { hostWin, guestWin, iframe } = createMockWindowPair();
  const ctrl = new IframeController(iframe, {
    win: hostWin,
    allowedOrigins: ['https://app.example.com'],
  });
  const guest = new IframeGuest({
    win: guestWin,
    allowedOrigins: ['https://shell.example.com'],
  });

  const received = [];
  ctrl.once('ready', (p) => {
    received.push(['host:ready', p]);
    ctrl.send('set-theme', { theme: 'dark' });
  });
  guest.on('set-theme', (p) => received.push(['guest:theme', p]));

  guest.send('ready', { version: 1 });
  assert.deepEqual(received, [
    ['host:ready', { version: 1 }],
    ['guest:theme', { theme: 'dark' }],
  ]);

  // Blocked origin is silently dropped.
  const strictGuest = new IframeGuest({
    win: guestWin,
    allowedOrigins: ['https://other.example.com'],
  });
  let leaked = false;
  strictGuest.on('set-theme', () => { leaked = true; });
  ctrl.send('set-theme', { theme: 'light' });
  assert.equal(leaked, false);

  ctrl.destroy();
  guest.destroy();
  strictGuest.destroy();
});
