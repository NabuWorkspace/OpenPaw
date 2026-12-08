import { useState, useRef, useEffect } from "react";
import { useAuth } from "../contexts/AuthContext";
import { useNavigate } from "react-router";
import { User, LogOut, Camera } from "lucide-react";

import { useConnectionStatus } from "../hooks/useConnectionStatus";
import { useDesign } from "../contexts/DesignContext";
import { NotificationBell } from "./NotificationBell";
import { useReportsToBuild } from "../hooks/useReportsToBuild";
import { MobileWorkspaceSwitcher } from "./MobileWorkspaceSwitcher";
import { startWindowDrag } from "../lib/tauri";

interface HeaderProps {
  title: string;
  count?: number;
  actions?: React.ReactNode;
  hideTitleOnMobile?: boolean;
}


export function Header({ title, count, actions, hideTitleOnMobile }: HeaderProps) {
  const connected = useConnectionStatus();
  const reportsToBuild = useReportsToBuild();
  const { showMascot } = useDesign();
  const { user, logout, refreshUser } = useAuth();
  const navigate = useNavigate();
  const [menuOpen, setMenuOpen] = useState(false);
  const [uploading, setUploading] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    function handleClick(e: MouseEvent) {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false);
      }
    }
    function handleKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape") setMenuOpen(false);
    }
    document.addEventListener("mousedown", handleClick);
    if (menuOpen) document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClick);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [menuOpen]);

  const handleLogout = () => {
    logout();
    navigate("/login");
  };

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) return;
    setUploading(true);
    try {
      const formData = new FormData();
      formData.append("avatar", file);
      const csrfHeaders: Record<string, string> = {};
      const csrf = (await import("../lib/api")).getCSRFToken();
      if (csrf) csrfHeaders["X-CSRF-Token"] = csrf;
      const res = await fetch("/api/v1/auth/avatar", {
        method: "POST",
        headers: csrfHeaders,
        body: formData,
        credentials: "same-origin",
      });
      if (!res.ok) throw new Error("Upload failed");
      await refreshUser();
      setMenuOpen(false);
    } catch (e) {
      console.warn("avatarUpload failed:", e);
    } finally {
      setUploading(false);
    }
    e.target.value = "";
  };

  const profilePic = user?.avatar_path;

  return (
    // The bar owns the status-bar inset as padding on top of its own height, so
    // it keeps a 3.5rem content row when the app runs full-screen on a notched
    // phone.
    <header
      data-tauri-drag-region
      onMouseDown={startWindowDrag}
      className="relative z-40 h-[calc(3.5rem+env(safe-area-inset-top,0px))] pt-[env(safe-area-inset-top,0px)] md:h-16 md:pt-0 flex items-center justify-between px-3 md:px-6 border-b border-border-0 bg-surface-1/50 backdrop-blur-sm flex-shrink-0"
    >
      <div data-tauri-drag-region className="relative min-w-0 flex-1 mr-2 flex items-center gap-2 md:gap-2.5">
        {/* The sidebar — and with it the workspace switcher — is hidden below
            `md`, so the phone gets its own switcher here, sized to match the
            user avatar at the other end of the bar. */}
        <MobileWorkspaceSwitcher />
        <h1
          data-tauri-drag-region
          className={`text-lg md:text-xl font-bold text-text-0 truncate ${hideTitleOnMobile ? 'hidden md:block' : ''}`}
          title={title}
        >
          {title}
        </h1>
        {count !== undefined && count > 0 && (
          <span
            className="inline-flex items-center justify-center min-w-[22px] h-[22px] px-1.5 rounded-full bg-accent-primary text-white text-xs font-bold leading-none"
            aria-label={`${count} ${title}`}
          >
            {count}
          </span>
        )}
      </div>

      <div className="relative ml-auto flex items-center gap-2 self-stretch flex-shrink-0">
        {showMascot && (
          <img
            src="/cat-toolbar.webp"
            alt=""
            className="h-full w-auto max-w-[120px] object-contain object-right pointer-events-none select-none hidden md:block"
            style={{ position: "relative", bottom: "-3px" }}
          />
        )}
        <div className="flex items-center gap-1.5 md:gap-2">
          {actions}

          {!connected && (
            <span className="hidden sm:inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium bg-red-500/10 text-red-400">
              <span className="w-1.5 h-1.5 rounded-full bg-red-400 animate-pulse" />
              Disconnected
            </span>
          )}

          {!reportsToBuild && <NotificationBell />}

          <div className="relative" ref={menuRef}>
            <button
              onClick={() => setMenuOpen(!menuOpen)}
              aria-label="User menu"
              aria-expanded={menuOpen}
              aria-haspopup="true"
              className="flex items-center gap-2 p-1.5 rounded-lg text-text-2 hover:text-text-1 hover:bg-surface-2/50 transition-colors cursor-pointer"
            >
              <div className="w-8 h-8 rounded-md border border-border-1 overflow-hidden flex items-center justify-center bg-surface-2 flex-shrink-0">
                {profilePic ? (
                  <img
                    src={profilePic}
                    alt="Profile"
                    className="w-8 h-8 rounded-md object-cover"
                  />
                ) : (
                  <User className="w-4 h-4 text-accent-primary" />
                )}
              </div>
              <span className="text-sm font-bold hidden sm:inline text-text-0">
                {user?.username}
              </span>
            </button>
            {menuOpen && (
              <div
                className="absolute right-0 top-full mt-1 w-52 rounded-lg border border-border-0 bg-surface-1 shadow-xl py-1 z-50"
                role="menu"
              >
                <button
                  onClick={() => fileRef.current?.click()}
                  disabled={uploading}
                  role="menuitem"
                  className="w-full flex items-center gap-2 px-4 py-2 text-sm text-text-1 hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-50"
                >
                  <Camera className="w-4 h-4" aria-hidden="true" />
                  {uploading
                    ? "Uploading..."
                    : profilePic
                      ? "Change photo"
                      : "Add photo"}
                </button>
                <button
                  onClick={handleLogout}
                  role="menuitem"
                  className="w-full flex items-center gap-2 px-4 py-2 text-sm text-text-1 hover:bg-surface-2 transition-colors cursor-pointer"
                >
                  <LogOut className="w-4 h-4" aria-hidden="true" />
                  Sign out
                </button>
              </div>
            )}
          </div>
        </div>
      </div>

      <input
        ref={fileRef}
        type="file"
        accept="image/png,image/jpeg,image/webp"
        className="hidden"
        onChange={handleFileChange}
        aria-label="Upload profile photo"
        tabIndex={-1}
      />
    </header>
  );
}
