import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { ViewTogglesContext, STORAGE_KEYS, type ViewToggleKey } from './viewToggles';

/**
 * Owns the collapsed/open state for the sidebar, chat list, chat and chat panel.
 *
 * They live here so a single menu in the header can drive all of them, and so
 * the chat panes keep their setting when you navigate away and back.
 */
function loadInitial(key: ViewToggleKey, fallback: boolean): boolean {
  const stored = localStorage.getItem(STORAGE_KEYS[key]);
  if (stored === '1') return true;
  if (stored === '0') return false;
  return fallback;
}

export function ViewTogglesProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<Record<ViewToggleKey, boolean>>(() => ({
    sidebar: loadInitial('sidebar', true),
    chatList: loadInitial('chatList', true),
    chat: loadInitial('chat', true),
    // The right-hand chat panel starts hidden on narrow screens, where it would
    // otherwise cover the conversation.
    chatPanel: loadInitial('chatPanel', window.innerWidth >= 1280),
  }));

  useEffect(() => {
    for (const key of Object.keys(state) as ViewToggleKey[]) {
      localStorage.setItem(STORAGE_KEYS[key], state[key] ? '1' : '0');
    }
  }, [state]);

  const set = useCallback((key: ViewToggleKey, visible: boolean) => {
    setState(s => ({ ...s, [key]: visible }));
  }, []);

  const toggle = useCallback((key: ViewToggleKey) => {
    setState(s => ({ ...s, [key]: !s[key] }));
  }, []);

  const value = useMemo(() => ({ ...state, toggle, set }), [state, toggle, set]);

  return <ViewTogglesContext.Provider value={value}>{children}</ViewTogglesContext.Provider>;
}
