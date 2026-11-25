import { IframeController, IframeGuest } from '../../xframe/src/index.js';

/**
 * Headless, framework- and UI-agnostic micro-app workspace controller.
 * Bind it to React, Vue, Svelte, Preact, or plain DOM via subscribe() + attachIframe().
 */
export class WorkspaceHost {
  constructor(options) {
    if (!options || !Array.isArray(options.apps) || options.apps.length === 0) {
      throw new Error('WorkspaceHost requires a non-empty apps array');
    }
    this._hostName = options.hostName ?? 'armature-shell';
    this._storageKey = options.storageKey ?? 'armature:active-app';
    this._transportOpts = options.transport ?? {};
    this._subs = new Set();
    this._ctrl = null;
    this._iframe = null;
    this._searchSeq = 0;

    const saved = this._readSavedKey();
    const initial =
      (options.initialKey && options.apps.some((a) => a.key === options.initialKey) && options.initialKey) ||
      (saved && options.apps.some((a) => a.key === saved) && saved) ||
      options.apps[0].key;

    this._state = {
      apps: [...options.apps],
      activeKey: initial,
      appearance: options.appearance ?? 'light',
      sidebar: [],
      activeSidebarId: null,
      searchResults: [],
    };
  }

  getState() {
    return { ...this._state };
  }

  getActiveApp() {
    return this._state.apps.find((a) => a.key === this._state.activeKey) ?? this._state.apps[0];
  }

  subscribe(fn) {
    this._subs.add(fn);
    return () => this._subs.delete(fn);
  }

  attachIframe(iframe) {
    this._detachCtrl();
    this._iframe = iframe;
    const app = this.getActiveApp();
    if (app && iframe) {
      if (iframe.src !== app.url) iframe.src = app.url;
      if (app.allow && typeof iframe.setAttribute === 'function') {
        iframe.setAttribute('allow', app.allow);
      }
    }
    this._ctrl = new IframeController(iframe, this._transportOpts);
    this._ctrl.on('ready', () => {
      this._ctrl?.send('context', {
        host: { name: this._hostName, version: '0.3.0' },
        appearance: this._state.appearance,
        subAppKey: this._state.activeKey,
      });
    });
    this._ctrl.on('sidebar:config', (payload) => {
      this._state = { ...this._state, sidebar: payload?.groups ?? [] };
      this._emit();
    });
    this._ctrl.on('sidebar:active', (payload) => {
      this._state = { ...this._state, activeSidebarId: payload?.itemId ?? null };
      this._emit();
    });
    this._ctrl.on('search:results', (payload) => {
      this._state = { ...this._state, searchResults: payload?.items ?? [] };
      this._emit();
    });
    this._ctrl.on('navigate', (payload) => {
      if (payload?.key) this.selectApp(payload.key);
    });
  }

  selectApp(key) {
    const target = this._state.apps.find((a) => a.key === key);
    if (!target) return;
    this._state = {
      ...this._state,
      activeKey: target.key,
      sidebar: [],
      activeSidebarId: null,
      searchResults: [],
    };
    this._writeSavedKey(target.key);
    if (this._iframe) {
      this._iframe.src = target.url;
      if (typeof this._iframe.setAttribute === 'function') {
        if (target.allow) this._iframe.setAttribute('allow', target.allow);
        else this._iframe.removeAttribute?.('allow');
      }
    }
    this._emit();
  }

  setAppearance(appearance) {
    this._state = { ...this._state, appearance: appearance === 'dark' ? 'dark' : 'light' };
    this._ctrl?.send('set-appearance', { appearance: this._state.appearance });
    this._emit();
  }

  clickSidebarItem(itemId) {
    this._ctrl?.send('sidebar:click', { itemId });
  }

  querySearch(query) {
    const requestId = `q-${++this._searchSeq}`;
    this._ctrl?.send('search:query', { requestId, query });
    return requestId;
  }

  destroy() {
    this._detachCtrl();
    this._subs.clear();
  }

  _detachCtrl() {
    this._ctrl?.destroy();
    this._ctrl = null;
  }

  _emit() {
    const snap = this.getState();
    for (const fn of this._subs) fn(snap);
  }

  _readSavedKey() {
    try {
      return typeof localStorage !== 'undefined' ? localStorage.getItem(this._storageKey) : null;
    } catch {
      return null;
    }
  }

