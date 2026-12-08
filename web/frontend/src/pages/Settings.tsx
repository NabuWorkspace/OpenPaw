import { useState, useEffect, useMemo } from "react";
import { useSearchParams } from "react-router";
import { generateTheme } from "../lib/theme";
import {
  User,
  Settings2,
  Bell,
  Paintbrush,
  Info,
  Save,
  Upload,
  RotateCcw,
  SwatchBook,
  Wrench,
  Plus,
  Search,
  Clock,
  FileText,
  AlertTriangle,
  CheckCircle,
  Trash2,
  Skull,
  Loader2,
  Terminal,
  Keyboard,
  Cpu,
} from "lucide-react";
import { Toggle } from "../components/Toggle";
import { Header } from "../components/Header";
import { Button } from "../components/Button";
import { Card } from "../components/Card";
import { Input, Select, Textarea } from "../components/Input";
import { Modal } from "../components/Modal";
import { StatusBadge } from "../components/StatusBadge";
import { EmptyState } from "../components/EmptyState";
import { DataTable } from "../components/DataTable";
import { LoadingSpinner } from "../components/LoadingSpinner";
import { useAuth } from "../contexts/AuthContext";
import { useDesign } from "../contexts/DesignContext";
import { api } from "../lib/api";
import { useToast } from "../components/Toast";
import {
  isNotificationSoundEnabled,
  setNotificationSoundEnabled,
  playNotificationSound,
  getNotificationVolume,
  setNotificationVolume,
} from "../lib/pushNotifications";
import { EngineModels } from "../components/settings/EngineModels";
import { HermesCard } from "../components/settings/HermesCard";
import { ENGINES, engineLabel, engineReady, fetchEngineInfo, type EngineInfo } from "../lib/provider";
import { useHotkeys, type HotkeysValue } from "../contexts/hotkeys";
import { hotkeyLabel, navigationHotkeyLabel, type HotkeyModifier } from "../lib/app-navigation";
import { saveReportsToBuild, useNavItems, useReportsToBuild } from "../hooks/useReportsToBuild";

const TABS = [
  { id: "profile", label: "Profile", icon: User },
  { id: "general", label: "General", icon: Settings2 },
  { id: "engines", label: "Engines", icon: Cpu },
  { id: "design", label: "Design", icon: Paintbrush },
  { id: "keyboard", label: "Keyboard", icon: Keyboard },
  { id: "notifications", label: "Notifications", icon: Bell },
  { id: "danger", label: "Danger", icon: Skull },
] as const;

type TabId = (typeof TABS)[number]["id"];

function ProfileTab() {
  const { user, refreshUser } = useAuth();
  const { toast } = useToast();
  const [username, setUsername] = useState(user?.username || "");
  const [savingUsername, setSavingUsername] = useState(false);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);

  useEffect(() => {
    if (user?.username) setUsername(user.username);
  }, [user?.username]);

  const usernameChanged =
    username.trim() !== "" && username.trim() !== user?.username;

  const saveUsername = async () => {
    if (!usernameChanged) return;
    setSavingUsername(true);
    try {
      await api.put("/auth/profile", { username: username.trim() });
      await refreshUser();
      toast("success", "Username updated");
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to update username",
      );
    } finally {
      setSavingUsername(false);
    }
  };

  const changePassword = async () => {
    if (newPassword !== confirmPassword) {
      toast("error", "Passwords do not match");
      return;
    }
    if (newPassword.length < 8) {
      toast("error", "Password must be at least 8 characters");
      return;
    }
    setSaving(true);
    try {
      await api.post("/auth/change-password", {
        current_password: currentPassword,
        new_password: newPassword,
      });
      toast("success", "Password changed successfully");
      setCurrentPassword("");
      setNewPassword("");
      setConfirmPassword("");
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to change password",
      );
    } finally {
      setSaving(false);
    }
  };

  const handleAvatarUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) {
      toast("error", "Please upload a PNG, JPEG, or WebP image");
      return;
    }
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
      toast("success", "Profile photo updated");
    } catch (e) {
      console.warn("uploadProfilePhoto failed:", e);
      toast("error", "Failed to upload photo");
    } finally {
      setUploading(false);
    }
    e.target.value = "";
  };

  return (
    <div className="space-y-6">
      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-4">Account</h3>
        <div className="flex items-center gap-4 mb-6">
          <div className="relative group">
            <div className="w-16 h-16 rounded-full border border-border-1 overflow-hidden flex items-center justify-center bg-surface-2 flex-shrink-0">
              {user?.avatar_path ? (
                <img
                  src={user.avatar_path}
                  alt="Profile"
                  className="w-16 h-16 rounded-full object-cover"
                />
              ) : (
                <User className="w-8 h-8 text-accent-primary" />
              )}
            </div>
            <label className="absolute inset-0 rounded-full bg-black/50 opacity-0 group-hover:opacity-100 transition-opacity flex items-center justify-center cursor-pointer">
              {uploading ? (
                <div className="w-5 h-5 border-2 border-white border-t-transparent rounded-full animate-spin" />
              ) : (
                <Upload className="w-5 h-5 text-white" />
              )}
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp"
                onChange={handleAvatarUpload}
                className="hidden"
                aria-label="Upload profile photo"
                tabIndex={-1}
              />
            </label>
          </div>
          <div>
            <p className="text-lg font-semibold text-text-0">
              {user?.username}
            </p>
            <p className="text-sm text-text-3">Administrator</p>
          </div>
        </div>

        <div className="space-y-3 max-w-sm">
          <Input
            label="Username"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="Min 3 characters"
          />
          <Button
            onClick={saveUsername}
            loading={savingUsername}
            disabled={!usernameChanged}
            icon={<Save className="w-4 h-4" />}
          >
            Update username
          </Button>
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-4">
          Change password
        </h3>
        <div className="space-y-3 max-w-sm">
          <Input
            label="Current password"
            type="password"
            value={currentPassword}
            onChange={(e) => setCurrentPassword(e.target.value)}
            autoComplete="current-password"
          />
          <Input
            label="New password"
            type="password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            placeholder="Min 8 characters"
            autoComplete="new-password"
          />
          <Input
            label="Confirm new password"
            type="password"
            value={confirmPassword}
            onChange={(e) => setConfirmPassword(e.target.value)}
            autoComplete="new-password"
          />
          <Button
            onClick={changePassword}
            loading={saving}
            disabled={!currentPassword || !newPassword || !confirmPassword}
            icon={<Save className="w-4 h-4" />}
          >
            Update password
          </Button>
        </div>
      </Card>
    </div>
  );
}

