import type { FrameTransportOptions } from '../../xframe/src/index.d.ts';

export type Appearance = 'light' | 'dark';

export interface AppDefinition {
  key: string;
  label: string;
  url: string;
  description?: string;
  hasSidebar?: boolean;
  allow?: string;
}

export interface SidebarItem {
  id: string;
  label: string;
  badge?: string;
}

export interface SidebarGroup {
  id: string;
  title?: string;
  items: SidebarItem[];
}

export interface SearchResultItem {
  id: string;
  title: string;
  subtitle?: string;
  actionType?: string;
}

export interface WorkspaceState {
  apps: AppDefinition[];
  activeKey: string;
  appearance: Appearance;
  sidebar: SidebarGroup[];
  activeSidebarId: string | null;
  searchResults: SearchResultItem[];
}

export interface WorkspaceHostOptions {
  apps: AppDefinition[];
  initialKey?: string;
  appearance?: Appearance;
  hostName?: string;
  storageKey?: string;
  transport?: FrameTransportOptions;
}

export declare class WorkspaceHost {
  constructor(options: WorkspaceHostOptions);
  getState(): WorkspaceState;
  getActiveApp(): AppDefinition | undefined;
  subscribe(fn: (state: WorkspaceState) => void): () => void;
  attachIframe(iframe: HTMLIFrameElement): void;
  selectApp(key: string): void;
  setAppearance(appearance: Appearance): void;
  clickSidebarItem(itemId: string): void;
  querySearch(query: string): string;
  destroy(): void;
}

export interface WorkspaceGuestOptions {
  transport?: FrameTransportOptions;
  onAppearance?: (appearance: Appearance) => void;
  onSidebarClick?: (itemId: string) => void;
  onSearch?: (query: string) => Promise<SearchResultItem[]> | SearchResultItem[];
}

export declare class WorkspaceGuest {
  constructor(options?: WorkspaceGuestOptions);
  ready(meta?: Record<string, unknown>): void;
  setSidebar(groups: SidebarGroup[]): void;
  setActiveSidebarItem(itemId: string): void;
  forwardHotkey(chord: { key: string; metaKey?: boolean; ctrlKey?: boolean; shiftKey?: boolean }): void;
  destroy(): void;
}

export declare function defineArmatureShell(tagName?: string): void;
