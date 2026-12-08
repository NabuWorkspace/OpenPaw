import { useState, useEffect, useRef, useCallback } from "react";
import { NavLink } from "react-router";
import {
  Check,
  Plus,
  ImagePlus,
  Settings2,
  Trash2,
} from "lucide-react";
import type { WSMessage } from "../lib/api";
import { workspaces, notificationsApi } from "../lib/api-helpers";
import { useWebSocket } from "../lib/useWebSocket";
import type { Workspace } from "../lib/types";
import { startWindowDrag } from "../lib/tauri";
import { Button } from "./Button";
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

function WorkspaceSwitcher() {
  const [open, setOpen] = useState(false);
  const [list, setList] = useState<Workspace[]>([]);
  const [active, setActive] = useState<Workspace | null>(null);
  const [creating, setCreating] = useState(false);
  const [newName, setNewName] = useState("");
  const [uploading, setUploading] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState("");
  const ref = useRef<HTMLDivElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const load = async () => {
    try {
      const [all, act] = await Promise.all([
        workspaces.list(),
        workspaces.getActive(),
      ]);
      setList(Array.isArray(all) ? all : []);
      setActive(act ?? null);
    } catch {
      /* ignore — leave the switcher in its default state */
    }
  };

  useEffect(() => {
    load();
  }, []);

  useEffect(() => {
    function onClick(e: MouseEvent) {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    }
    document.addEventListener("mousedown", onClick);
    return () => document.removeEventListener("mousedown", onClick);
  }, []);

  // Workspace-scoped data everywhere, so a switch reloads the app.
  const switchTo = async (id: string) => {
    setOpen(false);
    if (active && id === active.id) return;
    try {
      await workspaces.setActive(id);
      window.location.reload();
    } catch {
      /* ignore */
    }
  };

  const submitCreate = async () => {
    const name = newName.trim();
    if (!name) return;
    try {
      const ws = await workspaces.create(name);
      await workspaces.setActive(ws.id);
      window.location.reload();
    } catch {
      /* ignore */
    }
  };

  const startEdit = (ws: Workspace) => {
    setEditingId(ws.id);
    setEditName(ws.name);
  };

  const saveEdit = async (id: string) => {
    const name = editName.trim();
    if (!name) return;
    try {
      await workspaces.rename(id, name);
      setEditingId(null);
      await load();
    } catch {
      /* ignore */
    }
  };

  const deleteWorkspace = async (ws: Workspace) => {
    if (!window.confirm(`Delete workspace "${ws.name}"? Its chats, context and tasks move to Default.`)) return;
    try {
      await workspaces.remove(ws.id);
      // If the active workspace was deleted the server switched to Default — reload to re-scope.
      if (active?.id === ws.id) {
        window.location.reload();
        return;
      }
      setEditingId(null);
      await load();
    } catch {
      /* ignore */
    }
  };

  const uploadImage = async (file: File) => {
    if (!active) return;
    setUploading(true);
    try {
      const { image_url } = await workspaces.uploadImage(file);
      await workspaces.setImage(active.id, image_url);
      await load();
    } catch {
      /* ignore */
    } finally {
      setUploading(false);
    }
  };

  const activeName = active?.name ?? "Workspace";

  const badge = (ws: Workspace | null, size: string) =>
    ws?.image_url ? (
      <img
        src={ws.image_url}
        alt=""
        className={`flex-shrink-0 ${size} rounded-md object-cover`}
      />
    ) : (
      <span
        className={`flex-shrink-0 ${size} rounded-md bg-accent-primary/15 text-accent-text text-xs font-bold flex items-center justify-center`}
      >
        {(ws?.name ?? activeName).charAt(0).toUpperCase() || "W"}
      </span>
    );

  return (
    <div ref={ref} className="relative">
      <button
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-haspopup="menu"
        aria-label={`Workspace: ${activeName}`}
        title={activeName}
        className="block rounded-xl ring-1 ring-border-1 hover:ring-accent-primary/60 transition-shadow cursor-pointer"
      >
        {badge(active, "w-11 h-11 !rounded-xl !text-base")}
      </button>

      {open && (
        <div
          className="absolute z-50 left-full top-0 ml-3 w-64 rounded-xl border border-border-0 bg-surface-1 shadow-xl py-1"
          role="menu"
        >
          <p className="px-3 py-1 text-xs font-semibold text-text-2">
            Workspaces
          </p>
          <div className="max-h-[400px] overflow-y-auto">
            {list.length === 0 ? (
              <p className="px-3 py-1.5 text-xs text-text-3">No workspaces</p>
            ) : (
              list.map((ws) => (
                <div key={ws.id}>
                  <div className="group w-full flex items-center gap-2 pl-3 pr-1.5 py-1.5 text-sm text-text-1 hover:bg-surface-2 transition-colors">
                    <button
                      role="menuitem"
                      onClick={() => switchTo(ws.id)}
                      className="flex-1 min-w-0 flex items-center gap-2 cursor-pointer"
                    >
                      {badge(ws, "w-5 h-5")}
                      <span className="flex-1 min-w-0 text-left truncate">{ws.name}</span>
                    </button>
                    {active?.id === ws.id && (
                      <Check className="w-3.5 h-3.5 text-accent-text flex-shrink-0" aria-hidden="true" />
                    )}
                    <button
                      onClick={(e) => { e.stopPropagation(); if (editingId === ws.id) { setEditingId(null); } else { startEdit(ws); } }}
                      title="Rename or delete workspace"
                      aria-label={`Edit ${ws.name}`}
                      className={`p-1 rounded-md flex-shrink-0 transition-colors cursor-pointer ${editingId === ws.id ? "text-accent-text bg-surface-3" : "text-text-3 opacity-0 group-hover:opacity-100 hover:text-text-1 hover:bg-surface-3"}`}
                    >
                      <Settings2 className="w-3.5 h-3.5" aria-hidden="true" />
                    </button>
                  </div>
                  {editingId === ws.id && (
                    <div className="px-2 py-1.5 space-y-1.5 bg-surface-2/50">
                      <input
                        autoFocus
                        value={editName}
                        onChange={(e) => setEditName(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") saveEdit(ws.id);
                          if (e.key === "Escape") setEditingId(null);
                        }}
                        className="w-full rounded-md border border-border-1 bg-surface-0 text-text-1 px-2.5 py-1.5 text-sm focus:border-accent-primary focus:ring-1 focus:ring-accent-primary outline-none"
                      />
                      <div className="flex gap-1.5">
                        <Button onClick={() => saveEdit(ws.id)} disabled={!editName.trim()} size="sm" className="flex-1">
                          Save
                        </Button>
                        <Button variant="secondary" size="sm" onClick={() => setEditingId(null)}>
                          Cancel
                        </Button>
                        {!ws.is_default && (
                          <Button
                            variant="secondary"
                            size="sm"
                            onClick={() => deleteWorkspace(ws)}
                            className="!text-danger hover:!bg-danger/10"
                            aria-label="Delete workspace"
                          >
                            <Trash2 className="w-4 h-4" />
                          </Button>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
          {active && (
            <>
              <div className="my-1 border-t border-border-0" />
              <input
                ref={fileRef}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) uploadImage(f);
                  e.target.value = "";
                }}
              />
              <div className="flex items-center px-1">
                <button
                  role="menuitem"
                  disabled={uploading}
                  onClick={() => fileRef.current?.click()}
                  className="flex-1 flex items-center gap-2 px-2 py-1.5 rounded-md text-sm text-text-2 hover:bg-surface-2 hover:text-text-1 transition-colors cursor-pointer disabled:opacity-50"
                >
                  <ImagePlus className="w-4 h-4 flex-shrink-0" aria-hidden="true" />
                  <span className="flex-1 text-left">
                    {uploading ? "Uploading…" : active.image_url ? "Change image" : "Add image"}
                  </span>
                </button>
              </div>
            </>
          )}
          <div className="my-1 border-t border-border-0" />
          <div className="px-2 py-1">
            {creating ? (
              <div className="space-y-1.5">
                <input
                  autoFocus
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") submitCreate();
                    if (e.key === "Escape") { setCreating(false); setNewName(""); }
                  }}
                  placeholder="Workspace name"
                  className="w-full rounded-md border border-border-1 bg-surface-0 text-text-1 px-2.5 py-1.5 text-sm placeholder:text-text-3/60 focus:border-accent-primary focus:ring-1 focus:ring-accent-primary outline-none"
                />
                <div className="flex gap-1.5">
                  <Button
                    onClick={submitCreate}
                    disabled={!newName.trim()}
                    icon={<Plus className="w-4 h-4" />}
                    size="sm"
                    className="flex-1"
                  >
                    Create
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    onClick={() => { setCreating(false); setNewName(""); }}
                  >
                    Cancel
                  </Button>
                </div>
              </div>
            ) : (
              <Button
                onClick={() => setCreating(true)}
                icon={<Plus className="w-4 h-4" />}
                size="sm"
                className="w-full"
              >
                New workspace
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  );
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
      <WorkspaceSwitcher />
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
