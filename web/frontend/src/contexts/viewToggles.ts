import { createContext, useContext } from 'react';

/**
 * The layout panes the user can collapse.
 *
 * Context and hook live in this plain .ts module — separate from the provider
 * component — so the provider file exports only components and stays
 * fast-refresh friendly.
 */
export type ViewToggleKey = 'sidebar' | 'chatList' | 'chat' | 'chatPanel';

interface ViewTogglesValue {
  /** true = visible. */
  sidebar: boolean;
  chatList: boolean;
  chat: boolean;
  chatPanel: boolean;
  toggle: (key: ViewToggleKey) => void;
  set: (key: ViewToggleKey, visible: boolean) => void;
}

export const STORAGE_KEYS: Record<ViewToggleKey, string> = {
  sidebar: 'openpaw_show_sidebar',
  chatList: 'openpaw_show_chat_list',
  chat: 'openpaw_show_chat',
  chatPanel: 'openpaw_show_chat_panel',
};

export const ViewTogglesContext = createContext<ViewTogglesValue | null>(null);

export function useViewToggles(): ViewTogglesValue {
  const ctx = useContext(ViewTogglesContext);
  if (!ctx) throw new Error('useViewToggles must be used inside ViewTogglesProvider');
  return ctx;
}