function GeneralTab() {
  const { toast } = useToast();
  const [bindAddress, setBindAddress] = useState("127.0.0.1");
  const [port, setPort] = useState("41295");
  const [dataDir, setDataDir] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    api
      .get<{ bind_address: string; port: number; data_dir: string }>(
        "/settings/general",
      )
      .then((data) => {
        setBindAddress(data.bind_address || "127.0.0.1");
        setPort(String(data.port || 41295));
        setDataDir(data.data_dir || "");
      })
      .catch(() => {});
  }, []);

  const save = async () => {
    setSaving(true);
    try {
      await api.put("/settings/general", {
        bind_address: bindAddress,
        port: parseInt(port, 10),
      });
      toast("success", "Settings saved");
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to save settings",
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card>
      <h3 className="text-sm font-semibold text-text-0">Server</h3>
      <p className="text-xs text-text-2 mt-1 mb-4">Where OpenPaw listens. Restart OpenPaw after changing these.</p>
      <div className="space-y-4 max-w-sm">
        <Input
          label="Bind address"
          value={bindAddress}
          onChange={(e) => setBindAddress(e.target.value)}
        />
        <Input
          label="Port"
          type="number"
          value={port}
          onChange={(e) => setPort(e.target.value)}
        />
        {dataDir && (
          <div className="space-y-1.5">
            <p className="block text-sm font-medium text-text-1">Data folder</p>
            <p className="text-sm text-text-2 font-mono bg-surface-2 px-3.5 py-2.5 rounded-lg break-all">
              {dataDir}
            </p>
          </div>
        )}
        <Button
          onClick={save}
          loading={saving}
          icon={<Save className="w-4 h-4" />}
        >
          Save changes
        </Button>
      </div>
    </Card>
  );
}

