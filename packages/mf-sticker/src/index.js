export function parseShortcut(combo) {
  const parts = String(combo)
    .toLowerCase()
    .split('+')
    .map((p) => p.trim())
    .filter(Boolean);
  const out = { meta: false, ctrl: false, alt: false, shift: false, key: '' };
  for (const p of parts) {
    if (p === 'mod' || p === 'meta' || p === 'cmd') out.meta = true;
    else if (p === 'ctrl' || p === 'control') out.ctrl = true;
    else if (p === 'alt' || p === 'opt') out.alt = true;
    else if (p === 'shift') out.shift = true;
    else out.key = p;
  }
  return out;
}

export function formatShortcut(combo, isMac = true) {
  const p = parseShortcut(combo);
  const tokens = [];
  if (p.meta) tokens.push(isMac ? '⌘' : 'Ctrl');
  if (p.ctrl) tokens.push(isMac ? '⌃' : 'Ctrl');
  if (p.alt) tokens.push(isMac ? '⌥' : 'Alt');
  if (p.shift) tokens.push(isMac ? '⇧' : 'Shift');
  if (p.key) tokens.push(p.key.toUpperCase());
  return tokens.join(isMac ? '' : '+');
}

export class ShortcutRegistry {
  constructor() {
    this._entries = [];
  }

  register(combo, handler) {
    const parsed = parseShortcut(combo);
    const entry = { parsed, handler };
    this._entries.push(entry);
    return () => {
      this._entries = this._entries.filter((e) => e !== entry);
    };
  }

  matchEvent(ev) {
    const key = String(ev?.key ?? '').toLowerCase();
    for (const { parsed, handler } of this._entries) {
      if (
        parsed.key === key &&
        parsed.meta === Boolean(ev.metaKey) &&
        parsed.ctrl === Boolean(ev.ctrlKey) &&
        parsed.alt === Boolean(ev.altKey) &&
        parsed.shift === Boolean(ev.shiftKey)
      ) {
        handler();
        return true;
      }
    }
    return false;
  }

  clear() {
    this._entries = [];
  }
}

export const designTokensCSS = `:root {
  --armature-bg: #f8fafc;
  --armature-surface: #ffffff;
  --armature-border: #e2e8f0;
  --armature-text: #0f172a;
  --armature-accent: #0284c7;
}`;
