import { useState, useEffect, useRef, useCallback } from 'react';
import { useParams, useNavigate } from 'react-router';
import { ArrowLeft, Save, Upload, Sparkles, Trash2, FolderOpen } from 'lucide-react';
import { Button } from '../components/Button';
import { Card } from '../components/Card';
import { Input, Textarea } from '../components/Input';
import { Modal } from '../components/Modal';
import { LoadingSpinner } from '../components/LoadingSpinner';
import { useToast } from '../components/Toast';
import { FolderAssign } from '../components/FolderAssign';
import { AvailabilitySelect } from '../components/AvailabilitySelect';
import { AgentConnections } from '../components/AgentConnections';
import { ModelInput } from '../components/ModelInput';
import { api, agentFiles, type AgentRole } from '../lib/api';
import { agentEngines, engineLabel, engineReady, fetchEngineInfo, useEngineModels, type EngineInfo } from '../lib/provider';

import { PRESET_AVATARS } from '../lib/avatars';

interface FileTab {
  key: string;
  label: string;
  filename: string;
  description: string;
}

const FILE_TABS: FileTab[] = [
  { key: 'soul', label: 'Soul', filename: 'SOUL.md', description: 'Who this agent is: personality, tone and values.' },
  { key: 'runbook', label: 'Runbook', filename: 'RUNBOOK.md', description: 'Its working notes: what it has learned, sources that work, how you like things done. It keeps this short.' },
  { key: 'boot', label: 'Boot', filename: 'BOOT.md', description: 'What it does first at the start of every chat.' },
];

type TopTab = 'about' | 'soul' | 'runbook' | 'boot';