function KeyboardTabForm({ hotkeys }: { hotkeys: HotkeysValue }) {
  const { toast } = useToast();
  const [enabled, setEnabled] = useState(hotkeys.enabled);
  const [showBadges, setShowBadges] = useState(hotkeys.showBadges);
  const [modifier, setModifier] = useState<HotkeyModifier>(hotkeys.modifier);
  const [bindings, setBindings] = useState<Record<string, string>>(hotkeys.bindings);
  const navItems = useNavItems();
  const [saving, setSaving] = useState(false);

  const duplicates = useMemo(() => {
    const counts = new Map<string, number>();
    Object.values(bindings).forEach(value => {
      const key = value.toLowerCase();
      if (key) counts.set(key, (counts.get(key) || 0) + 1);
    });
    return new Set([...counts].filter(([, count]) => count > 1).map(([key]) => key));
  }, [bindings]);

  const save = async () => {
    if (duplicates.size > 0) {
      toast("error", "Each shortcut needs a unique key");
      return;
    }
    setSaving(true);
    try {
      await hotkeys.update({ enabled, showBadges, modifier, bindings });
      toast("success", "Keyboard shortcuts saved");
    } catch (error) {
      toast("error", error instanceof Error ? error.message : "Failed to save shortcuts");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6">
      <Card>
        <div className="flex items-start justify-between gap-4">
          <div>
            <h3 className="text-sm font-semibold text-text-1">App shortcuts</h3>
            <p className="mt-1 text-xs leading-relaxed text-text-3">
              Open screens from anywhere. The command palette is always {hotkeyLabel(modifier, "P")}.
            </p>
          </div>
          <Toggle enabled={enabled} onChange={setEnabled} label="Enable app shortcuts" />
        </div>

        <div className="mt-5 grid gap-4 sm:grid-cols-2">
          <Select
            label="Super key"
            value={modifier}
            onChange={event => setModifier(event.target.value as HotkeyModifier)}
            options={[
              { value: "ctrl", label: "Control (Ctrl)" },
              { value: "meta", label: "Command / Windows (⌘)" },
              { value: "alt", label: "Alt / Option" },
            ]}
          />
          <div className="flex items-end">
            <div className="flex w-full items-center justify-between rounded-lg border border-border-1 bg-surface-2 px-3 py-2">
              <div>
                <p className="text-sm font-medium text-text-1">Sidebar badges</p>
                <p className="text-xs text-text-3">Show the shortcut beside each nav item</p>
              </div>
              <Toggle enabled={showBadges} onChange={setShowBadges} label="Show shortcut badges" />
            </div>
          </div>
        </div>
      </Card>

      <Card>
        <div className="mb-4">
          <h3 className="text-sm font-semibold text-text-1">Navigation keys</h3>
          <p className="mt-1 text-xs text-text-3">
            Use one letter, number, or punctuation key. {hotkeyLabel(modifier, "P")} and {hotkeyLabel(modifier, "N")} are reserved for the palette and messaging the team. Letter navigation uses Shift so editing shortcuts keep working.
          </p>
        </div>
        <div className="divide-y divide-border-0 overflow-hidden rounded-xl border border-border-0">
          {navItems.map(item => {
            const value = bindings[item.id] || "";
            const duplicate = duplicates.has(value.toLowerCase());
            return (
              <div key={item.id} className="flex items-center gap-3 bg-surface-1 px-3 py-2.5">
                <span className="flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg bg-surface-2 text-text-2">
                  <item.icon className="h-4 w-4" aria-hidden="true" />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium text-text-1">{item.label}</span>
                  <span className="block truncate text-xs text-text-3">{item.group}</span>
                </span>
                <span className="hidden text-[11px] text-text-3 sm:block">{value && navigationHotkeyLabel(modifier, value)}</span>
                <input
                  aria-label={`${item.label} shortcut key`}
                  value={value}
                  maxLength={1}
                  disabled={!enabled}
                  onChange={event => {
                    const next = event.target.value.slice(-1).toLowerCase();
                    if (next === "p" || next === "n" || /\s/.test(next)) return;
                    setBindings(current => ({ ...current, [item.id]: next }));
                  }}
                  className={`h-8 w-11 rounded-lg border bg-surface-2 text-center font-mono text-sm uppercase text-text-0 outline-none focus:border-accent-primary focus:ring-1 focus:ring-accent-primary ${
                    duplicate ? "border-red-500" : "border-border-1"
                  }`}
                />
              </div>
            );
          })}
        </div>
      </Card>

      <Button onClick={save} loading={saving} icon={<Save className="w-4 h-4" />}>
        Save shortcuts
      </Button>
    </div>
  );
}

function KeyboardTab() {
  const hotkeys = useHotkeys();
  const settingsKey = [
    hotkeys.enabled,
    hotkeys.modifier,
    hotkeys.showBadges,
    JSON.stringify(hotkeys.bindings),
  ].join(":");
  return <KeyboardTabForm key={settingsKey} hotkeys={hotkeys} />;
}

/** Where agent reports land: OpenPaw's Inbox, or Build's when the user lives there. */
function ReportsDestinationCard() {
  const { toast } = useToast();
  const toBuild = useReportsToBuild();
  const [saving, setSaving] = useState(false);

  const change = async (next: boolean) => {
    setSaving(true);
    try {
      const sent = await saveReportsToBuild(next);
      toast(
        "success",
        next
          ? sent > 0
            ? `Reports now go to Build. Sent ${sent} unread across.`
            : "Reports now go to Build"
          : "Reports now stay in OpenPaw's Inbox",
      );
    } catch (err) {
      toast("error", err instanceof Error ? err.message : "Couldn't change where reports go");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card>
      <h3 className="text-sm font-semibold text-text-1 mb-4">Reports</h3>
      <div className="flex items-center justify-between gap-4 p-4 rounded-lg bg-surface-2">
        <div>
          <p className="text-sm font-medium text-text-1">Send reports to Build</p>
          <p className="text-xs text-text-3">
            Agent reports show up in Build&apos;s inbox, and OpenPaw&apos;s Inbox is hidden
          </p>
        </div>
        <Toggle
          enabled={toBuild}
          onChange={change}
          disabled={saving}
          label="Send reports to Build"
        />
      </div>
    </Card>
  );
}

function NotificationsTab() {
  const { toast } = useToast();
  const [soundEnabled, setSoundEnabled] = useState(isNotificationSoundEnabled);
  const [volume, setVolume] = useState(getNotificationVolume);

  const toggleSound = (enabled: boolean) => {
    setSoundEnabled(enabled);
    setNotificationSoundEnabled(enabled);
    if (enabled) {
      playNotificationSound();
    }
    toast(
      "success",
      enabled ? "Notification sound enabled" : "Notification sound disabled",
    );
  };

  const handleVolumeChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const val = parseFloat(e.target.value);
    setVolume(val);
    setNotificationVolume(val);
  };

  return (
    <div className="space-y-6">
      <ReportsDestinationCard />

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-4">Sound</h3>
        <div className="flex items-center justify-between p-4 rounded-lg bg-surface-2">
          <div>
            <p className="text-sm font-medium text-text-1">
              Notification sound
            </p>
            <p className="text-xs text-text-3">
              Play a sound when a new notification arrives
            </p>
          </div>
          <Toggle
            enabled={soundEnabled}
            onChange={toggleSound}
            label="Notification sound"
          />
        </div>
        {soundEnabled && (
          <div className="mt-4 p-4 rounded-lg bg-surface-2">
            <div className="flex items-center justify-between mb-2">
              <p className="text-sm font-medium text-text-1">Volume</p>
              <span className="text-xs text-text-3 font-mono">
                {Math.round(volume * 100)}%
              </span>
            </div>
            <input
              type="range"
              min="0"
              max="1"
              step="0.05"
              value={volume}
              onChange={handleVolumeChange}
              onMouseUp={playNotificationSound}
              onTouchEnd={playNotificationSound}
              className="w-full h-1.5 rounded-full appearance-none cursor-pointer bg-surface-3 accent-accent-primary"
            />
          </div>
        )}
        <button
          onClick={playNotificationSound}
          className="mt-3 text-xs text-accent-primary hover:text-accent-hover transition-colors cursor-pointer"
        >
          Preview sound
        </button>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-4">
          Browser notifications
        </h3>
        <div className="flex items-center justify-between p-4 rounded-lg bg-surface-2">
          <div>
            <p className="text-sm font-medium text-text-1">
              Push notifications
            </p>
            <p className="text-xs text-text-3">
              {typeof Notification !== "undefined"
                ? Notification.permission === "granted"
                  ? "Browser notifications are enabled"
                  : Notification.permission === "denied"
                    ? "Notifications blocked — enable in browser settings"
                    : "Click to enable browser notifications"
                : "Not supported in this browser"}
            </p>
          </div>
          {typeof Notification !== "undefined" &&
            Notification.permission === "default" && (
              <Button
                size="sm"
                variant="secondary"
                onClick={async () => {
                  const granted = await Notification.requestPermission();
                  toast(
                    granted === "granted" ? "success" : "error",
                    granted === "granted"
                      ? "Browser notifications enabled"
                      : "Browser notifications denied",
                  );
                }}
              >
                Enable
              </Button>
            )}
          {typeof Notification !== "undefined" &&
            Notification.permission === "granted" && (
              <CheckCircle className="w-5 h-5 text-green-400 flex-shrink-0" />
            )}
        </div>
      </Card>
    </div>
  );
}

function DefaultEngineCard() {
  const { toast } = useToast();
  const [info, setInfo] = useState<EngineInfo | null>(null);
  const [switching, setSwitching] = useState<string | null>(null);

  useEffect(() => {
    fetchEngineInfo().then(setInfo).catch(() => {});
  }, []);

  const select = async (id: string) => {
    if (!info || id === info.active) return;
    setSwitching(id);
    try {
      await api.put("/settings/llm-provider", { provider: id });
      setInfo(await fetchEngineInfo());
      toast("success", `Default engine is now ${engineLabel(id)}`);
    } catch (err) {
      toast("error", err instanceof Error ? err.message : "Failed to switch engine");
    } finally {
      setSwitching(null);
    }
  };

  return (
    <Card>
      <h3 className="text-sm font-semibold text-text-1 mb-1">Default engine</h3>
      <p className="text-xs text-text-3 mb-4">
        The local CLI that agents run on unless they pin their own. Uses your
        existing subscription; nothing is billed per token here.
      </p>
      <div className="grid gap-3 sm:grid-cols-3">
        {ENGINES.map((id) => {
          const ready = engineReady(info?.providers?.[id]);
          const isActive = info?.active === id;
          const disabled = !ready || switching !== null;
          return (
            <button
              key={id}
              onClick={() => select(id)}
              disabled={disabled || isActive}
              aria-pressed={isActive}
              className={`text-left p-3 rounded-lg border transition-colors ${
                isActive
                  ? "border-accent-primary bg-accent-muted"
                  : disabled
                    ? "border-border-1 bg-surface-2 opacity-50 cursor-not-allowed"
                    : "border-border-1 bg-surface-2 hover:border-border-0 cursor-pointer"
              }`}
            >
              <div className="flex items-center gap-2 mb-1.5">
                <Terminal className={`w-4 h-4 ${isActive ? "text-accent-text" : "text-text-2"}`} />
                <span className={`text-sm font-medium ${isActive ? "text-accent-text" : "text-text-1"}`}>
                  {engineLabel(id)}
                </span>
                {switching === id && <Loader2 className="w-3.5 h-3.5 animate-spin text-text-3" />}
              </div>
              <span
                className={`inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-medium ${
                  ready ? "bg-green-500/10 text-green-400" : "bg-amber-500/10 text-amber-400"
                }`}
              >
                {ready ? "Ready" : "Not installed or signed out"}
              </span>
            </button>
          );
        })}
      </div>
    </Card>
  );
}

function EnginesTab() {
  const { toast } = useToast();
  const [maxTurns, setMaxTurns] = useState(300);
  const [agentTimeoutMin, setAgentTimeoutMin] = useState(60);
  const [autoCompactEnabled, setAutoCompactEnabled] = useState(true);
  const [autoCompactThreshold, setAutoCompactThreshold] = useState(85);
  const [contextLimitOverride, setContextLimitOverride] = useState(0);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    api
      .get<{
        max_turns: number;
        agent_timeout_min: number;
        auto_compact_enabled: boolean;
        auto_compact_threshold: number;
        context_limit_override: number;
      }>("/settings/models")
      .then((data) => {
        if (data.max_turns > 0) setMaxTurns(data.max_turns);
        if (data.agent_timeout_min > 0)
          setAgentTimeoutMin(data.agent_timeout_min);
        setAutoCompactEnabled(data.auto_compact_enabled !== false);
        if (data.auto_compact_threshold > 0)
          setAutoCompactThreshold(data.auto_compact_threshold);
        if (data.context_limit_override >= 0)
          setContextLimitOverride(data.context_limit_override);
      })
      .catch(() => {});
  }, []);

  const save = async () => {
    setSaving(true);
    try {
      // Models are omitted deliberately: they are saved per engine by
      // EngineModels, and sending them here would write the active engine's
      // pair over whichever engine the user was just editing.
      await api.put("/settings/models", {
        max_turns: maxTurns,
        agent_timeout_min: agentTimeoutMin,
        auto_compact_enabled: autoCompactEnabled,
        auto_compact_threshold: autoCompactThreshold,
        context_limit_override: contextLimitOverride,
      });
      toast("success", "Limits saved");
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to save model settings",
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6">
      <DefaultEngineCard />

      <EngineModels />

      <HermesCard />

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">
          Agent max turns
        </h3>
        <p className="text-xs text-text-3 mb-4">
          Maximum number of tool-use turns an agent can take per message. Higher
          values let agents complete larger tasks without stopping.
        </p>
        <div className="max-w-xs">
          <Input
            type="number"
            value={String(maxTurns)}
            onChange={(e) => {
              const v = parseInt(e.target.value, 10);
              if (!isNaN(v) && v > 0) setMaxTurns(v);
            }}
          />
          <p className="text-[11px] text-text-3 mt-1.5">Default: 300</p>
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">
          Agent timeout
        </h3>
        <p className="text-xs text-text-3 mb-4">
          Maximum time (in minutes) an agent can run per message. When hit, the
          agent saves its progress and asks you to say "continue".
        </p>
        <div className="max-w-xs">
          <Input
            type="number"
            value={String(agentTimeoutMin)}
            onChange={(e) => {
              const v = parseInt(e.target.value, 10);
              if (!isNaN(v) && v > 0) setAgentTimeoutMin(v);
            }}
          />
          <p className="text-[11px] text-text-3 mt-1.5">Default: 60 minutes</p>
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">
          Auto-Compact
        </h3>
        <p className="text-xs text-text-3 mb-4">
          Automatically compact chat threads when context usage exceeds the
          threshold, so long threads don't run out of context.
        </p>
        <div className="space-y-4">
          <div className="flex items-center justify-between max-w-xs">
            <Toggle
              enabled={autoCompactEnabled}
              onChange={setAutoCompactEnabled}
              label="Enable auto-compact"
            />
          </div>
          {autoCompactEnabled && (
            <div className="max-w-xs">
              <Input
                label="Threshold (%)"
                type="number"
                value={String(autoCompactThreshold)}
                onChange={(e) => {
                  const v = parseInt(e.target.value, 10);
                  if (!isNaN(v) && v >= 50 && v <= 99)
                    setAutoCompactThreshold(v);
                }}
              />
              <p className="text-[11px] text-text-3 mt-1.5">
                Compact when context usage exceeds this percentage (50-99).
                Default: 85%
              </p>
            </div>
          )}
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">
          Context window limit
        </h3>
        <p className="text-xs text-text-3 mb-4">
          Override the context window size used for auto-compact. Set to 0 to
          use the engine's default.
        </p>
        <div className="max-w-xs">
          <Select
            value={
              contextLimitOverride === 0
                ? "0"
                : contextLimitOverride === 200000
                  ? "200000"
                  : contextLimitOverride === 1000000
                    ? "1000000"
                    : "custom"
            }
            onChange={(e) => {
              const val = e.target.value;
              if (val === "custom") return;
              setContextLimitOverride(parseInt(val, 10));
            }}
            options={[
              { value: "0", label: "Model default" },
              { value: "200000", label: "200k tokens" },
              { value: "1000000", label: "1M tokens" },
              { value: "custom", label: "Custom..." },
            ]}
          />
          {contextLimitOverride !== 0 &&
            contextLimitOverride !== 200000 &&
            contextLimitOverride !== 1000000 && (
              <div className="mt-2">
                <Input
                  label="Custom token limit"
                  type="number"
                  value={String(contextLimitOverride)}
                  onChange={(e) => {
                    const v = parseInt(e.target.value, 10);
                    if (!isNaN(v) && v >= 0) setContextLimitOverride(v);
                  }}
                />
              </div>
            )}
          <p className="text-[11px] text-text-3 mt-1.5">
            0 = use the engine's default context window
          </p>
        </div>
      </Card>

      <Button
        onClick={save}
        loading={saving}
        icon={<Save className="w-4 h-4" />}
      >
        Save limits
      </Button>

    </div>
  );
}