  _writeSavedKey(key) {
    try {
      if (typeof localStorage !== 'undefined') localStorage.setItem(this._storageKey, key);
    } catch {
      // ignore storage errors in private browsing
    }
  }
}

/**
 * Zero-framework guest helper for any embedded micro-app (React, Vue, Svelte, Preact, or vanilla).
 */
export class WorkspaceGuest {
  constructor(options = {}) {
    this._guest = new IframeGuest(options.transport);
    this._guest.on('context', (ctx) => {
      if (ctx?.appearance) options.onAppearance?.(ctx.appearance);
    });
    this._guest.on('set-appearance', (p) => {
      if (p?.appearance) options.onAppearance?.(p.appearance);
    });
    this._guest.on('sidebar:click', (p) => {
      if (p?.itemId) options.onSidebarClick?.(p.itemId);
    });
    this._guest.on('search:query', async (p) => {
      if (!options.onSearch) return;
      const items = await options.onSearch(p?.query ?? '');
      this._guest.send('search:results', { requestId: p?.requestId ?? '', items: items ?? [] });
    });
  }

  ready(meta = {}) {
    this._guest.send('ready', meta);
  }

  setSidebar(groups) {
    this._guest.send('sidebar:config', { groups });
  }

  setActiveSidebarItem(itemId) {
    this._guest.send('sidebar:active', { itemId });
  }

  forwardHotkey(chord) {
    this._guest.send('hotkey', chord);
  }

  destroy() {
    this._guest.destroy();
  }
}

/**
 * Optional zero-dependency Shadow DOM Web Component (<armature-shell>) wrapping WorkspaceHost.
 */
export function defineArmatureShell(tagName = 'armature-shell') {
  if (typeof customElements === 'undefined' || customElements.get(tagName)) return;

  class ArmatureShellElement extends HTMLElement {
    constructor() {
      super();
      this._host = null;
      this.attachShadow({ mode: 'open' });
    }

    set apps(list) {
      this._mount(list);
    }

    connectedCallback() {
      const attr = this.getAttribute('apps');
      if (attr && !this._host) {
        try {
          this._mount(JSON.parse(attr));
        } catch {
          // ignore invalid JSON attribute
        }
      }
    }

    disconnectedCallback() {
      this._host?.destroy();
    }

    _mount(apps) {
      this._host?.destroy();
      this._host = new WorkspaceHost({ apps, appearance: 'light' });
      this.shadowRoot.innerHTML = `
        <style>
          :host { display: flex; flex-direction: column; height: 100vh; font-family: system-ui, sans-serif; }
          header { display: flex; align-items: center; gap: 8px; padding: 8px 14px; border-bottom: 1px solid #e2e8f0; background: #fff; }
          button { padding: 5px 10px; border-radius: 6px; border: 1px solid #cbd5e1; background: #f8fafc; cursor: pointer; font-size: 13px; }
          button.active { background: #0284c7; color: #fff; border-color: #0284c7; }
          .spacer { flex: 1; }
          iframe { flex: 1; width: 100%; border: 0; }
        </style>
        <header id="bar"></header>
        <iframe id="frame"></iframe>`;

      const bar = this.shadowRoot.getElementById('bar');
      const frame = this.shadowRoot.getElementById('frame');

      const renderBar = (st) => {
        bar.innerHTML = '';
        for (const a of st.apps) {
          const btn = document.createElement('button');
          btn.textContent = a.label;
          if (a.key === st.activeKey) btn.className = 'active';
          btn.onclick = () => this._host.selectApp(a.key);
          bar.appendChild(btn);
        }
        const sp = document.createElement('span');
        sp.className = 'spacer';
        bar.appendChild(sp);
        const themeBtn = document.createElement('button');
        themeBtn.textContent = st.appearance === 'dark' ? 'Light' : 'Dark';
        themeBtn.onclick = () => this._host.setAppearance(st.appearance === 'dark' ? 'light' : 'dark');
        bar.appendChild(themeBtn);
      };

      this._host.subscribe(renderBar);
      this._host.attachIframe(frame);
      renderBar(this._host.getState());
    }
  }

  customElements.define(tagName, ArmatureShellElement);
}