export function AgentEdit() {
  const { slug } = useParams<{ slug: string }>();
  const navigate = useNavigate();
  const { toast } = useToast();
  const promptRef = useRef<HTMLTextAreaElement>(null);

  const [role, setRole] = useState<AgentRole | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [initializing, setInitializing] = useState(false);

  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [model, setModel] = useState('');
  const [provider, setProvider] = useState('');
  const [providerInfo, setProviderInfo] = useState<EngineInfo | null>(null);
  const [systemPrompt, setSystemPrompt] = useState('');
  const [folder, setFolder] = useState('');
  const [workspaceId, setWorkspaceId] = useState<string | null>(null);
  const [allFolders, setAllFolders] = useState<string[]>([]);
  // The model catalog belongs to the engine this agent will actually use.
  const availableModels = useEngineModels(provider);
  const [avatarPath, setAvatarPath] = useState('');

  // Top-level tab
  const [activeTab, setActiveTab] = useState<TopTab>('about');

  // Identity files state
  const [files, setFiles] = useState<Record<string, string>>({});
  const [fileDirty, setFileDirty] = useState<Record<string, boolean>>({});
  const [fileSaving, setFileSaving] = useState(false);

  // Delete state
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const loadFiles = useCallback(async (s: string) => {
    try {
      const data = await agentFiles.getAll(s);
      setFiles(data);
      setFileDirty({});
    } catch (e) { console.warn('loadFiles failed:', e); }
  }, []);

  useEffect(() => {
    fetchEngineInfo()
      .then(setProviderInfo)
      .catch((e) => { console.warn('loadProviderInfo failed:', e); });
  }, []);

  useEffect(() => {
    if (!slug) return;
    api.get<AgentRole[]>('/agent-roles').then(roles => {
      const folders = [...new Set(roles.map(r => r.folder).filter(Boolean))].sort();
      setAllFolders(folders);
    }).catch(() => {});
    api.get<AgentRole>(`/agent-roles/${slug}`)
      .then(data => {
        setRole(data);
        setName(data.name);
        setDescription(data.description);
        setModel(data.model);
        setProvider(data.provider || '');
        setSystemPrompt(data.system_prompt);
        setAvatarPath(data.avatar_path);
        setFolder(data.folder || '');
        setWorkspaceId(data.workspace_id ?? null);

        if (data.identity_initialized) {
          loadFiles(slug);
        }
      })
      .catch(() => {
        toast('error', 'Agent not found');
        navigate('/agents');
      })
      .finally(() => setLoading(false));
  }, [slug, toast, navigate, loadFiles]);

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
      toast('error', 'Please upload a PNG, JPEG, or WebP image');
      return;
    }
    setUploading(true);
    try {
      const formData = new FormData();
      formData.append('avatar', file);
      const csrfHeaders: Record<string, string> = {};
      const csrf = (await import('../lib/api')).getCSRFToken();
      if (csrf) csrfHeaders['X-CSRF-Token'] = csrf;
      const res = await fetch('/api/v1/agent-roles/upload-avatar', {
        method: 'POST',
        headers: csrfHeaders,
        body: formData,
        credentials: 'same-origin',
      });
      if (!res.ok) throw new Error('Upload failed');
      const data = await res.json();
      setAvatarPath(data.avatar_path);
      toast('success', 'Avatar uploaded');
    } catch (e) {
      console.warn('uploadAgentAvatar failed:', e);
      toast('error', 'Failed to upload avatar');
    } finally {
      setUploading(false);
    }
  };

  const handleFolderChange = async (newFolder: string) => {
    if (!slug) return;
    setFolder(newFolder);
    try {
      await api.put<AgentRole>(`/agent-roles/${slug}`, { folder: newFolder });
      if (newFolder && !allFolders.includes(newFolder)) {
        setAllFolders(prev => [...prev, newFolder].sort());
      }
    } catch {
      toast('error', 'Failed to update folder');
    }
  };

  const handleSave = async () => {
    if (!slug || !name.trim()) {
      toast('error', 'Name is required');
      return;
    }
    setSaving(true);
    try {
      const updated = await api.put<AgentRole>(`/agent-roles/${slug}`, {
        name: name.trim(),
        description: description.trim(),
        system_prompt: systemPrompt,
        model,
        provider,
        avatar_path: avatarPath,
        folder,
        workspace_id: workspaceId || '',
      });
      setRole(updated);
      toast('success', 'Agent saved');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to save');
    } finally {
      setSaving(false);
    }
  };

  const handleInitIdentity = async () => {
    if (!slug) return;
    setInitializing(true);
    try {
      await agentFiles.init(slug);
      const updated = await api.get<AgentRole>(`/agent-roles/${slug}`);
      setRole(updated);
      await loadFiles(slug);
      toast('success', 'Identity system initialized');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to initialize');
    } finally {
      setInitializing(false);
    }
  };

  const handleFileChange = (filename: string, content: string) => {
    setFiles(prev => ({ ...prev, [filename]: content }));
    setFileDirty(prev => ({ ...prev, [filename]: true }));
  };

  const handleFileSave = async (filename: string) => {
    if (!slug) return;
    setFileSaving(true);
    try {
      await agentFiles.update(slug, filename, files[filename] || '');
      setFileDirty(prev => ({ ...prev, [filename]: false }));
      toast('success', `${filename} saved`);
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to save file');
    } finally {
      setFileSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!slug) return;
    setDeleting(true);
    try {
      await api.delete(`/agent-roles/${slug}`);
      toast('success', 'Agent deleted');
      navigate('/agents');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to delete agent');
    } finally {
      setDeleting(false);
      setShowDeleteConfirm(false);
    }
  };

  const handlePromptKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Tab') {
      e.preventDefault();
      const ta = promptRef.current;
      if (!ta) return;
      const start = ta.selectionStart;
      const end = ta.selectionEnd;
      const fileTab = FILE_TABS.find(t => t.key === activeTab);
      const setter = !fileTab ? setSystemPrompt : (v: string) => {
        handleFileChange(fileTab.filename, v);
      };
      const currentVal = !fileTab ? systemPrompt : (files[fileTab.filename] || '');
      setter(currentVal.substring(0, start) + '  ' + currentVal.substring(end));
      requestAnimationFrame(() => {
        ta.selectionStart = ta.selectionEnd = start + 2;
      });
    }
  };

  const hasChanges = role && (
    name !== role.name ||
    description !== role.description ||
    model !== role.model ||
    provider !== (role.provider || '') ||
    systemPrompt !== role.system_prompt ||
    avatarPath !== role.avatar_path ||
    folder !== (role.folder || '') ||
    workspaceId !== (role.workspace_id ?? null)
  );

  if (loading) {
    return (
      <div className="flex flex-col h-full items-center justify-center">
        <LoadingSpinner message="Loading agent..." />
      </div>
    );
  }

  if (!role) return null;

  const isInitialized = role.identity_initialized;
  const fileTabForActive = FILE_TABS.find(t => t.key === activeTab);
  const currentFileContent = fileTabForActive ? (files[fileTabForActive.filename] || '') : '';
  const currentLineCount = currentFileContent.split('\n').length;

  // Hermes brings its own personality, memory and tools; only About applies.
  const isHermes = role.provider === 'hermes';
  const requiresInit = !isHermes && !isInitialized && activeTab !== 'about';

  const tabs: { key: TopTab; label: string; badge?: number }[] = isHermes
    ? [{ key: 'about', label: 'About' }]
    : [
        { key: 'about', label: 'About' },
        { key: 'soul', label: 'Soul' },
        { key: 'runbook', label: 'Runbook' },
        { key: 'boot', label: 'Boot' },
      ];

  return (
    <div className="flex flex-col h-full">
      {/* Top bar */}
      <div className="h-14 md:h-16 flex items-center justify-between px-4 md:px-6 border-b border-border-0 bg-surface-1/50 backdrop-blur-sm flex-shrink-0">
        <div className="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={() => navigate('/agents')}
            aria-label="Back to agents"
            className="p-2 -ml-2 rounded-lg text-text-2 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer"
          >
            <ArrowLeft className="w-5 h-5" />
          </button>
          <div className="flex items-center gap-2.5 min-w-0">
            <img src={avatarPath} alt="" className="w-7 h-7 rounded-lg flex-shrink-0" />
            <div className="min-w-0">
              <h1 className="text-sm md:text-base font-semibold text-text-0 truncate">{name || 'Untitled'}</h1>
              <p className="text-xs text-text-2 truncate">{role.is_preset ? 'Starter agent' : 'Agent'}</p>
            </div>
          </div>
        </div>
        <div className="flex items-center gap-2 flex-shrink-0">
          <Button variant="ghost" size="sm" onClick={() => navigate('/agents')}>
            Cancel
          </Button>
          <Button
            size="sm"
            onClick={handleSave}
            loading={saving}
            disabled={!hasChanges || !name.trim()}
            icon={<Save className="w-3.5 h-3.5" />}
            aria-label={hasChanges ? 'Save (unsaved changes)' : 'Save'}
          >
            Save
          </Button>
        </div>
      </div>

      {/* Tab bar */}
      <div role="tablist" aria-label="Agent sections" className="flex items-center gap-1 px-4 md:px-6 py-2 border-b border-border-0 op-scroll-x flex-shrink-0">
        {tabs.map(tab => (
          <button
            key={tab.key}
            type="button"
            role="tab"
            aria-selected={activeTab === tab.key}
            onClick={() => {
              setActiveTab(tab.key);
            }}
            className={`px-3 h-8 rounded-lg text-sm font-medium transition-colors cursor-pointer whitespace-nowrap ${
              activeTab === tab.key ? 'bg-surface-3 text-text-0' : 'text-text-2 hover:text-text-1 hover:bg-surface-2'
            }`}
          >
            <span className="flex items-center gap-1.5">
              {tab.label}
              {fileDirty[FILE_TABS.find(f => f.key === tab.key)?.filename || ''] && (
                <span className="w-1.5 h-1.5 rounded-full bg-accent-primary" />
              )}
              {tab.badge !== undefined && (
                <span className={`px-1.5 py-0.5 rounded-full text-[10px] font-semibold leading-none ${
                  activeTab === tab.key
                    ? 'bg-accent-primary/15 text-accent-primary'
                    : 'bg-surface-3 text-text-3'
                }`}>
                  {tab.badge}
                </span>
              )}
            </span>
          </button>
        ))}
      </div>

      {/* Tab content */}
      <div className="flex-1 overflow-y-auto">
        {requiresInit ? (
          <div className="p-4 md:p-6 max-w-2xl">
            <Card>
              <div className="flex flex-col items-center gap-4 py-8">
                <Sparkles className="w-8 h-8 text-accent-primary" />
                <div className="text-center">
                  <p className="text-sm font-medium text-text-0">Set up this agent's files</p>
                  <p className="text-sm text-text-2 mt-1">
                    Creates its SOUL and RUNBOOK so you can edit them here.
                  </p>
                </div>
                <Button onClick={handleInitIdentity} loading={initializing} icon={<Sparkles className="w-3.5 h-3.5" />}>
                  Set up files
                </Button>
              </div>
            </Card>
          </div>
        ) : activeTab === 'about' ? (
          <div className="p-4 md:p-6 max-w-5xl grid gap-5 lg:grid-cols-[minmax(0,1fr)_320px] items-start">
            <div className="space-y-5 min-w-0">
              <Card>
                <h3 className="text-sm font-semibold text-text-0 mb-4">Details</h3>
                <div className="space-y-4">
                  <Input label="Name" name="name" value={name} onChange={e => setName(e.target.value)} />
                  <Textarea label="Description" name="description" value={description} onChange={e => setDescription(e.target.value)} placeholder="What does this agent do?" rows={3} className="resize-none" />
                  {isHermes ? (
                    <p className="text-sm text-text-2">
                      Runs on your Hermes server. Its personality, memory and tools are set up in Hermes.
                    </p>
                  ) : (
                  <div className="grid gap-4 sm:grid-cols-2 items-start">
                    <div className="min-w-0">
                      <label htmlFor="agent-provider" className="block text-sm font-medium text-text-1 mb-1.5">Engine</label>
                      <select
                        id="agent-provider"
                        value={provider}
                        onChange={(event) => setProvider(event.target.value)}
                        className="op-field block w-full rounded-lg border border-border-1 bg-surface-2 pl-3.5 pr-9 text-sm text-text-0 focus:ring-0"
                      >
                        <option value="">
                          App default{providerInfo ? ` (${engineLabel(providerInfo.active)})` : ''}
                        </option>
                        {agentEngines(providerInfo, provider).map((id) => {
                          const ok = engineReady(providerInfo?.providers?.[id]);
                          return (
                            <option key={id} value={id} disabled={!ok}>
                              {engineLabel(id)}{ok ? '' : ' (not installed)'}
                            </option>
                          );
                        })}
                      </select>
                    </div>
                    <div className="min-w-0">
                      <label htmlFor="agent-model" className="block text-sm font-medium text-text-1 mb-1.5">Model</label>
                      <ModelInput id="agent-model" value={model} onChange={setModel} models={availableModels} />
                      <p className="mt-1.5 text-xs text-text-2">Blank uses the engine's default.</p>
                    </div>
                  </div>
                  )}
                  <div>
                    <p className="block text-sm font-medium text-text-1 mb-1.5">Folder</p>
                    <FolderAssign value={folder} folders={allFolders} onChange={handleFolderChange} />
                  </div>
                  <AvailabilitySelect value={workspaceId} onChange={setWorkspaceId} />
                </div>
              </Card>

              {slug && !isHermes && <AgentConnections slug={slug} />}
            </div>

            <div className="space-y-5 min-w-0">
              <Card>
                <h3 className="text-sm font-semibold text-text-0 mb-4">Avatar</h3>
                <div className="flex items-center gap-4 mb-4">
                  <div className="relative group flex-shrink-0">
                    <img src={avatarPath} alt="" className="w-20 h-20 rounded-2xl shadow-lg shadow-black/20" />
                    <label className="absolute inset-0 rounded-2xl bg-black/50 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity flex items-center justify-center cursor-pointer">
                      {uploading ? (
                        <div className="w-6 h-6 border-2 border-white border-t-transparent rounded-full animate-spin" />
                      ) : (
                        <Upload className="w-5 h-5 text-white" />
                      )}
                      <input type="file" accept="image/png,image/jpeg,image/webp" onChange={handleUpload} className="sr-only" aria-label="Upload your own avatar" />
                    </label>
                  </div>
                  <p className="text-xs text-text-2 leading-relaxed">Pick one below, or hover the picture to upload your own.</p>
                </div>
                <div className="max-h-60 overflow-y-auto rounded-lg border border-border-1 bg-surface-0 p-2">
                  <div className="grid grid-cols-5 gap-1.5">
                    {PRESET_AVATARS.map((path, i) => (
                      <button
                        key={path}
                        type="button"
                        onClick={() => setAvatarPath(path)}
                        aria-label={`Select avatar ${i + 1}`}
                        aria-pressed={avatarPath === path}
                        className={`aspect-square rounded-lg overflow-hidden border-2 transition-colors cursor-pointer ${
                          avatarPath === path ? 'border-accent-primary' : 'border-transparent hover:border-border-1'
                        }`}
                      >
                        <img src={path} alt="" loading="lazy" className="w-full h-full object-cover" />
                      </button>
                    ))}
                  </div>
                </div>
              </Card>

              {slug && !isHermes && (
                <Button
                  type="button"
                  variant="secondary"
                  className="w-full"
                  onClick={() => navigate(`/files?dir=${encodeURIComponent(`agent:${slug}`)}`)}
                  icon={<FolderOpen className="w-4 h-4" aria-hidden="true" />}
                >
                  Open this agent's folder
                </Button>
              )}

              <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-4 gap-y-1.5 px-1 text-xs">
                <dt className="text-text-2">ID</dt>
                <dd className="text-text-1 font-mono text-right truncate">{role.slug}</dd>
                <dt className="text-text-2">Created</dt>
                <dd className="text-text-1 text-right">{new Date(role.created_at).toLocaleDateString()}</dd>
                <dt className="text-text-2">Updated</dt>
                <dd className="text-text-1 text-right">{new Date(role.updated_at).toLocaleDateString()}</dd>
              </dl>

              <button
                type="button"
                onClick={() => setShowDeleteConfirm(true)}
                className="w-full h-10 flex items-center justify-center gap-2 rounded-lg text-sm font-medium text-red-400 border border-red-500/30 hover:bg-red-500/10 transition-colors cursor-pointer"
              >
                <Trash2 className="w-4 h-4" aria-hidden="true" />
                Delete agent
              </button>
            </div>
          </div>
        ) : fileTabForActive ? (
          <div className="p-4 md:p-6 flex flex-col" style={{ height: 'calc(var(--op-app-height, 100dvh) - 10rem)' }}>
            <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
              <p className="text-xs text-text-2">{fileTabForActive.description}</p>
              <div className="flex items-center gap-3 shrink-0">
                <span className="text-xs text-text-2 tabular-nums whitespace-nowrap">
                  {currentLineCount} lines · {currentFileContent.length} chars
                </span>
                <Button
                  size="sm"
                  onClick={() => handleFileSave(fileTabForActive.filename)}
                  loading={fileSaving}
                  disabled={!fileDirty[fileTabForActive.filename]}
                  icon={<Save className="w-3.5 h-3.5" />}
                >
                  Save
                </Button>
              </div>
            </div>
            <div className="relative flex-1 min-h-0">
              <textarea
                ref={promptRef}
                value={currentFileContent}
                onChange={e => handleFileChange(fileTabForActive.filename, e.target.value)}
                onKeyDown={handlePromptKeyDown}
                placeholder={`Edit ${fileTabForActive.filename}...`}
                className="absolute inset-0 w-full h-full rounded-lg border border-border-1 bg-surface-0 text-text-1 px-4 py-3 text-[13px] leading-relaxed font-mono placeholder:text-text-3/50 focus:border-accent-primary focus:ring-1 focus:ring-accent-primary transition-colors resize-none"
                spellCheck={false}
              />
            </div>
          </div>
        ) : null}
      </div>

      <Modal open={showDeleteConfirm} onClose={() => setShowDeleteConfirm(false)} title="Delete agent" size="sm">
        <div className="space-y-4">
          <p className="text-sm text-text-2">
            Are you sure you want to delete <span className="font-medium text-text-1">"{role?.name}"</span>? This will remove the agent from all chat threads. Previous messages from this agent will be preserved.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" onClick={() => setShowDeleteConfirm(false)}>Cancel</Button>
            <Button variant="danger" size="sm" onClick={handleDelete} loading={deleting} icon={<Trash2 className="w-3.5 h-3.5" />}>Delete</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