function DesignSystemSection({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="space-y-4">
      <h2 className="text-lg font-semibold text-text-0 border-b border-border-0 pb-2">
        {title}
      </h2>
      {children}
    </div>
  );
}

function ColorSwatch({ name, className }: { name: string; className: string }) {
  return (
    <div className="flex items-center gap-3">
      <div
        className={`w-10 h-10 rounded-lg border border-border-1 ${className}`}
      />
      <span className="text-xs font-mono text-text-2">{name}</span>
    </div>
  );
}

function DesignSystemModal({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { toast } = useToast();
  const [inputValue, setInputValue] = useState("");
  const [selectValue, setSelectValue] = useState("");
  const [textareaValue, setTextareaValue] = useState("");

  const sampleData = [
    {
      id: "1",
      name: "Morning Brief",
      status: "ready" as const,
      version: "1.2.0",
      date: "2026-02-15",
    },
    {
      id: "2",
      name: "Inbox Triage",
      status: "building" as const,
      version: "0.9.1",
      date: "2026-02-14",
    },
    {
      id: "3",
      name: "DB Backup",
      status: "error" as const,
      version: "2.0.0",
      date: "2026-02-10",
    },
    {
      id: "4",
      name: "Health Check",
      status: "disabled" as const,
      version: "1.0.0",
      date: "2026-01-28",
    },
  ];

  return (
    <Modal open={open} onClose={onClose} title="Design system" size="xl">
      <div className="space-y-10">
        <DesignSystemSection title="Color palette">
          <Card>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Surfaces
            </h4>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-6">
              <ColorSwatch name="surface-0" className="bg-surface-0" />
              <ColorSwatch name="surface-1" className="bg-surface-1" />
              <ColorSwatch name="surface-2" className="bg-surface-2" />
              <ColorSwatch name="surface-3" className="bg-surface-3" />
            </div>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Borders
            </h4>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-6">
              <ColorSwatch name="border-0" className="bg-border-0" />
              <ColorSwatch name="border-1" className="bg-border-1" />
            </div>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Text
            </h4>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 mb-6">
              <ColorSwatch name="text-0" className="bg-text-0" />
              <ColorSwatch name="text-1" className="bg-text-1" />
              <ColorSwatch name="text-2" className="bg-text-2" />
              <ColorSwatch name="text-3" className="bg-text-3" />
            </div>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Accent & Danger
            </h4>
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
              <ColorSwatch
                name="accent-primary"
                className="bg-accent-primary"
              />
              <ColorSwatch name="accent-hover" className="bg-accent-hover" />
              <ColorSwatch name="accent-muted" className="bg-accent-muted" />
              <ColorSwatch name="danger" className="bg-danger" />
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Typography">
          <Card>
            <div className="space-y-3">
              <p className="text-3xl font-bold text-text-0">
                Heading 3XL (1.875rem)
              </p>
              <p className="text-2xl font-bold text-text-0">
                Heading 2XL (1.5rem)
              </p>
              <p className="text-xl font-semibold text-text-0">
                Heading XL (1.25rem)
              </p>
              <p className="text-lg font-semibold text-text-0">
                Heading LG (1.125rem)
              </p>
              <p className="text-base text-text-1">
                Body Base (1rem) - Primary text for content and paragraphs.
              </p>
              <p className="text-sm text-text-2">
                Body SM (0.875rem) - Secondary text for descriptions.
              </p>
              <p className="text-xs text-text-3">
                Caption XS (0.75rem) - Muted text for metadata.
              </p>
              <p className="text-sm font-mono text-text-1">
                Monospace - Used for code, IDs, and cron expressions.
              </p>
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Buttons">
          <Card>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Variants
            </h4>
            <div className="flex flex-wrap gap-3 mb-6">
              <Button>Primary</Button>
              <Button variant="secondary">Secondary</Button>
              <Button variant="danger">Danger</Button>
              <Button variant="ghost">Ghost</Button>
            </div>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              Sizes
            </h4>
            <div className="flex flex-wrap items-center gap-3 mb-6">
              <Button size="sm">Small</Button>
              <Button size="md">Medium</Button>
              <Button size="lg">Large</Button>
            </div>
            <h4 className="text-sm font-semibold text-text-1 mb-3">
              States
            </h4>
            <div className="flex flex-wrap items-center gap-3">
              <Button icon={<Plus className="w-4 h-4" />}>With icon</Button>
              <Button loading>Loading</Button>
              <Button disabled>Disabled</Button>
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Form inputs">
          <Card>
            <div className="space-y-4 max-w-sm">
              <Input
                label="Text input"
                value={inputValue}
                onChange={(e) => setInputValue(e.target.value)}
                placeholder="Enter some text..."
              />
              <Input
                label="With error"
                value=""
                onChange={() => {}}
                placeholder="Invalid input"
                error="This field is required"
              />
              <Select
                label="Select"
                value={selectValue}
                onChange={(e) => setSelectValue(e.target.value)}
                options={[
                  { value: "", label: "Choose..." },
                  { value: "a", label: "Option A" },
                  { value: "b", label: "Option B" },
                ]}
              />
              <Textarea
                label="Textarea"
                value={textareaValue}
                onChange={(e) => setTextareaValue(e.target.value)}
                placeholder="Write something..."
                rows={3}
              />
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Status badges">
          <Card>
            <div className="flex flex-wrap gap-3">
              <StatusBadge status="ready" />
              <StatusBadge status="building" />
              <StatusBadge status="running" />
              <StatusBadge status="pending" />
              <StatusBadge status="success" />
              <StatusBadge status="error" />
              <StatusBadge status="disabled" />
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Data table">
          <Card padding={false}>
            <DataTable
              columns={[
                {
                  key: "name",
                  header: "Name",
                  render: (item: (typeof sampleData)[0]) => (
                    <div className="flex items-center gap-2">
                      <Wrench className="w-4 h-4 text-accent-primary" />
                      <span className="text-sm font-medium text-text-0">
                        {item.name}
                      </span>
                    </div>
                  ),
                },
                {
                  key: "status",
                  header: "Status",
                  render: (item: (typeof sampleData)[0]) => (
                    <StatusBadge status={item.status} />
                  ),
                },
                {
                  key: "version",
                  header: "Version",
                  render: (item: (typeof sampleData)[0]) => (
                    <span className="text-sm text-text-2">v{item.version}</span>
                  ),
                },
              ]}
              data={sampleData}
              keyExtractor={(item) => item.id}
            />
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Other components">
          <Card>
            <div className="space-y-6">
              <div>
                <h4 className="text-sm font-semibold text-text-1 mb-3">
                  Empty state
                </h4>
                <EmptyState
                  icon={<FileText className="w-8 h-8" />}
                  title="Nothing here yet"
                  description="This is how empty states look."
                />
              </div>
              <div>
                <h4 className="text-sm font-semibold text-text-1 mb-3">
                  Loading spinner
                </h4>
                <LoadingSpinner message="Loading data..." />
              </div>
              <div>
                <h4 className="text-sm font-semibold text-text-1 mb-3">
                  Toast notifications
                </h4>
                <div className="flex flex-wrap gap-3">
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<CheckCircle className="w-4 h-4" />}
                    onClick={() => toast("success", "Success!")}
                  >
                    Success
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<AlertTriangle className="w-4 h-4" />}
                    onClick={() => toast("error", "Error!")}
                  >
                    Error
                  </Button>
                  <Button
                    variant="secondary"
                    size="sm"
                    icon={<Info className="w-4 h-4" />}
                    onClick={() => toast("warning", "Warning!")}
                  >
                    Warning
                  </Button>
                </div>
              </div>
            </div>
          </Card>
        </DesignSystemSection>

        <DesignSystemSection title="Icon Usage (Lucide React)">
          <Card>
            <p className="text-sm text-text-2 mb-4">
              Standard sizes: w-3 h-3 (inline), w-4 h-4 (buttons), w-5 h-5
              (nav), w-8 h-8 (empty states).
            </p>
            <div className="flex flex-wrap gap-4">
              {[
                { Icon: Wrench, label: "Wrench" },
                { Icon: Search, label: "Search" },
                { Icon: Clock, label: "Clock" },
                { Icon: Plus, label: "Plus" },
                { Icon: FileText, label: "FileText" },
                { Icon: AlertTriangle, label: "Alert" },
                { Icon: CheckCircle, label: "Check" },
              ].map(({ Icon, label }) => (
                <div
                  key={label}
                  className="flex flex-col items-center gap-1 p-2 rounded-lg bg-surface-2 w-20"
                >
                  <Icon className="w-5 h-5 text-text-1" />
                  <span className="text-[10px] text-text-3">{label}</span>
                </div>
              ))}
            </div>
          </Card>
        </DesignSystemSection>
      </div>
    </Modal>
  );
}

