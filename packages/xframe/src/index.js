function isOriginAllowed(origin, allowed) {
  if (!allowed || allowed.length === 0) return true;
  return allowed.includes('*') || allowed.includes(origin);
}

class MessageBus {
  constructor(win, allowedOrigins) {
    this._win = win ?? (typeof window !== 'undefined' ? window : null);
    this._allowed = allowedOrigins ?? [];
    this._listeners = new Map();
    this._handleMessage = (event) => {
      if (!isOriginAllowed(event.origin, this._allowed)) return;
      if (this._sourceFilter && event.source && event.source !== this._sourceFilter) return;
      const data = event.data;
      if (!data || typeof data.type !== 'string') return;
      for (const cb of [...(this._listeners.get(data.type) ?? [])]) {
        cb(data.payload);
      }
      for (const cb of [...(this._listeners.get('*') ?? [])]) {
        cb(data);
      }
    };
    this._win?.addEventListener('message', this._handleMessage);
  }

  on(type, cb) {
    const arr = this._listeners.get(type) ?? [];
    arr.push(cb);
    this._listeners.set(type, arr);
    return () => {
      const cur = this._listeners.get(type) ?? [];
      this._listeners.set(type, cur.filter((h) => h !== cb));
    };
  }

  once(type, cb) {
    const off = this.on(type, (payload) => {
      off();
      cb(payload);
    });
    return off;
  }

  destroy() {
    this._win?.removeEventListener('message', this._handleMessage);
    this._listeners.clear();
  }
}

export class IframeController extends MessageBus {
  constructor(iframe, options = {}) {
    super(options.win, options.allowedOrigins);
    this._iframe = iframe;
    this._targetOrigin = options.targetOrigin ?? '*';
    this._sourceFilter = iframe?.contentWindow ?? null;
  }

  send(type, payload) {
    this._iframe?.contentWindow?.postMessage({ type, payload }, this._targetOrigin);
  }
}

export class IframeGuest extends MessageBus {
  constructor(options = {}) {
    super(options.win, options.allowedOrigins);
    this._targetOrigin = options.targetOrigin ?? '*';
  }

  send(type, payload) {
    this._win?.parent?.postMessage({ type, payload }, this._targetOrigin);
  }
}
