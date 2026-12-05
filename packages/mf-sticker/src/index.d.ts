export interface ParsedShortcut {
  meta: boolean;
  ctrl: boolean;
  alt: boolean;
  shift: boolean;
  key: string;
}

export declare function parseShortcut(combo: string): ParsedShortcut;
export declare function formatShortcut(combo: string, isMac?: boolean): string;

export declare class ShortcutRegistry {
  register(combo: string, handler: () => void): () => void;
  matchEvent(event: { key: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean; shiftKey?: boolean }): boolean;
  clear(): void;
}

export declare const designTokensCSS: string;