const FONT_OPTIONS = [
  { value: "'Vend Sans', system-ui, sans-serif", label: "Vend Sans" },
  { value: "'Inter', system-ui, sans-serif", label: "Inter" },
  { value: "'Nunito', system-ui, sans-serif", label: "Nunito" },
{ value: "'Merriweather', Georgia, serif", label: "Merriweather" },
  { value: "'Fira Code', monospace", label: "Fira Code" },
];

const BG_PRESETS = [
  { url: "/preset-bg/bg-1.webp", name: "Cyber Cat" },
  { url: "/preset-bg/bg-2.webp", name: "Digital Garden" },
  { url: "/preset-bg/bg-3.webp", name: "Peeking Cat" },
  { url: "/preset-bg/bg-4.webp", name: "Cat & Robot" },
  { url: "/preset-bg/bg-5.webp", name: "Garden Gate" },
  { url: "/preset-bg/bg-6.webp", name: "Crystal Path" },
  { url: "/preset-bg/bg-7.webp", name: "Garden Friends" },
  { url: "/preset-bg/bg-8.webp", name: "Shoggoth City" },
  { url: "/preset-bg/bg-9.webp", name: "AI Garden" },
];

function DesignTab() {
  const { accent, config, bgImage, showMascot, setPreviewBg, saveAll, resetConfig } =
    useDesign();
  const { toast } = useToast();
  const [localAccent, setLocalAccent] = useState(accent);
  const [localFont, setLocalFont] = useState(
    config.font_family || FONT_OPTIONS[0].value,
  );
  const [localFontScale, setLocalFontScale] = useState(
    config.font_scale || "100",
  );
  const [localBg, setLocalBg] = useState(bgImage);
  const [localMascot, setLocalMascot] = useState(showMascot);
  const [saving, setSaving] = useState(false);
  const [designSystemOpen, setDesignSystemOpen] = useState(false);

  useEffect(() => {
    setLocalAccent(accent);
    setLocalFont(config.font_family || FONT_OPTIONS[0].value);
    setLocalFontScale(config.font_scale || "100");
    setLocalBg(bgImage);
    setLocalMascot(showMascot);
  }, [accent, config.font_family, config.font_scale, bgImage, showMascot]);

  // Live preview as user changes color settings (skip font — handled separately)
  useEffect(() => {
    const theme = generateTheme({ accent: localAccent, mode: "dark" });
    const root = document.documentElement;
    for (const [key, value] of Object.entries(theme)) {
      if (key === "font_family" || key === "bg_image") continue;
      root.style.setProperty(`--op-${key.replace(/_/g, "-")}`, value);
    }
  }, [localAccent]);

  // Live preview font
  useEffect(() => {
    document.documentElement.style.setProperty("--op-font-family", localFont);
  }, [localFont]);

  // Live preview background. A thumbnail cannot show whether an image fights
  // with the UI on top of it, so the pick is applied to the whole app at once
  // — as a preview, not a save. Cleared on unmount, so leaving without saving
  // reverts to whatever is stored.
  useEffect(() => {
    setPreviewBg(localBg);
    return () => setPreviewBg(null);
  }, [localBg, setPreviewBg]);

  // Font scale applied on save only — live preview causes layout jitter

  const save = async () => {
    setSaving(true);
    try {
      await saveAll({
        accent: localAccent,
        mode: "dark",
        fontFamily: localFont,
        fontScale: localFontScale,
        bgImage: localBg,
        showMascot: localMascot,
      });
      toast("success", "Design saved");
    } catch (e) {
      console.warn("saveDesign failed:", e);
      toast("error", "Failed to save design");
    } finally {
      setSaving(false);
    }
  };

  const reset = async () => {
    setSaving(true);
    try {
      await resetConfig();
      setLocalBg("");
      setLocalMascot(true);
      toast("success", "Design reset to defaults");
    } catch (e) {
      console.warn("resetDesign failed:", e);
      toast("error", "Failed to reset design");
    } finally {
      setSaving(false);
    }
  };

  const NEON_PRESETS = [
    { color: "#FF2D9B", name: "Neon Pink" },
    { color: "#A855F7", name: "Neon Purple" },
    { color: "#3B82F6", name: "Neon Blue" },
    { color: "#00E5FF", name: "Neon Cyan" },
    { color: "#22D55E", name: "Neon Green" },
    { color: "#FACC15", name: "Neon Yellow" },
    { color: "#FF6B2B", name: "Neon Orange" },
    { color: "#FF3344", name: "Neon Red" },
  ];

  const PASTEL_PRESETS = [
    { color: "#FFB3D9", name: "Pastel Pink" },
    { color: "#C4B5FD", name: "Pastel Purple" },
    { color: "#93C5FD", name: "Pastel Blue" },
    { color: "#A5F3FC", name: "Pastel Cyan" },
    { color: "#A7F3D0", name: "Pastel Green" },
    { color: "#FDE68A", name: "Pastel Yellow" },
    { color: "#FED7AA", name: "Pastel Orange" },
    { color: "#FCA5A5", name: "Pastel Red" },
  ];

  return (
    <div className="space-y-6">
      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">Appearance</h3>
        <p className="text-xs text-text-3 mb-5">
          Choose your accent color. All UI colors are generated automatically.
        </p>

        <div>
          <label className="block text-xs font-medium text-text-2 mb-2">
            Neon
          </label>
          <div className="flex flex-wrap gap-2 mb-3">
            {NEON_PRESETS.map((p) => (
              <button
                key={p.color}
                onClick={() => setLocalAccent(p.color)}
                aria-label={p.name}
                aria-pressed={
                  localAccent.toLowerCase() === p.color.toLowerCase()
                }
                className={`group relative w-10 h-10 rounded-xl transition-all cursor-pointer ${
                  localAccent.toLowerCase() === p.color.toLowerCase()
                    ? "ring-2 ring-offset-2 ring-offset-surface-1 scale-110"
                    : "hover:scale-105"
                }`}
                style={
                  {
                    backgroundColor: p.color,
                    "--tw-ring-color": p.color,
                  } as React.CSSProperties
                }
                title={p.name}
              >
                {localAccent.toLowerCase() === p.color.toLowerCase() && (
                  <svg
                    className="w-4 h-4 text-white absolute inset-0 m-auto drop-shadow-sm"
                    fill="none"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                    strokeWidth={3}
                  >
                    <path
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      d="M5 13l4 4L19 7"
                    />
                  </svg>
                )}
              </button>
            ))}
          </div>
          <label className="block text-xs font-medium text-text-2 mb-2">
            Pastel
          </label>
          <div className="flex flex-wrap gap-2 mb-4">
            {PASTEL_PRESETS.map((p) => (
              <button
                key={p.color}
                onClick={() => setLocalAccent(p.color)}
                aria-label={p.name}
                aria-pressed={
                  localAccent.toLowerCase() === p.color.toLowerCase()
                }
                className={`group relative w-10 h-10 rounded-xl transition-all cursor-pointer ${
                  localAccent.toLowerCase() === p.color.toLowerCase()
                    ? "ring-2 ring-offset-2 ring-offset-surface-1 scale-110"
                    : "hover:scale-105"
                }`}
                style={
                  {
                    backgroundColor: p.color,
                    "--tw-ring-color": p.color,
                  } as React.CSSProperties
                }
                title={p.name}
              >
                {localAccent.toLowerCase() === p.color.toLowerCase() && (
                  <svg
                    className="w-4 h-4 text-gray-800 absolute inset-0 m-auto drop-shadow-sm"
                    fill="none"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                    strokeWidth={3}
                  >
                    <path
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      d="M5 13l4 4L19 7"
                    />
                  </svg>
                )}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-3 max-w-xs">
            <input
              type="color"
              value={localAccent}
              onChange={(e) => setLocalAccent(e.target.value)}
              className="w-10 h-10 rounded-xl border border-border-1 cursor-pointer bg-transparent p-0.5"
            />
            <div className="flex-1">
              <p className="text-xs text-text-3">Custom color</p>
              <p className="text-xs font-mono text-text-2">{localAccent}</p>
            </div>
          </div>
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">
          Background image
        </h3>
        <p className="text-xs text-text-3 mb-4">
          Set a background image for the entire UI, or none.
        </p>

        <div className="space-y-4">
          <button
            onClick={() => setLocalBg("")}
            aria-pressed={!localBg}
            className={`px-4 py-2 rounded-xl border-2 text-sm font-medium transition-all cursor-pointer ${
              !localBg
                ? "border-accent-primary bg-accent-muted text-accent-text"
                : "border-border-1 bg-surface-2 text-text-2 hover:border-border-0"
            }`}
          >
            None
          </button>

          <div>
            <label className="block text-xs font-medium text-text-2 mb-2">
              Presets
            </label>
            <div className="flex flex-wrap gap-3">
              {BG_PRESETS.map((p) => (
                <button
                  key={p.url}
                  onClick={() => setLocalBg(p.url)}
                  aria-label={p.name}
                  aria-pressed={localBg === p.url}
                  className={`relative w-20 h-14 rounded-lg overflow-hidden border-2 transition-all cursor-pointer bg-cover bg-center ${
                    localBg === p.url
                      ? "border-accent-primary ring-2 ring-accent-primary/30 scale-105"
                      : "border-border-1 hover:border-border-0 hover:scale-105"
                  }`}
                  style={{ backgroundImage: `url(${p.url})` }}
                  title={p.name}
                >
                  {localBg === p.url && (
                    <div className="absolute inset-0 bg-black/40 flex items-center justify-center">
                      <svg
                        className="w-4 h-4 text-white drop-shadow-sm"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke="currentColor"
                        strokeWidth={3}
                      >
                        <path
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          d="M5 13l4 4L19 7"
                        />
                      </svg>
                    </div>
                  )}
                </button>
              ))}
            </div>
          </div>


        </div>
      </Card>

      <Card>
        <div className="flex items-center justify-between">
          <div>
            <h3 className="text-sm font-semibold text-text-1">
              Toolbar mascot
            </h3>
            <p className="text-xs text-text-3 mt-0.5">
              Show the cat mascot in the header toolbar.
            </p>
          </div>
          <button
            role="switch"
            aria-checked={localMascot}
            onClick={() => setLocalMascot(!localMascot)}
            className={`relative w-10 h-6 rounded-full transition-colors cursor-pointer ${
              localMascot ? "bg-accent-primary" : "bg-surface-3"
            }`}
          >
            <span
              className={`absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform ${
                localMascot ? "translate-x-4" : ""
              }`}
            />
          </button>
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">Font</h3>
        <p className="text-xs text-text-3 mb-4">
          Choose a typeface for the entire UI.
        </p>
        <div className="flex flex-wrap gap-2">
          {FONT_OPTIONS.map((f) => (
            <button
              key={f.value}
              onClick={() => setLocalFont(f.value)}
              aria-pressed={
                localFont.split(",")[0].trim() === f.value.split(",")[0].trim()
              }
              className={`px-4 py-2.5 rounded-xl border-2 text-sm font-medium transition-all cursor-pointer ${
                localFont.split(",")[0].trim() === f.value.split(",")[0].trim()
                  ? "border-accent-primary bg-accent-muted text-accent-text"
                  : "border-border-1 bg-surface-2 text-text-2 hover:border-border-0"
              }`}
              style={{ fontFamily: f.value }}
            >
              {f.label}
            </button>
          ))}
        </div>
      </Card>

      <Card>
        <h3 className="text-sm font-semibold text-text-1 mb-1">Text size</h3>
        <p className="text-xs text-text-3 mb-4">
          Adjust the overall UI zoom level.
        </p>
        <div className="max-w-sm">
          <div className="flex items-center gap-4">
            <span className="text-xs text-text-3 w-6 shrink-0">A</span>
            <input
              type="range"
              min="75"
              max="125"
              step="5"
              value={localFontScale}
              onChange={(e) => setLocalFontScale(e.target.value)}
              className="flex-1 h-1.5 rounded-full appearance-none cursor-pointer bg-surface-3 accent-accent-primary"
            />
            <span className="text-lg text-text-3 w-6 shrink-0">A</span>
          </div>
          <div className="flex items-center justify-between mt-2">
            <span className="text-[11px] text-text-3">75%</span>
            <button
              onClick={() => setLocalFontScale("100")}
              className={`text-[11px] font-mono cursor-pointer transition-colors ${
                localFontScale === "100"
                  ? "text-accent-text"
                  : "text-text-3 hover:text-text-1"
              }`}
            >
              {localFontScale}%
            </button>
            <span className="text-[11px] text-text-3">125%</span>
          </div>
        </div>
      </Card>

      <div className="flex flex-wrap gap-2">
        <Button
          onClick={save}
          loading={saving}
          icon={<Save className="w-4 h-4" />}
        >
          Save design
        </Button>
        <Button
          variant="secondary"
          onClick={reset}
          icon={<RotateCcw className="w-4 h-4" />}
        >
          Reset
        </Button>
        <Button
          variant="secondary"
          onClick={() => setDesignSystemOpen(true)}
          icon={<SwatchBook className="w-4 h-4" />}
        >
          Design system
        </Button>
      </div>

      <DesignSystemModal
        open={designSystemOpen}
        onClose={() => setDesignSystemOpen(false)}
      />
    </div>
  );
}

function DangerTab() {
  const { toast } = useToast();
  const { logout } = useAuth();
  const [deleteDataConfirm, setDeleteDataConfirm] = useState("");
  const [deleteAccountConfirm, setDeleteAccountConfirm] = useState("");
  const [deletingData, setDeletingData] = useState(false);
  const [deletingAccount, setDeletingAccount] = useState(false);
  const [showDeleteData, setShowDeleteData] = useState(false);
  const [showDeleteAccount, setShowDeleteAccount] = useState(false);

  const handleDeleteAllData = async () => {
    if (deleteDataConfirm !== "DELETE") return;
    setDeletingData(true);
    try {
      await api.delete("/system/data");
      toast("success", "All data has been deleted");
      setShowDeleteData(false);
      setDeleteDataConfirm("");
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to delete data",
      );
    } finally {
      setDeletingData(false);
    }
  };

  const handleDeleteAccount = async () => {
    if (deleteAccountConfirm !== "DELETE") return;
    setDeletingAccount(true);
    try {
      await api.delete("/auth/account");
      toast("success", "Account deleted");
      logout();
    } catch (err) {
      toast(
        "error",
        err instanceof Error ? err.message : "Failed to delete account",
      );
    } finally {
      setDeletingAccount(false);
    }
  };

  return (
    <div className="space-y-6">
      <Card>
        <div className="flex items-start gap-3">
          <div className="w-10 h-10 rounded-lg bg-red-500/10 flex items-center justify-center flex-shrink-0 mt-0.5">
            <Trash2 className="w-5 h-5 text-red-400" />
          </div>
          <div>
            <h3 className="text-sm font-semibold text-text-1">
              Delete all data
            </h3>
            <p className="text-xs text-text-3 mt-1">
              Erases every chat, task, schedule, log and agent. You stay signed
              in. This can't be undone.
            </p>
            <Button
              variant="danger"
              size="sm"
              onClick={() => setShowDeleteData(true)}
              className="mt-3"
            >
              Delete data
            </Button>
          </div>
        </div>
      </Card>

      <Card>
        <div className="flex items-start gap-3">
          <div className="w-10 h-10 rounded-lg bg-red-500/10 flex items-center justify-center flex-shrink-0 mt-0.5">
            <Skull className="w-5 h-5 text-red-400" />
          </div>
          <div>
            <h3 className="text-sm font-semibold text-text-1">
              Delete account
            </h3>
            <p className="text-xs text-text-3 mt-1">
              Erases everything, including your login, and starts OpenPaw
              fresh from setup. This can't be undone.
            </p>
            <Button
              variant="danger"
              size="sm"
              onClick={() => setShowDeleteAccount(true)}
              className="mt-3"
            >
              Delete account
            </Button>
          </div>
        </div>
      </Card>

      <Modal
        open={showDeleteData}
        onClose={() => {
          setShowDeleteData(false);
          setDeleteDataConfirm("");
        }}
        title="Delete all data"
        size="sm"
      >
        <div className="space-y-4">
          <div className="flex items-center gap-3 p-3 rounded-lg bg-red-500/10 border border-red-500/20">
            <AlertTriangle className="w-5 h-5 text-red-400 flex-shrink-0" />
            <p className="text-sm text-red-300">
              This will permanently delete all your schedules, logs, context,
              tasks, chat history, and agent configurations.
            </p>
          </div>
          <div>
            <p className="text-xs font-medium text-text-1 mb-1.5">
              Type{" "}
              <span className="font-mono font-bold text-red-400">DELETE</span>{" "}
              to confirm
            </p>
            <Input
              value={deleteDataConfirm}
              onChange={(e) => setDeleteDataConfirm(e.target.value)}
              placeholder="DELETE"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button
              variant="ghost"
              onClick={() => {
                setShowDeleteData(false);
                setDeleteDataConfirm("");
              }}
            >
              Cancel
            </Button>
            <Button
              variant="danger"
              onClick={handleDeleteAllData}
              loading={deletingData}
              disabled={deleteDataConfirm !== "DELETE"}
              icon={<Trash2 className="w-4 h-4" />}
            >
              Delete all data
            </Button>
          </div>
        </div>
      </Modal>

      <Modal
        open={showDeleteAccount}
        onClose={() => {
          setShowDeleteAccount(false);
          setDeleteAccountConfirm("");
        }}
        title="Delete account"
        size="sm"
      >
        <div className="space-y-4">
          <div className="flex items-center gap-3 p-3 rounded-lg bg-red-500/10 border border-red-500/20">
            <Skull className="w-5 h-5 text-red-400 flex-shrink-0" />
            <p className="text-sm text-red-300">
              This will permanently delete your account and all associated data.
              The instance will be completely reset.
            </p>
          </div>
          <div>
            <p className="text-xs font-medium text-text-1 mb-1.5">
              Type{" "}
              <span className="font-mono font-bold text-red-400">DELETE</span>{" "}
              to confirm
            </p>
            <Input
              value={deleteAccountConfirm}
              onChange={(e) => setDeleteAccountConfirm(e.target.value)}
              placeholder="DELETE"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button
              variant="ghost"
              onClick={() => {
                setShowDeleteAccount(false);
                setDeleteAccountConfirm("");
              }}
            >
              Cancel
            </Button>
            <Button
              variant="danger"
              onClick={handleDeleteAccount}
              loading={deletingAccount}
              disabled={deleteAccountConfirm !== "DELETE"}
              icon={<Skull className="w-4 h-4" />}
            >
              Delete account
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}

export function Settings() {
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab: TabId = TABS.find(tab => tab.id === searchParams.get("tab"))?.id || "profile";

  const tabContent: Record<TabId, React.ReactNode> = {
    profile: <ProfileTab />,
    general: <GeneralTab />,
    keyboard: <KeyboardTab />,
    notifications: <NotificationsTab />,
    engines: <EnginesTab />,
    design: <DesignTab />,
    danger: <DangerTab />,
  };

  return (
    <div className="flex flex-col h-full">
      <Header title="Settings" />

      <div className="flex-1 overflow-y-auto p-4 md:p-6">
        <div className="flex flex-col sm:flex-row gap-6 max-w-4xl">
          <div className="sm:w-52 flex-shrink-0">
            <nav
              role="tablist"
              aria-orientation="vertical"
              className="flex sm:flex-col gap-0.5 op-scroll-x sm:overflow-x-visible bg-surface-1 border border-border-0 border-b-border-0 rounded-xl p-2 sm:sticky sm:-top-[25px] shadow-sm"
            >
              {TABS.map((tab, i) => {
                const isDanger = tab.id === "danger";
                const showSeparator = isDanger && i > 0;
                return (
                  <div key={tab.id}>
                    {showSeparator && (
                      <div className="hidden sm:block mx-2 my-1.5 border-b border-border-0" />
                    )}
                    <button
                      role="tab"
                      id={`tab-${tab.id}`}
                      aria-selected={activeTab === tab.id}
                      aria-controls={`tabpanel-${tab.id}`}
                      onClick={() => {
                        setSearchParams({ tab: tab.id }, { replace: true });
                      }}
                      className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium whitespace-nowrap transition-colors cursor-pointer ${
                        isDanger
                          ? activeTab === tab.id
                            ? "bg-red-500/15 text-red-400"
                            : "text-red-400/60 hover:text-red-400 hover:bg-red-500/10"
                          : activeTab === tab.id
                            ? "bg-accent-muted text-accent-text"
                            : "text-text-2 hover:text-text-1 hover:bg-surface-2"
                      }`}
                    >
                      <tab.icon className="w-4 h-4 flex-shrink-0" />
                      {tab.label}
                    </button>
                  </div>
                );
              })}
            </nav>
          </div>

          <div
            role="tabpanel"
            id={`tabpanel-${activeTab}`}
            aria-labelledby={`tab-${activeTab}`}
            className="flex-1 min-w-0"
          >
            {tabContent[activeTab]}
          </div>
        </div>
      </div>
    </div>
  );
}
