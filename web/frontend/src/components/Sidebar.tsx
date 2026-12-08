import { useState, useEffect, useCallback } from "react";
import { NavLink } from "react-router";
import type { WSMessage } from "../lib/api";
import { notificationsApi } from "../lib/api-helpers";
import { useWebSocket } from "../lib/useWebSocket";
import { startWindowDrag } from "../lib/tauri";
import { useActiveChats } from "../hooks/useActiveChats";
import { useReportsToBuild } from "../hooks/useReportsToBuild";
import { APP_NAV_ITEMS } from "../lib/app-navigation";

type NavItem = (typeof APP_NAV_ITEMS)[number];

const navItems = APP_NAV_ITEMS.filter(item => item.group !== 'More');
const footerItems = APP_NAV_ITEMS.filter(item => item.group === 'More');

/**
 * Unread count for the Inbox nav item.
 *
 * Deliberately not `useNotifications` — that hook also plays a sound and raises
 * an OS notification on each arrival, so mounting it a second time alongside the
 * header bell would double every alert. This only reads the count.
 */
function useUnreadCount() {
  const [count, setCount] = useState(0);

  const refresh = useCallback(() => {
    notificationsApi
      .unreadCount()
      .then(d => setCount(d.count))
      .catch(() => {});
  }, []);

  useEffect(() => { refresh(); }, [refresh]);

  const onMessage = useCallback(
    (msg: WSMessage) => {
      if (
        msg.type === "notification_created" ||
        msg.type === "notification_read" ||
        msg.type === "notifications_cleared"
      ) {
        refresh();
      }
    },
    [refresh],
  );
  useWebSocket({ onMessage });

  return count;
}

export function Sidebar() {
  const reportsToBuild = useReportsToBuild();
  const unread = useUnreadCount();
  const working = useActiveChats().length > 0;
  const items = navItems.filter(item => !(reportsToBuild && item.to === "/inbox"));

  return (
    <aside
      data-tauri-drag-region
      onMouseDown={startWindowDrag}
      className="hidden md:flex w-[76px] flex-shrink-0 flex-col items-center gap-1 bg-surface-1 border-r border-border-0 relative z-[2] pt-9 pb-3"
    >
      <NavLink to="/chat" aria-label="OpenPaw: team room" title="OpenPaw" className="rounded-xl transition-transform hover:scale-105">
        <img src="/icon.webp" alt="" className="h-11 w-11" draggable={false} />
      </NavLink>
      <nav aria-label="Main" className="mt-3 flex w-full flex-1 flex-col items-center gap-1">
        {items.map(item => (
          <RailLink key={item.to} item={item} badge={item.to === "/inbox" ? unread : 0} working={item.to === "/chat" && working} />
        ))}
      </nav>
      {footerItems.map(item => <RailLink key={item.to} item={item} />)}
    </aside>
  );
}

function RailLink({ item, badge = 0, working = false }: { item: NavItem; badge?: number; working?: boolean }) {
  return (
    <NavLink to={item.to} className="group flex w-full flex-col items-center gap-1 py-1 text-[11px] font-medium" title={item.label}>
      {({ isActive }) => (
        <>
          <span
            className={`relative flex h-9 w-11 items-center justify-center rounded-xl transition-colors ${
              isActive ? "bg-accent-primary text-white shadow-sm" : "text-text-2 group-hover:bg-surface-2 group-hover:text-text-0"
            }`}
          >
            <item.icon className="h-[19px] w-[19px]" aria-hidden="true" />
            {badge > 0 && (
              <span className="absolute -right-1 -top-1 flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-accent-primary px-1 text-[10px] font-bold leading-none text-white ring-2 ring-surface-1">
                {badge > 99 ? "99+" : badge}
              </span>
            )}
            {working && (
              <span className="absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full bg-emerald-400 ring-2 ring-surface-1 motion-safe:animate-pulse">
                <span className="sr-only">The team is working</span>
              </span>
            )}
          </span>
          <span className={isActive ? "text-text-0" : "text-text-2 group-hover:text-text-0"}>{item.label}</span>
        </>
      )}
    </NavLink>
  );
}
