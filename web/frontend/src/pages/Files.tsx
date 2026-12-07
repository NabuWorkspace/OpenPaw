import { useState, useEffect, useCallback, useRef } from 'react';
import { useSearchParams } from 'react-router';
import { Folder, FolderOpen, File, ChevronRight, ChevronDown, FolderPlus, Trash2 } from 'lucide-react';
import { Header } from '../components/Header';
import { Button } from '../components/Button';
import { FileEditorModal } from '../components/FileEditorModal';
import { api } from '../lib/api';
import { workspaces } from '../lib/api-helpers';
import type { WorkspaceFileNode, WorkspaceDirectory } from '../lib/types';

function formatSize(bytes: number): string {
  if (!bytes) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

// One tree row. Folders start COLLAPSED and load their immediate children on
// first expand (via loadChildren) — the backend lists a single level at a time,
// so opening a repo never walks node_modules/.git.
function DirTreeNode({
  node,
  level,
  loadChildren,
  onOpenFile,
  focusPath,
}: {
  node: WorkspaceFileNode;
  level: number;
  loadChildren: (path: string) => Promise<WorkspaceFileNode[]>;
  onOpenFile: (node: WorkspaceFileNode) => void;
  focusPath?: string;
}) {
  const [open, setOpen] = useState(false);
  const [children, setChildren] = useState<WorkspaceFileNode[] | null>(node.children ?? null);
  const [loading, setLoading] = useState(false);
  const rowRef = useRef<HTMLButtonElement>(null);
  const pad = { paddingLeft: `${8 + level * 16}px` };
  const focused = focusPath === node.path;

  useEffect(() => {
    if (!focusPath || (focusPath !== node.path && !focusPath.startsWith(`${node.path}/`))) return;
    if (focused) rowRef.current?.scrollIntoView({ block: 'center' });
    if (!node.is_dir || open || loading || children !== null) return;
    setOpen(true);
    setLoading(true);
    loadChildren(node.path)
      .then(setChildren)
      .catch(() => setChildren([]))
      .finally(() => setLoading(false));
    // The path is the stable identity; parent browse callbacks are recreated.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusPath, node.path]);

  const toggle = async () => {
    const next = !open;
    setOpen(next);
    if (next && children === null && !loading) {
      setLoading(true);
      try {
        setChildren(await loadChildren(node.path));
      } catch {
        setChildren([]);
      } finally {
        setLoading(false);
      }
    }
  };

  if (node.is_dir) {
    return (
      <div>
        <button
          ref={rowRef}
          onClick={toggle}
          style={pad}
          className={`w-full flex items-center gap-1.5 rounded-lg pr-2 py-1.5 text-sm text-text-1 hover:bg-surface-2 transition-colors cursor-pointer ${
            focused ? 'bg-accent-muted ring-1 ring-inset ring-accent-primary/40' : ''
          }`}
        >
          {open ? (
            <ChevronDown className="w-3.5 h-3.5 text-text-3 flex-shrink-0" aria-hidden="true" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-text-3 flex-shrink-0" aria-hidden="true" />
          )}
          {open ? (
            <FolderOpen className="w-4 h-4 text-accent-primary flex-shrink-0" aria-hidden="true" />
          ) : (
            <Folder className="w-4 h-4 text-text-2 flex-shrink-0" aria-hidden="true" />
          )}
          <span className="flex-1 min-w-0 truncate text-left">{node.name}</span>
          {loading && (
            <span className="w-3 h-3 border-2 border-text-3 border-t-transparent rounded-full animate-spin flex-shrink-0" aria-hidden="true" />
          )}
        </button>
        {open && children && children.length > 0 && (
          <div>
            {children.map((child) => (
              <DirTreeNode
                key={child.path}
                node={child}
                level={level + 1}
                loadChildren={loadChildren}
                onOpenFile={onOpenFile}
                focusPath={focusPath}
              />
            ))}
          </div>
        )}
        {open && !loading && children && children.length === 0 && (
          <div style={{ paddingLeft: `${8 + (level + 1) * 16}px` }} className="py-1 text-xs text-text-2">
            Empty
          </div>
        )}
      </div>
    );
  }

  return (
    <button
      ref={rowRef}
      onClick={() => onOpenFile(node)}
      style={pad}
      title={`Open ${node.name}`}
      className={`group w-full flex items-center gap-1.5 rounded-lg pr-2 py-1.5 text-sm text-text-2 hover:bg-surface-2 hover:text-text-1 transition-colors cursor-pointer text-left ${
        focused ? 'bg-accent-muted ring-1 ring-inset ring-accent-primary/40' : ''
      }`}
    >
      <span className="w-3.5 flex-shrink-0" aria-hidden="true" />
      <File className="w-4 h-4 text-text-3 group-hover:text-accent-primary flex-shrink-0 transition-colors" aria-hidden="true" />
      <span className="flex-1 min-w-0 truncate">{node.name}</span>
      {node.size > 0 && (
        <span className="text-xs text-text-2 tabular-nums flex-shrink-0">{formatSize(node.size)}</span>
      )}
    </button>
  );
}

function AttachedDirectorySection({
  dir,
  onRemove,
  removing,
  loadChildren,
  onOpenFile,
  focusPath,
}: {
  dir: WorkspaceDirectory;
  onRemove: () => void;
  removing: boolean;
  loadChildren: (path: string) => Promise<WorkspaceFileNode[]>;
  onOpenFile: (node: WorkspaceFileNode) => void;
  focusPath?: string;
}) {
  return (
    <section className="rounded-xl border border-border-0 bg-surface-1 p-3 min-w-0" title={dir.path}>
      <div className="flex items-center justify-between gap-2 px-1 mb-1.5 min-h-8">
        <div className="min-w-0 flex items-center gap-2">
          <FolderOpen className="w-4 h-4 text-accent-text flex-shrink-0" aria-hidden="true" />
          <h3 className="text-sm font-semibold text-text-0 truncate">{dir.label}</h3>
          {!dir.agent && <span className="text-xs text-text-2 truncate">{dir.path}</span>}
        </div>
        {!dir.agent && <button
          type="button"
          onClick={onRemove}
          disabled={removing}
          className="inline-flex items-center justify-center rounded-lg p-1.5 text-text-2 hover:text-red-400 hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-50 flex-shrink-0"
          title="Stop sharing this folder with the agents"
          aria-label={`Remove ${dir.label}`}
        >
          <Trash2 className="w-4 h-4" aria-hidden="true" />
        </button>}
      </div>
      {dir.missing ? (
        <p className="px-1 py-1 text-sm text-text-2">Folder not found. It may have been moved or deleted.</p>
      ) : dir.files.length === 0 ? (
        <p className="px-1 py-1 text-sm text-text-2">Empty so far.</p>
      ) : (
        <div>
          {dir.files.map((node) => (
            <DirTreeNode
              key={node.path}
              node={node}
              level={0}
              loadChildren={loadChildren}
              onOpenFile={onOpenFile}
              focusPath={focusPath}
            />
          ))}
        </div>
      )}
    </section>
  );
}

function SectionHead({ title, hint, action }: { title: string; hint: string; action?: React.ReactNode }) {
  return (
    <div className="flex items-end justify-between gap-3 mb-3">
      <div className="min-w-0">
        <h2 className="text-base font-semibold text-text-0">{title}</h2>
        <p className="text-sm text-text-2 mt-0.5">{hint}</p>
      </div>
      {action}
    </div>
  );
}

function WorkspaceDirectoryPanel({
  requestedDirId = '',
  requestedFile,
  focusPath,
}: {
  requestedDirId?: string;
  requestedFile?: string;
  focusPath?: string;
}) {
  const [tree, setTree] = useState<WorkspaceFileNode[]>([]);
  const [dirs, setDirs] = useState<WorkspaceDirectory[]>([]);
  const [loading, setLoading] = useState(true);
  const [wsId, setWsId] = useState<string | null>(null);
  const [revealing, setRevealing] = useState(false);
  const [adding, setAdding] = useState(false);
  const [removingId, setRemovingId] = useState<string | null>(null);
  const [editing, setEditing] = useState<{ dirId: string; path: string; name: string } | null>(null);

  const refresh = useCallback(async (id: string) => {
    const [filesRes, dirsRes] = await Promise.all([
      workspaces.listFiles(id).catch(() => ({ files: [] as WorkspaceFileNode[] })),
      workspaces.listDirectories(id).catch(() => [] as WorkspaceDirectory[]),
    ]);
    setTree(Array.isArray(filesRes?.files) ? filesRes.files : []);
    setDirs(Array.isArray(dirsRes) ? dirsRes : []);
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const active = await workspaces.getActive();
        if (cancelled) return;
        setWsId(active.id);
        await refresh(active.id);
      } catch {
        if (!cancelled) {
          setTree([]);
          setDirs([]);
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [refresh]);

  useEffect(() => {
    if (!requestedFile || !wsId) return;
    setEditing({
      dirId: requestedDirId,
      path: requestedFile,
      name: requestedFile.split('/').filter(Boolean).pop() || requestedFile,
    });
  }, [requestedDirId, requestedFile, wsId]);

  const reveal = async () => {
    if (!wsId) return;
    setRevealing(true);
    try {
      await workspaces.reveal(wsId);
    } catch {
      /* ignore */
    } finally {
      setRevealing(false);
    }
  };

  const addDirectory = async () => {
    if (!wsId) return;
    setAdding(true);
    try {
      const result = await api.post<{ path: string }>('/system/pick-folder', {});
      if (result.path) {
        await workspaces.addDirectory(wsId, result.path);
        await refresh(wsId);
      }
    } catch {
      // dialog cancelled or failed — ignore
    } finally {
      setAdding(false);
    }
  };

  const removeDirectory = async (dirId: string) => {
    if (!wsId) return;
    setRemovingId(dirId);
    try {
      await workspaces.removeDirectory(wsId, dirId);
      await refresh(wsId);
    } catch {
      /* ignore */
    } finally {
      setRemovingId(null);
    }
  };

  if (loading) {
    return (
      <div className="h-full flex items-center justify-center">
        <div className="w-8 h-8 border-2 border-accent-primary border-t-transparent rounded-full animate-spin" />
      </div>
    );
  }

  const agentDirs = dirs.filter(d => d.agent);
  const attachedDirs = dirs.filter(d => !d.agent);
  const browseFor = (dirId: string) => (p: string) => workspaces.browse(wsId!, dirId, p).then((r) => r.files);

  return (
    <div className="h-full flex flex-col">
      <div className="flex-1 overflow-y-auto px-4 md:px-6 py-5">
        <div className="max-w-4xl mx-auto space-y-8">
          <section>
            <SectionHead
              title="Team folder"
              hint="Where the agents work together. Each one writes into its own subfolder."
              action={
                <Button variant="secondary" size="sm" onClick={reveal} loading={revealing} disabled={!wsId} icon={<FolderOpen className="w-4 h-4" aria-hidden="true" />}>
                  Open in Finder
                </Button>
              }
            />
            <div className="rounded-xl border border-border-0 bg-surface-1 p-3">
              {tree.length === 0 ? (
                <p className="px-1 py-1 text-sm text-text-2">Empty so far. Files the agents save show up here.</p>
              ) : (
                tree.map((node) => (
                  <DirTreeNode
                    key={node.path}
                    node={node}
                    level={0}
                    loadChildren={browseFor('')}
                    onOpenFile={(f) => setEditing({ dirId: '', path: f.path, name: f.name })}
                    focusPath={requestedDirId === '' ? focusPath : undefined}
                  />
                ))
              )}
            </div>
          </section>

          {agentDirs.length > 0 && (
            <section>
              <SectionHead title="Agents" hint="Each agent's own folder: who it is, its runbook and what it keeps for its job." />
              <div className="grid gap-3 sm:grid-cols-2 items-start">
                {agentDirs.map((dir) => (
                  <AttachedDirectorySection
                    key={dir.id}
                    dir={dir}
                    onRemove={() => removeDirectory(dir.id)}
                    removing={removingId === dir.id}
                    loadChildren={browseFor(dir.id)}
                    onOpenFile={(f) => setEditing({ dirId: dir.id, path: f.path, name: f.name })}
                    focusPath={requestedDirId === dir.id ? focusPath : undefined}
                  />
                ))}
              </div>
            </section>
          )}

          <section>
            <SectionHead
              title="Shared folders"
              hint="Folders on this computer the agents can also read and use."
              action={
                <Button variant="secondary" size="sm" onClick={addDirectory} loading={adding} disabled={!wsId} icon={<FolderPlus className="w-4 h-4" aria-hidden="true" />}>
                  Add folder
                </Button>
              }
            />
            {attachedDirs.length === 0 ? (
              <p className="rounded-xl border border-dashed border-border-1 px-4 py-5 text-sm text-text-2 text-center">No shared folders yet.</p>
            ) : (
              <div className="space-y-3">
                {attachedDirs.map((dir) => (
                  <AttachedDirectorySection
                    key={dir.id}
                    dir={dir}
                    onRemove={() => removeDirectory(dir.id)}
                    removing={removingId === dir.id}
                    loadChildren={browseFor(dir.id)}
                    onOpenFile={(f) => setEditing({ dirId: dir.id, path: f.path, name: f.name })}
                    focusPath={requestedDirId === dir.id ? focusPath : undefined}
                  />
                ))}
              </div>
            )}
          </section>
        </div>
      </div>
      {editing && wsId && (
        <FileEditorModal
          key={`${editing.dirId}:${editing.path}`}
          workspaceId={wsId}
          dirId={editing.dirId}
          path={editing.path}
          name={editing.name}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

export function Files() {
  const [searchParams] = useSearchParams();
  return (
    <div className="flex flex-col h-full">
      <Header title="Files" />
      <div className="flex-1 min-h-0">
        <WorkspaceDirectoryPanel
          requestedDirId={searchParams.get('dir') || ''}
          requestedFile={searchParams.get('file') || undefined}
          focusPath={searchParams.get('focus') || undefined}
        />
      </div>
    </div>
  );
}
