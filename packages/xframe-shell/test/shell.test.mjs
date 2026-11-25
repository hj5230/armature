import assert from 'node:assert/strict';
import test from 'node:test';
import { WorkspaceGuest, WorkspaceHost } from '../src/index.js';

function createChannel() {
  const hostListeners = new Set();
  const guestListeners = new Set();
  const hostWin = {
    addEventListener(_t, fn) { hostListeners.add(fn); },
    removeEventListener(_t, fn) { hostListeners.delete(fn); },
    postMessage(data) {
      for (const fn of hostListeners) fn({ data, origin: 'https://apps.example.com', source: guestWin });
    },
  };
  const guestWin = {
    parent: hostWin,
    addEventListener(_t, fn) { guestListeners.add(fn); },
    removeEventListener(_t, fn) { guestListeners.delete(fn); },
    postMessage(data) {
      for (const fn of guestListeners) fn({ data, origin: 'https://apps.example.com', source: hostWin });
    },
  };
  const attrs = new Map();
  const iframe = {
    src: '',
    contentWindow: guestWin,
    setAttribute(k, v) { attrs.set(k, v); },
    removeAttribute(k) { attrs.delete(k); },
    getAttr(k) { return attrs.get(k); },
  };
  return { hostWin, guestWin, iframe };
}

test('WorkspaceHost and WorkspaceGuest handshake, theme sync, sidebar, and search', async () => {
  const { hostWin, guestWin, iframe } = createChannel();
  const host = new WorkspaceHost({
    apps: [
      { key: 'notes', label: 'Notes', url: '/apps/notes/', allow: 'clipboard-write' },
      { key: 'ops', label: 'Ops', url: '/_ops/' },
    ],
    appearance: 'dark',
    transport: { win: hostWin },
  });

  const themes = [];
  const guest = new WorkspaceGuest({
    transport: { win: guestWin },
    onAppearance: (a) => themes.push(a),
    onSearch: async (q) => [{ id: 'n1', title: `Match: ${q}` }],
  });

  host.attachIframe(iframe);
  assert.equal(iframe.src, '/apps/notes/');
  assert.equal(iframe.getAttr('allow'), 'clipboard-write');

  // Guest signals ready -> host replies with dark context.
  guest.ready({ app: 'notes' });
  assert.deepEqual(themes, ['dark']);

  // Host flips appearance -> guest receives update.
  host.setAppearance('light');
  assert.deepEqual(themes, ['dark', 'light']);

  // Guest pushes sidebar config -> host updates state.
  guest.setSidebar([{ id: 'g1', title: 'Folders', items: [{ id: 'inbox', label: 'Inbox' }] }]);
  assert.equal(host.getState().sidebar.length, 1);

  // Federated search round-trip.
  host.querySearch('invoice');
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(host.getState().searchResults[0]?.title, 'Match: invoice');

  // Switching apps resets sidebar and updates iframe src/allow.
  host.selectApp('ops');
  assert.equal(iframe.src, '/_ops/');
  assert.equal(iframe.getAttr('allow'), undefined);
  assert.equal(host.getState().sidebar.length, 0);

  host.destroy();
  guest.destroy();
});
