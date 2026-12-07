import { useState, useRef, useEffect, useCallback, useMemo } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { markdownLinkComponents } from '../components/MarkdownLink';
import { useParams, useNavigate } from 'react-router';
import {
  Plus, MessageSquare, ArrowUp,
  ChevronDown, ChevronLeft, ChevronRight, ChevronUp, PanelLeftClose, PanelLeftOpen, PanelRightClose, PanelRightOpen, Loader2, Trash2, Pencil, Check, X,
  Minimize2, Square, Users, AlertTriangle,
  Paperclip, FileText, FolderOpen, FolderPlus, ListTodo, Bot, CircleCheck, CircleDot, Pin, Sparkles,
  Clock, CornerDownLeft, Brain,
} from 'lucide-react';
import { Header } from '../components/Header';
import { Button } from '../components/Button';
import { SearchBar } from '../components/SearchBar';
import { Modal } from '../components/Modal';
import { api, type ChatThread, type ChatMessage, type AgentRole, type StreamEvent, type WSMessage, type ThreadStats, type ThreadMember, type SubAgentTask, contextApi, type ContextFile, type ContextTree, type ContextTreeNode, type PastedImage, threadMembers } from '../lib/api';
import { todoApi, threadPins } from '../lib/api-helpers';
import { CLI_CONTEXT_LIMIT } from '../lib/provider';
import type { TodoItem, ThreadPin } from '../lib/types';
import { useToast } from '../components/Toast';
import { ProviderSwitcher } from '../components/chat/ProviderSwitcher';
import { useAuth } from '../contexts/AuthContext';
import { useWebSocket } from '../lib/useWebSocket';
import { timeAgo, getToolDetail, resolveMessageRole } from '../lib/chatUtils';
import { MessageBubble, StreamingMessage, AgentAvatar } from '../components/chat/MessageBubbles';
import { MessageThreadPanel } from '../components/chat/MessageThreadPanel';
import { SplitDivider } from '../components/chat/SplitDivider';
import { useThreadList } from '../hooks/useThreadList';
import { useStreamingState } from '../hooks/useStreamingState';
import { useAutocomplete } from '../hooks/useAutocomplete';
import { useViewToggles } from '../contexts/viewToggles';
import { activatePathInsertionTarget, clearPathInsertionTarget } from '../lib/path-insertion';

type ContextItem =
  | { kind: 'file'; file: ContextFile }
  | { kind: 'folder'; folder: ContextTreeNode; files: ContextFile[] };

const THREAD_PANEL_MIN_WIDTH = 340;
const THREAD_PANEL_MAX_WIDTH = 720;

function collectFolderFiles(node: ContextTreeNode): ContextFile[] {
  const files = [...node.files];
  for (const child of node.children) {
    files.push(...collectFolderFiles(child));
  }
  return files;
}

function buildContextItems(tree: ContextTree): ContextItem[] {
  const items: ContextItem[] = [];
  for (const folder of tree.folders) {
    const files = collectFolderFiles(folder);
    if (files.length > 0) {
      items.push({ kind: 'folder', folder, files });
      for (const file of files) {
        items.push({ kind: 'file', file });
      }
    }
  }
  for (const file of tree.files) {
    items.push({ kind: 'file', file });
  }
  return items;
}

/**
 * A message typed while the AI was still answering.
 *
 * Everything the composer held is snapshotted at queue time rather than read
 * back when it eventually sends: the composer is cleared and reused
 * immediately, so anything read later would belong to a different message.
 */
interface QueuedMessage {
  id: string;
  threadId: string;
  text: string;
  contextFiles: ContextFile[];
  attachments: File[];
  images: { image: PastedImage; preview: string }[];
  directories: string[];
}

export function Chat() {
  const { threadId: urlThreadId } = useParams<{ threadId?: string }>();
  const chatNavigate = useNavigate();
  const { user } = useAuth();
  const { toast } = useToast();
  const {
    threads, setThreads,
    threadSearch: search, setThreadSearch: setSearch,
    threadPage, setThreadPage,
    editingThread, setEditingThread,
    editTitle, setEditTitle,
    deleteTarget, setDeleteTarget,
    editInputRef,
  } = useThreadList();
  const {
    streamingText, setStreamingText, appendStreamingText,
    streamingTools, setStreamingTools,
    costInfo, setCostInfo,
    resetStreaming,
  } = useStreamingState();
  const {
    mentionOpen, setMentionOpen,
    mentionFilter, setMentionFilter,
    mentionIndex, setMentionIndex,
    mentionAnchorRef,
    contextOpen, setContextOpen,
    contextFilter, setContextFilter,
    contextIndex, setContextIndex,
    contextAnchorRef,
  } = useAutocomplete();
  const [activeThread, setActiveThread] = useState<string | null>(() => localStorage.getItem('openpaw_active_thread'));
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [threadRoot, setThreadRoot] = useState<ChatMessage | null>(null);
  const [threadPanelWidth, setThreadPanelWidth] = useState(() => {
    const stored = Number(localStorage.getItem('openpaw_thread_panel_width'));
    return stored >= THREAD_PANEL_MIN_WIDTH && stored <= THREAD_PANEL_MAX_WIDTH ? stored : 420;
  });
  useEffect(() => {
    localStorage.setItem('openpaw_thread_panel_width', String(Math.round(threadPanelWidth)));
  }, [threadPanelWidth]);
  const closeMessageThread = useCallback(() => setThreadRoot(null), []);
  const handleMessageThreadError = useCallback((message: string) => {
    toast('error', message);
  }, [toast]);
  const handleThreadReplyCountChange = useCallback((
    messageId: string,
    count: number,
    childThreadId?: string,
  ) => {
    setMessages((current) => {
      let changed = false;
      const next = current.map((message) => {
        if (message.id !== messageId) return message;
        if (
          message.thread_reply_count === count
          && message.child_thread_id === childThreadId
        ) {
          return message;
        }
        changed = true;
        return {
          ...message,
          thread_reply_count: count,
          child_thread_id: childThreadId,
        };
      });
      return changed ? next : current;
    });
    setThreadRoot((current) => {
      if (!current || current.id !== messageId) return current;
      if (
        current.thread_reply_count === count
        && current.child_thread_id === childThreadId
      ) {
        return current;
      }
      return {
        ...current,
        thread_reply_count: count,
        child_thread_id: childThreadId,
      };
    });
  }, []);
  const [input, setInput] = useState('');
  const [agent] = useState('');
  const [showThreads, setShowThreads] = useState(() => window.innerWidth >= 768);
  // Chat list + right panel visibility come from the header's view-options
  // menu so all three layout toggles live in one place.
  const { chatList, chatPanel, set: setViewToggle } = useViewToggles();
  const threadsCollapsed = !chatList;

  const chatRowRef = useRef<HTMLDivElement>(null);
  const [sending, setSending] = useState(false);
  const [thinking, setThinking] = useState(false);
  const [streamActive, setStreamActive] = useState(false);
  const [workStatus, setWorkStatus] = useState<string | null>(null);
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const pollingRef = useRef<number | null>(null);
  const messagesScrollRef = useRef<HTMLDivElement>(null);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const composerAreaRef = useRef<HTMLDivElement>(null);
  const keepMessagesPinnedRef = useRef(true);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => () => clearPathInsertionTarget('chat-composer'), []);
  const THREADS_PER_PAGE = 10;

  const [contextItems, setContextItems] = useState<ContextItem[]>([]);
  const [attachedContextFiles, setAttachedContextFiles] = useState<ContextFile[]>([]);

  // Pinned (archived) chats: the sidebar tab, the explainer modal target, and
  // the pin state of the thread currently open.
  const [threadTab, setThreadTab] = useState<'all' | 'pinned'>('all');
  const [pinTarget, setPinTarget] = useState<ChatThread | null>(null);
  const [pinning, setPinning] = useState(false);
  const [activePin, setActivePin] = useState<ThreadPin | null>(null);
  const [transcriptOpen, setTranscriptOpen] = useState(false);

  // File attachment state
  const [pendingAttachments, setPendingAttachments] = useState<File[]>([]);
  // Images pasted into the composer. Held with a local blob preview because the
  // file-serving endpoint only serves paths that already appear in a saved
  // message, so the stored URL isn't usable until after send.
  const [pastedImages, setPastedImages] = useState<{ image: PastedImage; preview: string }[]>([]);
  const [pastingImage, setPastingImage] = useState(false);
  const [attachedDirectories, setAttachedDirectories] = useState<string[]>([]);
  const attachInputRef = useRef<HTMLInputElement>(null);

  const autoResize = (el: HTMLTextAreaElement) => {
    el.style.height = 'auto';
    el.style.height = Math.min(el.scrollHeight, 350) + 'px';
  };

  const userRoles = useMemo(() => roles.filter(r => r.slug !== 'builder'), [roles]);

  const filteredMentionRoles = useMemo(() => userRoles.filter(r =>
    r.name.toLowerCase().includes(mentionFilter.toLowerCase()) ||
    r.slug.toLowerCase().includes(mentionFilter.toLowerCase())
  ), [userRoles, mentionFilter]);

  const filteredContextItems = useMemo(() => contextItems.filter(item => {
    const name = item.kind === 'file' ? item.file.name : item.folder.name;
    return name.toLowerCase().includes(contextFilter.toLowerCase());
  }), [contextItems, contextFilter]);

  // Which folder each context file lives in.
  //
  // The chat panel is ~200px wide, and rendering folders as their own header
  // rows spent a whole line on a label while pushing the files you actually
  // click further down. The folder becomes an icon on the file's own row
  // instead, named in its tooltip.
  const contextFileFolder = useMemo(() => {
    const map = new Map<string, string>();
    for (const item of contextItems) {
      if (item.kind === 'folder') {
        for (const f of item.files) map.set(f.id, item.folder.name);
      }
    }
    return map;
  }, [contextItems]);

  // Files only — folder rows are represented by the per-row icon above.
  const contextPanelFiles = useMemo(
    () => filteredContextItems.flatMap(i => (i.kind === 'file' ? [i.file] : [])),
    [filteredContextItems],
  );

  const insertMention = (role: AgentRole) => {
    const ta = textareaRef.current;
    if (!ta || mentionAnchorRef.current === null) return;
    const before = input.slice(0, mentionAnchorRef.current);
    const after = input.slice(ta.selectionStart);
    const newValue = `${before}@${role.name} ${after}`;
    setInput(newValue);
    setMentionOpen(false);
    setMentionFilter('');
    mentionAnchorRef.current = null;
    setTimeout(() => {
      const pos = before.length + role.name.length + 2;
      ta.selectionStart = pos;
      ta.selectionEnd = pos;
      ta.focus();
      autoResize(ta);
    }, 0);
  };

  const insertContextItem = (item: ContextItem) => {
    const ta = textareaRef.current;
    if (!ta || contextAnchorRef.current === null) return;
    const before = input.slice(0, contextAnchorRef.current);
    const after = input.slice(ta.selectionStart);

    if (item.kind === 'file') {
      const tag = `[[${item.file.name}]]`;
      const newValue = `${before}${tag} ${after}`;
      setInput(newValue);
      if (!attachedContextFiles.some(f => f.id === item.file.id)) {
        setAttachedContextFiles(prev => [...prev, item.file]);
      }
      setTimeout(() => {
        const pos = before.length + tag.length + 1;
        ta.selectionStart = pos;
        ta.selectionEnd = pos;
        ta.focus();
        autoResize(ta);
      }, 0);
    } else {
      const tag = `[[${item.folder.name}/]]`;
      const newValue = `${before}${tag} ${after}`;
      setInput(newValue);
      setAttachedContextFiles(prev => {
        const existingIds = new Set(prev.map(f => f.id));
        const newFiles = item.files.filter(f => !existingIds.has(f.id));
        return [...prev, ...newFiles];
      });
      setTimeout(() => {
        const pos = before.length + tag.length + 1;
        ta.selectionStart = pos;
        ta.selectionEnd = pos;
        ta.focus();
        autoResize(ta);
      }, 0);
    }

    setContextOpen(false);
    setContextFilter('');
    contextAnchorRef.current = null;
  };

  // Load context tree for !! autocomplete (files + folders)
  const loadContextItems = async () => {
    try {
      const tree = await contextApi.tree();
      if (tree) setContextItems(buildContextItems(tree));
    } catch (e) { console.warn('loadContextItems failed:', e); }
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    const value = e.target.value;
    const cursorPos = e.target.selectionStart;
    setInput(value);
    autoResize(e.target);

    // Detect @ trigger
    const textBefore = value.slice(0, cursorPos);
    const atMatch = textBefore.match(/@(\w*)$/);
    if (atMatch) {
      mentionAnchorRef.current = cursorPos - atMatch[0].length;
      setMentionFilter(atMatch[1]);
      setMentionOpen(true);
      setMentionIndex(0);
      setContextOpen(false);
    } else {
      setMentionOpen(false);
      setMentionFilter('');
      mentionAnchorRef.current = null;
    }

    // Detect !! trigger for context file insertion
    const bangMatch = textBefore.match(/!!(\w*)$/);
    if (bangMatch && !atMatch) {
      contextAnchorRef.current = cursorPos - bangMatch[0].length;
      setContextFilter(bangMatch[1]);
      setContextOpen(true);
      setContextIndex(0);
      if (contextItems.length === 0) loadContextItems();
    } else if (!bangMatch) {
      setContextOpen(false);
      setContextFilter('');
      contextAnchorRef.current = null;
    }

  };

  // Paste an image straight into the composer. Uploaded immediately so the send
  // path only has to reference a path that already exists on disk.
  const handlePaste = async (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const files = Array.from(e.clipboardData?.items ?? [])
      .filter(item => item.kind === 'file' && item.type.startsWith('image/'))
      .map(item => item.getAsFile())
      .filter((f): f is File => f !== null);
    if (files.length === 0) return;

    // Only swallow the paste once we know there is an image: pasting text into
    // the box must keep working normally.
    e.preventDefault();
    setPastingImage(true);
    try {
      for (const file of files) {
        try {
          const image = await contextApi.uploadPastedImage(file);
          setPastedImages(prev => [...prev, { image, preview: URL.createObjectURL(file) }]);
        } catch (err) {
          toast('error', err instanceof Error ? err.message : 'Could not attach that image');
        }
      }
    } finally {
      setPastingImage(false);
    }
  };

  const removePastedImage = (id: string) => {
    setPastedImages(prev => {
      const hit = prev.find(p => p.image.id === id);
      if (hit) URL.revokeObjectURL(hit.preview);
      return prev.filter(p => p.image.id !== id);
    });
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    // Context file/folder autocomplete
    if (contextOpen && filteredContextItems.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setContextIndex(i => (i + 1) % filteredContextItems.length);
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setContextIndex(i => (i - 1 + filteredContextItems.length) % filteredContextItems.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        insertContextItem(filteredContextItems[contextIndex]);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        setContextOpen(false);
        return;
      }
    }

    if (mentionOpen && filteredMentionRoles.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setMentionIndex(i => (i + 1) % filteredMentionRoles.length);
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setMentionIndex(i => (i - 1 + filteredMentionRoles.length) % filteredMentionRoles.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        insertMention(filteredMentionRoles[mentionIndex]);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        setMentionOpen(false);
        return;
      }
    }
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      sendMessage();
    }
  };

  const [activeThreadIds, setActiveThreadIds] = useState<Set<string>>(new Set());
  const [unreadThreadIds, setUnreadThreadIds] = useState<Set<string>>(new Set());
  const [threadStats, setThreadStats] = useState<ThreadStats | null>(null);
  const [compacting, setCompacting] = useState(false);
  const [showCompactConfirm, setShowCompactConfirm] = useState(false);
  const [members, setMembers] = useState<ThreadMember[]>([]);
  const showRightPanel = chatPanel;
  const setShowRightPanel = (next: boolean | ((v: boolean) => boolean)) => {
    const value = typeof next === 'function' ? next(showRightPanel) : next;
    setViewToggle('chatPanel', value);
  };
  const [rightPanelCollapsed, setRightPanelCollapsed] = useState(false);
  const [sectionAgents, setSectionAgents] = useState(true);
  const [sectionContext, setSectionContext] = useState(true);
  const [sectionTodos, setSectionTodos] = useState(false);
  const [todoLists, setTodoLists] = useState<{ id: string; name: string; color: string; total_items: number; completed_items: number }[]>([]);
  const [todoExpandedList, setTodoExpandedList] = useState<string | null>(null);
  const [todoItems, setTodoItems] = useState<Record<string, TodoItem[]>>({});
  const [routingIndicator, setRoutingIndicator] = useState<string | null>(null);
  const [activeAgentSlug, setActiveAgentSlug] = useState<string | null>(null);
  const [subAgentTasks, setSubAgentTasks] = useState<SubAgentTask[]>([]);

  // Messages typed while a turn was running, in the order they were typed.
  const [queue, setQueue] = useState<QueuedMessage[]>([]);
  const isStreaming = streamActive || streamingText.length > 0 || streamingTools.length > 0 || subAgentTasks.length > 0;
  // One flag for "a turn is in flight". `sending` only covers the POST — the AI
  // keeps working after that until the 'done' event, which is why this is the
  // same condition that swaps the send button for Stop.
  const busy = sending || thinking || isStreaming;
  // The queue is per-thread: a message typed into one chat should not land in
  // whichever chat happens to be open when the current turn ends.
  const threadQueue = useMemo(
    () => queue.filter(q => q.threadId === activeThread),
    [queue, activeThread],
  );

  const activeThreadRef = useRef(activeThread);
  activeThreadRef.current = activeThread;
  const todoExpandedListRef = useRef(todoExpandedList);
  todoExpandedListRef.current = todoExpandedList;
  const hadToolSinceLastTextRef = useRef(false);
  const loadThreadsRef = useRef<(() => Promise<void>) | undefined>(undefined);

  // Reply-in-progress fallback. While the websocket is connected, agent_status
  // and agent_completed events drive completion and nothing polls; the timer
  // only runs while the socket is down. pollTargetRef remembers what is being
  // waited on so a reconnect can do one catch-up read.
  const pollTargetRef = useRef<{ threadId: string; sentMsgId: string } | null>(null);
  const clearPollTimer = useCallback(() => {
    if (pollingRef.current) { clearInterval(pollingRef.current); pollingRef.current = null; }
  }, []);
  const stopPolling = useCallback(() => {
    pollTargetRef.current = null;
    clearPollTimer();
  }, [clearPollTimer]);

  // WebSocket handler
  const handleWSMessage = useCallback((msg: WSMessage) => {
    const payload = msg.payload;
    const threadId = payload?.thread_id as string | undefined;
    const isActiveThread = !threadId || threadId === activeThreadRef.current;

    // Thread title updated
    if (msg.type === 'thread_updated') {
      const title = payload?.title as string;
      if (threadId && title) {
        setThreads(prev => prev.map(t => t.id === threadId ? { ...t, title } : t));
      }
    }

    // Track which threads have active work (for sidebar indicators)
    if (msg.type === 'agent_status' && threadId) {
      const status = payload?.status as string;
      if (status === 'analyzing' || status === 'thinking' || status === 'spawning') {
        setActiveThreadIds(prev => { const next = new Set(prev); next.add(threadId); return next; });
      } else if (status === 'done') {
        setActiveThreadIds(prev => { const next = new Set(prev); next.delete(threadId); return next; });
        loadThreadsRef.current?.();
      }
    }

    if (msg.type === 'agent_completed' && threadId) {
      setActiveThreadIds(prev => { const next = new Set(prev); next.delete(threadId); return next; });
      loadThreadsRef.current?.();
    }

    // Thread member events
    if (msg.type === 'thread_member_joined' && threadId && threadId === activeThreadRef.current) {
      loadMembers(threadId);
    }
    if (msg.type === 'thread_member_removed' && threadId && threadId === activeThreadRef.current) {
      loadMembers(threadId);
    }

    // Live-update emoji reactions
    if (msg.type === 'message_reacted') {
      const messageId = payload?.message_id as string;
      const reactions = payload?.reactions as { emoji: string; source: string; count: number }[] | undefined;
      if (messageId) {
        setMessages(prev => {
          const updated = prev.map(m => m.id === messageId ? { ...m, reactions: reactions || [] } : m);
          const found = prev.some(m => m.id === messageId);
          if (!found) {
            console.warn('[reaction] message not found in state:', messageId, 'active:', activeThreadRef.current, 'thread:', threadId);
          }
          return updated;
        });
      }
    }

    if (msg.type === 'message_thread_updated') {
      const rootMessageId = payload?.root_message_id as string;
      const childThreadId = payload?.child_thread_id as string;
      const replyCount = Number(payload?.reply_count || 0);
      if (rootMessageId) {
        setMessages(prev => prev.map(message => message.id === rootMessageId
          ? { ...message, child_thread_id: childThreadId, thread_reply_count: replyCount }
          : message));
        setThreadRoot(current => current?.id === rootMessageId
          ? { ...current, child_thread_id: childThreadId, thread_reply_count: replyCount }
          : current);
      }
    }

    // Live-update todo lists when agents modify them
    if (msg.type === 'todo_updated') {
      loadTodoLists();
      const listId = payload?.list_id as string;
      if (listId && todoExpandedListRef.current === listId) {
        loadTodoItems(listId);
      }
    }

    // Live-update agent avatars when agents change their own avatar
    if (msg.type === 'agent_avatar_updated') {
      loadRoles();
    }

    // Track unread messages for non-active threads
    if (!isActiveThread && threadId) {
      if (msg.type === 'agent_status') {
        const status = payload?.status as string;
        if (status === 'message_saved' || status === 'done') {
          setUnreadThreadIds(prev => { const next = new Set(prev); next.add(threadId); return next; });
        }
      }
      if (msg.type === 'agent_completed') {
        setUnreadThreadIds(prev => { const next = new Set(prev); next.add(threadId); return next; });
      }
    }

    if (!isActiveThread) return;

    // Agent lifecycle status events
    if (msg.type === 'agent_status') {
      const status = payload?.status as string;
      const message = payload?.message as string;
      switch (status) {
        case 'routing': {
          const agentSlug = payload?.agent_role_slug as string;
          setRoutingIndicator(message);
          if (agentSlug) setActiveAgentSlug(agentSlug);
          setTimeout(() => setRoutingIndicator(null), 3000);
          break;
        }
        case 'compacting':
          setThinking(true);
          setWorkStatus(message || 'Auto-compacting context...');
          setRoutingIndicator(null);
          break;
        case 'analyzing':
        case 'thinking':
        case 'spawning':
          setThinking(true);
          setWorkStatus(message);
          setRoutingIndicator(null);
          break;
        case 'message_saved':
          if (threadId) loadMessages(threadId);
          break;
        case 'done':
          // Error/stop paths send only 'done'; clear teammates too or their
          // bubbles (and isStreaming) would linger.
          setSubAgentTasks([]);
          setThinking(false);
          setStreamActive(false);
          setWorkStatus(null);
          setRoutingIndicator(null);
          setActiveAgentSlug(null);
          stopPolling();
          if (threadId) { loadMessages(threadId); loadStats(threadId); }
          setTimeout(() => textareaRef.current?.focus(), 100);
          break;
      }
    }

    // Streaming events from agents
    if (msg.type === 'agent_stream' && payload?.event) {
      const event = payload.event as StreamEvent;
      const agentSlug = payload?.agent_role_slug as string;
      if (agentSlug) setActiveAgentSlug(agentSlug);
      setThinking(false);
      setStreamActive(true);
      switch (event.type) {
        case 'text_delta':
          if (event.text) {
            const needsSep = hadToolSinceLastTextRef.current;
            hadToolSinceLastTextRef.current = false;
            appendStreamingText(event.text, needsSep);
          }
          break;
        case 'tool_start':
          if (event.tool_name) {
            const detail = event.tool_input ? getToolDetail(event.tool_name!, event.tool_input) : '';
            const toolId = event.tool_id || `tool-${Date.now()}`;
            setStreamingTools(prev => {
              const existing = prev.findIndex(t => t.id === toolId);
              if (existing >= 0) {
                return prev.map((t, i) => i === existing ? { ...t, done: false, detail: detail || t.detail } : t);
              }
              return [...prev, { name: event.tool_name!, id: toolId, done: false, detail }];
            });
          }
          break;
        case 'tool_end':
          hadToolSinceLastTextRef.current = true;
          setStreamingTools(prev => prev.map(t => {
            if (event.tool_id && t.id === event.tool_id) return { ...t, done: true };
            if (!event.tool_id && t.name === event.tool_name && !t.done) return { ...t, done: true };
            return t;
          }));
          break;
        case 'result':
          if (event.total_cost_usd) {
            setCostInfo({
              total_cost_usd: event.total_cost_usd,
              usage: event.usage,
              num_turns: event.num_turns,
            });
          }
          break;
      }
    }

    // Sub-agent delegation events
    if (msg.type === 'subagent_status') {
      const status = payload?.status as string;
      const subagentId = payload?.subagent_id as string;

      if (status === 'started' && subagentId) {
        setSubAgentTasks(prev => [...prev, {
          subagent_id: subagentId,
          agent_slug: payload?.agent_slug as string || '',
          agent_name: payload?.agent_name as string || '',
          task_summary: payload?.task_summary as string || '',
          status: 'started',
        }]);
      } else if ((status === 'completed' || status === 'failed') && subagentId) {
        setSubAgentTasks(prev => prev.map(t =>
          t.subagent_id === subagentId
            ? {
                ...t,
                status: status as 'completed' | 'failed',
                result_preview: (payload?.result_preview as string) || t.streaming_text || '',
                cost_usd: (payload?.cost_usd as number) || 0,
                message_id: (payload?.message_id as string) || undefined,
              }
            : t
        ));
      }
    }

    if (msg.type === 'subagent_stream') {
      const subagentId = payload?.subagent_id as string;
      const text = payload?.text as string;
      if (subagentId && text) {
        setSubAgentTasks(prev => prev.map(t =>
          t.subagent_id === subagentId
            ? { ...t, streaming_text: (t.streaming_text || '') + text }
            : t
        ));
      }
    }

    if (msg.type === 'agent_completed') {
      resetStreaming();
      setStreamActive(false);
      setSubAgentTasks([]);
      setThinking(false);
      setWorkStatus(null);
      setRoutingIndicator(null);
      setActiveAgentSlug(null);
      stopPolling();
      if (threadId) {
        loadMessages(threadId);
        loadStats(threadId);
      }
      setTimeout(() => textareaRef.current?.focus(), 100);
    }
  }, [resetStreaming, setCostInfo, appendStreamingText, setStreamingTools, setThreads, stopPolling]);

  const { connected: wsConnected } = useWebSocket({
    onMessage: handleWSMessage,
    enabled: true,
  });

  useEffect(() => {
    const init = async () => {
      try {
        const data = await api.get<ChatThread[]>('/chat/threads');
        const list = data || [];
        setThreads(list);
        // Clear stale activeThread from localStorage if thread no longer exists
        const stored = localStorage.getItem('openpaw_active_thread');
        if (stored && !list.some(t => t.id === stored)) {
          setActiveThread(null);
        }
        initActiveThreadIds();
      } catch (e) { console.warn('loadThreads init failed:', e); setThreads([]); setActiveThread(null); }
      loadRoles();
      loadContextItems();
      loadTodoLists();
    };
    init();
  }, [setThreads]);

  // Open thread from URL param (e.g. /chat/:threadId from notification click)
  useEffect(() => {
    if (urlThreadId && urlThreadId !== activeThread) {
      setActiveThread(urlThreadId);
      chatNavigate('/chat', { replace: true });
    }
  }, [urlThreadId]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    // Clear all transient streaming/thinking state when switching threads
    resetStreaming();
    setStreamActive(false);
    setSubAgentTasks([]);
    setThinking(false);
    setWorkStatus(null);
    hadToolSinceLastTextRef.current = false;
    stopPolling();

    setRoutingIndicator(null);
    setActiveAgentSlug(null);
    setThreadRoot(null);

    if (activeThread) {
      // Clear unread indicator when switching to a thread
      setUnreadThreadIds(prev => {
        if (!prev.has(activeThread)) return prev;
        const next = new Set(prev); next.delete(activeThread); return next;
      });

      // Immediately clear stale sidebar indicator; status check / WebSocket will restore if truly active
      setActiveThreadIds(prev => {
        if (!prev.has(activeThread)) return prev;
        const next = new Set(prev); next.delete(activeThread); return next;
      });

      localStorage.setItem('openpaw_active_thread', activeThread);
      loadMessages(activeThread);
      loadStats(activeThread);
      loadMembers(activeThread);
      // Pin state decides whether this thread renders as a read-only archive.
      setTranscriptOpen(false);
      threadPins.get(activeThread)
        .then(p => setActivePin(p.pinned ? p : null))
        .catch(() => setActivePin(null));

      // Recover streaming state if agent is mid-stream
      api.get<{ active: boolean; stream_state?: { text: string; tools: { name: string; id: string; done: boolean; detail?: string }[]; agent_slug: string; active: boolean } }>(`/chat/threads/${activeThread}/status`).then(status => {
        if (status.stream_state && status.stream_state.active) {
          const ss = status.stream_state;
          if (ss.text) setStreamingText(ss.text);
          if (ss.agent_slug) setActiveAgentSlug(ss.agent_slug);
          if (ss.tools && ss.tools.length > 0) {
            setStreamingTools(ss.tools.map(t => ({ name: t.name, id: t.id, done: t.done, detail: t.detail || '' })));
          }
          setStreamActive(true);
          setThinking(false);
          setWorkStatus(null);
          setActiveThreadIds(prev => { const next = new Set(prev); next.add(activeThread!); return next; });
        } else if (status.active) {
          setThinking(true);
          setWorkStatus('Working...');
          setActiveThreadIds(prev => { const next = new Set(prev); next.add(activeThread!); return next; });
        }
      }).catch((e) => { console.warn('recoverStreamState failed:', e); });

      setTimeout(() => textareaRef.current?.focus(), 100);
    } else {
      localStorage.removeItem('openpaw_active_thread');
      setMessages([]);
      setThreadStats(null);
      setMembers([]);
    }
  }, [activeThread, resetStreaming, setStreamingText, setStreamingTools, stopPolling]);

  // Persist the composer draft per-thread so navigating away and back (which
  // unmounts this page) keeps whatever you'd typed. Restore on thread change,
  // save on edit, clear on send/empty.
  const draftHydratedRef = useRef(false);
  useEffect(() => {
    draftHydratedRef.current = false; // skip the persist triggered by this restore
    setInput(localStorage.getItem(`openpaw_chat_draft_${activeThread ?? 'new'}`) ?? '');
  }, [activeThread]);
  useEffect(() => {
    if (!draftHydratedRef.current) { draftHydratedRef.current = true; return; }
    const key = `openpaw_chat_draft_${activeThread ?? 'new'}`;
    if (input) localStorage.setItem(key, input);
    else localStorage.removeItem(key);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [input]);

  const scrollTimeoutRef = useRef<number>(0);
  useEffect(() => {
    keepMessagesPinnedRef.current = true;
  }, [activeThread]);

  useEffect(() => {
    if (!scrollTimeoutRef.current) {
      scrollTimeoutRef.current = window.setTimeout(() => {
        messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
        scrollTimeoutRef.current = 0;
      }, 150);
    }
  }, [messages, streamingText]);

  // The composer is a real flex child, so queued messages,
  // attachments, and a growing draft all reserve their own height. When that
  // height changes, keep the latest message visible only if the user was
  // already reading at the bottom; do not yank someone away from older text.
  useEffect(() => {
    const composer = composerAreaRef.current;
    if (!composer || typeof ResizeObserver === 'undefined') return;

    const observer = new ResizeObserver(() => {
      if (!keepMessagesPinnedRef.current) return;
      requestAnimationFrame(() => {
        const scroller = messagesScrollRef.current;
        if (scroller) scroller.scrollTop = scroller.scrollHeight;
      });
    });
    observer.observe(composer);
    return () => observer.disconnect();
  }, [activeThread, activePin?.pinned]);

  const initActiveThreadIds = async () => {
    try {
      const data = await api.get<{ active_thread_ids: string[] }>('/chat/threads/active');
      const candidates = data.active_thread_ids || [];
      if (candidates.length === 0) { setActiveThreadIds(new Set()); return; }
      const verified = new Set<string>();
      await Promise.all(candidates.map(async (id) => {
        try {
          const status = await api.get<{ active: boolean; stream_state?: { active: boolean } }>(`/chat/threads/${id}/status`);
          if (status.active || status.stream_state?.active) verified.add(id);
        } catch { /* thread may not exist */ }
      }));
      setActiveThreadIds(verified);
    } catch (e) { console.warn('initActiveThreadIds failed:', e); }
  };

  const loadThreads = async () => {
    try {
      const data = await api.get<ChatThread[]>('/chat/threads');
      const list = data || [];
      setThreads(list);
      if (activeThread && !list.some(t => t.id === activeThread)) {
        setActiveThread(null);
      }
      initActiveThreadIds();
    } catch (e) { console.warn('loadThreads failed:', e); setThreads([]); }
  };
  loadThreadsRef.current = loadThreads;
  const loadMessages = async (threadId: string) => { try { const data = await api.getFresh<ChatMessage[]>(`/chat/threads/${threadId}/messages`); setMessages(data || []); } catch (e) { console.warn('loadMessages failed:', e); setMessages([]); } };
  const loadStats = async (threadId: string) => { try { const data = await api.get<ThreadStats>(`/chat/threads/${threadId}/stats`); setThreadStats(data); } catch (e) { console.warn('loadStats failed:', e); setThreadStats(null); } };
  const loadRoles = async () => { try { const data = await api.get<AgentRole[]>('/agent-roles?enabled=true'); setRoles(data || []); } catch (e) { console.warn('loadRoles failed:', e); setRoles([]); } };
  const loadMembers = async (threadId: string) => { try { const data = await threadMembers.list(threadId); setMembers(data || []); } catch (e) { console.warn('loadMembers failed:', e); setMembers([]); } };
  const removeMember = async (slug: string) => {
    if (!activeThread) return;
    try { await threadMembers.remove(activeThread, slug); loadMembers(activeThread); } catch (e) { console.warn('removeMember failed:', e); }
  };
  const handleReaction = async (messageId: string, emoji: string) => {
    try {
      const data = await api.post<{ message_id: string; reactions: { emoji: string; source: string; count: number }[] }>(`/chat/messages/${messageId}/reactions`, { emoji });
      setMessages(prev => prev.map(m => m.id === messageId ? { ...m, reactions: data.reactions } : m));
    } catch (e) { console.warn('handleReaction failed:', e); }
  };

  const loadTodoLists = async () => {
    try {
      const data = await todoApi.summary();
      setTodoLists(data || []);
    } catch { setTodoLists([]); }
  };

  const loadTodoItems = async (listId: string) => {
    try {
      const data = await todoApi.listItems(listId);
      setTodoItems(prev => ({ ...prev, [listId]: data || [] }));
    } catch { /* ignore */ }
  };

  const toggleTodoItem = async (listId: string, itemId: string) => {
    try {
      await todoApi.toggleItem(listId, itemId);
      loadTodoItems(listId);
      loadTodoLists();
    } catch { /* ignore */ }
  };

  const createThread = async () => {
    try {
      const thread = await api.post<ChatThread>('/chat/threads', { agent });
      setThreads(prev => [thread, ...prev]);
      setActiveThread(thread.id);
      setMessages([]);
      setShowThreads(false);
    } catch (err) { toast('error', err instanceof Error ? err.message : 'Failed to create thread'); }
  };


  useEffect(() => {
    const requested = () => {
      if (sessionStorage.getItem('openpaw_new_chat_requested') !== 'true') return;
      sessionStorage.removeItem('openpaw_new_chat_requested');
      void createThread();
    };
    requested();
    window.addEventListener('openpaw:new-chat', requested);
    return () => window.removeEventListener('openpaw:new-chat', requested);
    // createThread intentionally uses the current selected agent.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const finishTurn = (threadId: string) => {
    resetStreaming();
    setStreamActive(false);
    setSubAgentTasks([]);
    setThinking(false);
    setWorkStatus(null);
    setRoutingIndicator(null);
    setActiveAgentSlug(null);
    setActiveThreadIds(prev => { const next = new Set(prev); next.delete(threadId); return next; });
    stopPolling();
  };

  const pollTick = async (threadId: string, sentMsgId: string) => {
    try {
      const [msgs, status] = await Promise.all([
        api.get<ChatMessage[]>(`/chat/threads/${threadId}/messages`),
        api.get<{ active: boolean }>(`/chat/threads/${threadId}/status`),
      ]);
      const latest = msgs || [];
      setMessages(latest);

      const hasAssistantReply = latest.some(m => m.role === 'assistant' && m.id !== sentMsgId);

      if (status.active) {
        setWorkStatus('Processing...');
        setThinking(true);
      } else if (hasAssistantReply) {
        finishTurn(threadId);
        loadThreads();
      } else {
        setWorkStatus(null);
        setThinking(true);
      }
    } catch (e) { console.warn('polling tick failed:', e); }
  };

  const runPollTimer = (threadId: string, sentMsgId: string) => {
    clearPollTimer();
    let ticks = 0;
    pollingRef.current = window.setInterval(() => {
      ticks++;
      // ~30 minutes at 2.5s: give up rather than poll forever.
      if (ticks > 720) { finishTurn(threadId); return; }
      void pollTick(threadId, sentMsgId);
    }, 2500);
  };

  const startPolling = (threadId: string, sentMsgId: string) => {
    pollTargetRef.current = { threadId, sentMsgId };
    if (!wsConnected) runPollTimer(threadId, sentMsgId);
    else clearPollTimer();
  };

  useEffect(() => {
    const target = pollTargetRef.current;
    if (!target) return;
    if (wsConnected) {
      clearPollTimer();
      // Events may have been missed while disconnected.
      void pollTick(target.threadId, target.sentMsgId);
    } else if (!pollingRef.current) {
      runPollTimer(target.threadId, target.sentMsgId);
    }
  }, [wsConnected]); // eslint-disable-line react-hooks/exhaustive-deps

  // On load: check if active thread has ongoing work and resume polling
  useEffect(() => {
    if (!activeThread) return;
    const checkOngoing = async () => {
      try {
        const status = await api.get<{ active: boolean }>(`/chat/threads/${activeThread}/status`);
        if (status.active) {
          setThinking(true);
          setWorkStatus('Processing...');
          setActiveThreadIds(prev => { const next = new Set(prev); next.add(activeThread); return next; });
          startPolling(activeThread, '');
        }
      } catch (e) { console.warn('checkOngoing failed:', e); }
    };
    checkOngoing();
    return () => stopPolling();
  }, [activeThread]); // eslint-disable-line react-hooks/exhaustive-deps

  /**
   * Empty the composer into a self-contained message.
   *
   * Clearing here rather than inside the send is what makes queueing work: the
   * composer is free the instant you hit Enter, whether the message goes out
   * now or waits its turn.
   */
  const takeComposerSnapshot = (): QueuedMessage | null => {
    if (!input.trim() || !activeThread) return null;
    const snapshot: QueuedMessage = {
      id: `q-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
      threadId: activeThread,
      text: input.trim(),
      contextFiles: attachedContextFiles,
      attachments: pendingAttachments,
      images: pastedImages,
      directories: attachedDirectories,
    };
    setInput('');
    setAttachedContextFiles([]);
    setPendingAttachments([]);
    setPastedImages([]);
    setAttachedDirectories([]);
    if (textareaRef.current) { textareaRef.current.style.height = 'auto'; }
    return snapshot;
  };

  const deliverMessage = async (msg: QueuedMessage) => {
    const typed = msg.text;
    const threadId = msg.threadId;
    const isFirstMessage = messages.length === 0;

    const ctxFiles = msg.contextFiles;
    const attachFiles = msg.attachments;
    const images = msg.images;
    const dirs = msg.directories;
    const hasAttachments = ctxFiles.length > 0 || attachFiles.length > 0 || dirs.length > 0 || images.length > 0;

    // Reset streaming state
    resetStreaming();
    setStreamActive(false);
    setSubAgentTasks([]);
    setRoutingIndicator(null);
    hadToolSinceLastTextRef.current = false;

    // Surface the pending state IMMEDIATELY — reading a large attached context
    // file can take a while and must not look frozen. Setting these before the
    // first await also closes the queue-drain window: the drain effect sees the
    // turn as busy again on the very next render.
    setSending(true); setThinking(true);
    setWorkStatus(hasAttachments ? 'Reading attached files…' : 'Preparing response...');

    // Optimistic user bubble (typed text; replaced by the saved message below).
    const tempId = `temp-${Date.now()}`;
    setMessages(prev => [...prev, { id: tempId, thread_id: threadId, role: 'user', content: typed, agent_role_slug: agent, cost_usd: 0, input_tokens: 0, output_tokens: 0, created_at: new Date().toISOString() }]);

    // Assemble the full message: typed text + attached context/files/directories.
    let content = typed;

    if (ctxFiles.length > 0) {
      const contextParts: string[] = [];
      for (const cf of ctxFiles) {
        try {
          const result = await contextApi.getFile(cf.id);
          if (result.content) {
            contextParts.push(`\n\n---\n**Context: ${cf.name}**\n${result.content}`);
          }
        } catch (e) { console.warn('fetchContextFile failed:', e); }
      }
      if (contextParts.length > 0) content += contextParts.join('');
    }

    if (attachFiles.length > 0) {
      const attachParts: string[] = [];
      for (const file of attachFiles) {
        if (file.type.startsWith('text/') || file.type === 'application/json') {
          try {
            const text = await file.text();
            attachParts.push(`\n\n---\n**Attached: ${file.name}**\n${text}`);
          } catch (e) { console.warn('readAttachmentText failed:', e); }
        } else if (file.type.startsWith('image/')) {
          attachParts.push(`\n\n[Attached image: ${file.name}]`);
        } else {
          attachParts.push(`\n\n[Attached file: ${file.name} (${file.type})]`);
        }
      }
      if (attachParts.length > 0) content += attachParts.join('');
    }

    if (dirs.length > 0) {
      content += dirs.map(d => `\n\n---\n**Directory: ${d}**`).join('');
    }

    // Markdown *link* syntax, not image syntax: the chat renderer turns a link
    // whose href is an on-disk image path into an inline preview, and the same
    // text gives the agent a real path it can read — which is what makes this
    // work identically for every CLI engine.
    if (images.length > 0) {
      content += '\n\n---\n**Pasted image(s)** — read them from disk at these paths:';
      content += images.map(({ image }) => `\n\n[${image.name}](${image.path})`).join('');
    }

    // Reflect the assembled content in the optimistic bubble now that reads are done.
    if (content !== typed) {
      setMessages(prev => prev.map(m => m.id === tempId ? { ...m, content } : m));
    }
    setWorkStatus('Preparing response...');

    try {
      const saved = await api.post<ChatMessage>(`/chat/threads/${threadId}/messages`, { content, agent_role_slug: agent });
      setMessages(prev => prev.map(m => m.id === tempId ? saved : m));
      setSending(false);
      startPolling(threadId, saved.id);
      if (isFirstMessage) {
        setTimeout(() => loadThreads(), 5000);
      }
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to send message');
      setSending(false);
      setThinking(false);
    }
  };

  const sendMessage = () => {
    const msg = takeComposerSnapshot();
    if (!msg) return;
    // A turn already running doesn't block the composer any more — the message
    // lines up instead. Queue rather than send whenever anything is in flight.
    if (busy) {
      setQueue(prev => [...prev, msg]);
      return;
    }
    deliverMessage(msg);
  };

  // Drain one queued message per completed turn.
  //
  // Deliberately one at a time: the point of a queue is that each message is
  // answered in the context the previous answer created, which sending them
  // together would destroy. `deliverMessage` marks the turn busy synchronously,
  // so this effect re-runs and stops rather than racing through the rest.
  useEffect(() => {
    if (busy || !activeThread) return;
    const next = queue.find(q => q.threadId === activeThread);
    if (!next) return;
    setQueue(prev => prev.filter(q => q.id !== next.id));
    deliverMessage(next);
  }, [busy, activeThread, queue]); // eslint-disable-line react-hooks/exhaustive-deps

  const pinThread = async (thread: ChatThread) => {
    setPinning(true);
    try {
      const result = await threadPins.pin(thread.id);
      setThreads(prev => prev.map(t => t.id === thread.id ? { ...t, pinned: true } : t));
      if (activeThread === thread.id) {
        setActivePin({ pinned: true, pin_summary: result.pin_summary });
      }
      setPinTarget(null);
      toast('success', 'Chat pinned and summarised');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to pin chat');
    } finally {
      setPinning(false);
    }
  };

  const unpinThread = async (thread: ChatThread) => {
    try {
      await threadPins.unpin(thread.id);
      setThreads(prev => prev.map(t => t.id === thread.id ? { ...t, pinned: false } : t));
      if (activeThread === thread.id) setActivePin(null);
      toast('success', 'Chat unpinned — you can continue it now');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Failed to unpin chat');
    }
  };

  const renameThread = async (threadId: string, title: string) => {
    if (!title.trim()) { setEditingThread(null); return; }
    try {
      await api.put(`/chat/threads/${threadId}`, { title: title.trim() });
      setThreads(prev => prev.map(t => t.id === threadId ? { ...t, title: title.trim() } : t));
    } catch (err) { toast('error', err instanceof Error ? err.message : 'Failed to rename thread'); }
    setEditingThread(null);
  };

  const startEditing = (thread: ChatThread) => {
    setEditingThread(thread.id);
    setEditTitle(thread.title);
    setTimeout(() => editInputRef.current?.focus(), 0);
  };

  const deleteThread = async (thread: ChatThread) => {
    try {
      await api.delete(`/chat/threads/${thread.id}`);
      setThreads(prev => prev.filter(t => t.id !== thread.id));
      setQueue(prev => prev.filter(q => q.threadId !== thread.id));
      if (activeThread === thread.id) {
        setActiveThread(null);
        setMessages([]);
      }
      setDeleteTarget(null);
      toast('success', 'Chat deleted');
    } catch (err) { toast('error', err instanceof Error ? err.message : 'Failed to delete thread'); }
  };

  const compactThread = async () => {
    if (!activeThread) return;
    setCompacting(true);
    setShowCompactConfirm(false);
    try {
      await api.post(`/chat/threads/${activeThread}/compact`);
      await loadMessages(activeThread);
      await loadStats(activeThread);
      toast('success', 'Chat compacted');
    } catch (err) {
      toast('error', err instanceof Error ? err.message : 'Compaction failed');
    } finally {
      setCompacting(false);
    }
  };

  const stopThread = async () => {
    if (!activeThread) return;
    try {
      await api.post(`/chat/threads/${activeThread}/stop`);
    } catch (e) { console.warn('stopThread failed:', e); }
  };

  const filteredThreads = threads.filter(t =>
    t?.title?.toLowerCase().includes(search.toLowerCase()) &&
    (threadTab === 'pinned' ? !!t.pinned : !t.pinned)
  );
  const totalPages = Math.max(1, Math.ceil(filteredThreads.length / THREADS_PER_PAGE));
  const clampedPage = Math.min(threadPage, totalPages);
  const pagedThreads = filteredThreads.slice((clampedPage - 1) * THREADS_PER_PAGE, clampedPage * THREADS_PER_PAGE);
  const activeRole = roles.find(r => r.slug === agent);
  // Who is currently working. activeAgentSlug only arrives once the status
  // recovery request lands, which is a few seconds after re-opening an
  // in-progress chat — until then the last assistant message names the same
  // agent, so use it rather than falling back to the default agent and visibly
  // swapping the avatar and name once the real answer shows up.
  const lastAssistantSlug = useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (m.role === 'assistant' && m.agent_role_slug) return m.agent_role_slug;
    }
    return '';
  }, [messages]);
  const thinkingRole =
    (activeAgentSlug ? resolveMessageRole(roles, activeAgentSlug) : null) ??
    (lastAssistantSlug ? resolveMessageRole(roles, lastAssistantSlug) : null) ??
    activeRole;
  // Every engine is a local CLI: no per-token cost, 1M context window.
  const ctxLimit = CLI_CONTEXT_LIMIT;
  const ctxUsed = threadStats?.context_used_tokens ?? 0;
  const ctxPct = ctxLimit > 0 ? ctxUsed / ctxLimit : 0;

  return (
    <div className="flex flex-col h-full">
      <Header title="Chat"
        actions={
          <>
            {/* Desktop pane visibility is driven by the header's view-options
                menu. The buttons below are the mobile-only drawer controls. */}
            <button onClick={() => setShowThreads(!showThreads)} className="md:hidden p-2 rounded-lg text-text-2 hover:bg-surface-2 transition-colors cursor-pointer" aria-label={showThreads ? 'Hide chat threads' : 'Show chat threads'}>
              {showThreads ? <PanelLeftClose className="w-5 h-5" aria-hidden="true" /> : <PanelLeftOpen className="w-5 h-5" aria-hidden="true" />}
            </button>
            {activeThread && (
              <button onClick={() => setShowRightPanel(!showRightPanel)} className="md:hidden p-2 rounded-lg text-text-2 hover:bg-surface-2 transition-colors cursor-pointer" aria-label={showRightPanel ? 'Hide panel' : 'Show panel'}>
                {showRightPanel ? <PanelRightClose className="w-5 h-5" aria-hidden="true" /> : <PanelRightOpen className="w-5 h-5" aria-hidden="true" />}
              </button>
            )}
          </>
        }
      />
      <div ref={chatRowRef} className="flex flex-1 overflow-hidden relative">
        <div className={`${showThreads ? 'translate-x-0' : '-translate-x-full md:translate-x-0'} ${threadsCollapsed ? 'md:w-0 md:border-r-0' : 'md:w-72 md:border-r'} absolute md:relative z-30 w-[85vw] max-w-72 h-full flex flex-col overflow-hidden border-r border-border-0 bg-surface-1 transition-all duration-200`}>
          <div className="p-3 space-y-2">
            <Button onClick={createThread} icon={<Plus className="w-4 h-4" />} className="w-full" size="sm">New Chat</Button>
            <SearchBar value={search} onChange={(v) => { setSearch(v); setThreadPage(1); }} placeholder="Search chats..." />
            <div className="flex items-center gap-1 rounded-lg bg-surface-2 p-0.5" role="tablist">
              {([['all', 'All Chats'], ['pinned', 'Pinned']] as const).map(([key, label]) => (
                <button
                  key={key}
                  role="tab"
                  aria-selected={threadTab === key}
                  onClick={() => { setThreadTab(key); setThreadPage(1); }}
                  className={`flex-1 px-2 py-1 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                    threadTab === key ? 'bg-surface-0 text-text-0 shadow-sm' : 'text-text-3 hover:text-text-1'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
          <div className="flex-1 overflow-y-auto px-2 pb-2 space-y-0.5">
            {pagedThreads.length === 0 ? (
              <div className="text-center py-8 text-sm text-text-3">No chats yet</div>
            ) : pagedThreads.map(thread => (
              <div key={thread.id} aria-current={activeThread === thread.id ? 'true' : undefined} className={`group relative rounded-lg transition-colors ${activeThread === thread.id ? 'bg-accent-muted text-accent-text' : unreadThreadIds.has(thread.id) && !activeThreadIds.has(thread.id) ? 'bg-accent-primary/5 text-text-0 hover:bg-accent-primary/10' : 'text-text-1 hover:bg-surface-2'}`}>
                {editingThread === thread.id ? (
                  <div className="flex items-center gap-1 px-2 py-2">
                    <input
                      ref={editInputRef}
                      value={editTitle}
                      onChange={e => setEditTitle(e.target.value)}
                      onKeyDown={e => {
                        if (e.key === 'Enter') renameThread(thread.id, editTitle);
                        if (e.key === 'Escape') setEditingThread(null);
                      }}
                      className="flex-1 min-w-0 px-2 py-1 rounded text-sm bg-surface-2 border border-border-1 text-text-0 focus:outline-none focus:ring-1 focus:ring-accent-primary"
                    />
                    <button onClick={() => renameThread(thread.id, editTitle)} className="p-1 rounded text-emerald-400 hover:bg-emerald-500/10 cursor-pointer" aria-label="Confirm rename"><Check className="w-3.5 h-3.5" aria-hidden="true" /></button>
                    <button onClick={() => setEditingThread(null)} className="p-1 rounded text-text-3 hover:bg-surface-3 cursor-pointer" aria-label="Cancel rename"><X className="w-3.5 h-3.5" aria-hidden="true" /></button>
                  </div>
                ) : (
                  <>
                    <button onClick={() => { setActiveThread(thread.id); setShowThreads(false); }}
                      className="w-full text-left px-3 py-2.5 cursor-pointer pr-16">
                      <div className="flex items-center gap-2">
                        {activeThreadIds.has(thread.id) ? (
                          <Loader2 className="w-4 h-4 flex-shrink-0 text-accent-primary animate-spin" />
                        ) : unreadThreadIds.has(thread.id) && activeThread !== thread.id ? (
                          <span className="w-2 h-2 flex-shrink-0 rounded-full bg-accent-primary" />
                        ) : null}
                        <span className="text-sm font-medium truncate">{thread.title}</span>
                      </div>
                      <p className="text-xs text-text-3 mt-0.5">
                        {activeThreadIds.has(thread.id)
                          ? <span className="text-accent-primary">Working...</span>
                          : unreadThreadIds.has(thread.id) && activeThread !== thread.id
                          ? <span className="text-accent-primary/70">New messages</span>
                          : <>
                              <span className="inline-flex items-center gap-1.5">
                                {timeAgo(thread.updated_at)}
                                {/* Dreaming reads but does not archive the chat.
                                    Keep this quiet metadata beside the date instead
                                    of competing with the conversation title. */}
                                {thread.dreamed && (
                                  <span
                                    className="inline-flex flex-shrink-0 text-text-3"
                                    title={thread.dreamed_at ? `Scanned for memory ${timeAgo(thread.dreamed_at)}` : 'Scanned for memory'}
                                    aria-label="Scanned for memory"
                                  >
                                    <Brain className="w-3.5 h-3.5" aria-hidden="true" />
                                  </span>
                                )}
                              </span>
                              {thread.total_cost_usd > 0 && <span className="ml-2 text-text-3/70">${thread.total_cost_usd < 0.01 ? thread.total_cost_usd.toFixed(4) : thread.total_cost_usd.toFixed(2)}</span>}
                            </>
                        }
                      </p>
                    </button>
                    <div className="absolute right-1.5 top-1/2 -translate-y-1/2 flex items-center gap-0.5 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-all">
                      <button
                        onClick={(e) => { e.stopPropagation(); startEditing(thread); }}
                        className="p-1.5 rounded-md text-text-3 hover:text-text-1 hover:bg-surface-3 cursor-pointer focus:opacity-100"
                        aria-label="Rename thread"
                      >
                        <Pencil className="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                      <button
                        onClick={(e) => { e.stopPropagation(); if (thread.pinned) { unpinThread(thread); } else { setPinTarget(thread); } }}
                        className={`p-1.5 rounded-md cursor-pointer focus:opacity-100 ${thread.pinned ? 'text-accent-primary hover:bg-accent-muted' : 'text-text-3 hover:text-text-1 hover:bg-surface-3'}`}
                        aria-label={thread.pinned ? 'Unpin chat' : 'Pin chat'}
                        title={thread.pinned ? 'Unpin — makes this chat editable again' : 'Pin — archive this chat with a summary'}
                      >
                        <Pin className={`w-3.5 h-3.5 ${thread.pinned ? 'fill-current' : ''}`} aria-hidden="true" />
                      </button>
                      <button
                        onClick={(e) => { e.stopPropagation(); setDeleteTarget(thread); }}
                        className="p-1.5 rounded-md text-text-3 hover:text-red-400 hover:bg-red-500/10 cursor-pointer focus:opacity-100"
                        aria-label="Delete thread"
                      >
                        <Trash2 className="w-3.5 h-3.5" aria-hidden="true" />
                      </button>
                    </div>
                  </>
                )}
              </div>
            ))}
          </div>
          <div className="flex items-center justify-between px-4 py-2 border-t border-border-0">
            <button
              onClick={() => setThreadPage(p => Math.max(1, p - 1))}
              disabled={clampedPage <= 1}
              className="p-1 rounded-md text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-30 disabled:cursor-not-allowed"
              aria-label="Previous page"
            >
              <ChevronLeft className="w-4 h-4" aria-hidden="true" />
            </button>
            <span className="text-[11px] text-text-3 tabular-nums">
              {clampedPage} / {totalPages}
            </span>
            <button
              onClick={() => setThreadPage(p => Math.min(totalPages, p + 1))}
              disabled={clampedPage >= totalPages}
              className="p-1 rounded-md text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-30 disabled:cursor-not-allowed"
              aria-label="Next page"
            >
              <ChevronRight className="w-4 h-4" aria-hidden="true" />
            </button>
          </div>
        </div>
        {showThreads && <div className="md:hidden fixed inset-0 bg-black/40 z-20" onClick={() => setShowThreads(false)} />}
        <div className="flex-1 min-w-0 flex flex-col overflow-hidden relative">
          {activeThread ? (
            <>
              {threadStats && threadStats.message_count > 0 && (
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 md:px-4 py-1.5 border-b border-border-0 bg-surface-1/80 text-[11px] text-text-3">
                  {/* The lifetime token total and the context meter used to sit
                      here. Two unrelated numbers side by side read as one
                      broken stat ("1.6M used" next to "4k / 1.0M"), and the
                      context figure only matters as it approaches the limit —
                      which the warning banner below already announces. */}
                  <div className="flex items-center gap-1 ml-auto">
                    <button
                      onClick={() => setShowCompactConfirm(true)}
                      disabled={compacting}
                      className="flex items-center gap-1 px-2 py-0.5 rounded text-[10px] font-medium text-text-2 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer disabled:opacity-50"
                      title="Compact chat"
                      aria-label="Compact chat"
                    >
                      {compacting ? <Loader2 className="w-3 h-3 animate-spin" aria-hidden="true" /> : <Minimize2 className="w-3 h-3" aria-hidden="true" />}
                      <span className="hidden sm:inline">Compact</span>
                    </button>
                  </div>
                </div>
              )}
              {threadStats && ctxLimit > 0 && ctxPct >= 0.8 && (
                <div className={`flex items-center gap-2 px-3 md:px-4 py-2 border-b text-xs ${
                  ctxPct >= 1
                    ? 'bg-red-500/10 border-red-500/30 text-red-400'
                    : 'bg-amber-500/10 border-amber-500/30 text-amber-400'
                }`}>
                  <AlertTriangle className="w-3.5 h-3.5 shrink-0" />
                  <span>
                    {ctxPct >= 1
                      ? 'Context window is full. The AI may stop responding. Compact this chat to continue.'
                      : 'Context window is nearly full. Consider compacting this chat to free up space.'}
                  </span>
                  <button
                    onClick={() => setShowCompactConfirm(true)}
                    disabled={compacting}
                    className="ml-auto shrink-0 px-2 py-0.5 rounded text-[10px] font-semibold bg-current/10 hover:bg-current/20 transition-colors cursor-pointer disabled:opacity-50"
                  >
                    {compacting ? 'Compacting...' : 'Compact now'}
                  </button>
                </div>
              )}
              <div
                ref={messagesScrollRef}
                onScroll={(event) => {
                  const scroller = event.currentTarget;
                  keepMessagesPinnedRef.current =
                    scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 96;
                }}
                className="flex-1 min-h-0 overflow-y-auto p-4"
              >
                <div className="max-w-[960px] mx-auto space-y-4">
                {messages.length === 0 && !isStreaming && !thinking && (
                  <div className="flex flex-col items-center justify-center min-h-[calc(100vh-320px)] text-center">
                    <div className="w-14 h-14 rounded-2xl bg-gradient-to-br from-accent-primary/20 to-accent-primary/5 flex items-center justify-center mb-5 ring-1 ring-accent-primary/20">
                      <MessageSquare className="w-7 h-7 text-accent-primary" />
                    </div>
                    <h2 className="text-xl font-bold text-text-0 mb-1.5">Start a conversation</h2>
                    <p className="text-sm text-text-3 max-w-sm mb-8">
                      Ask anything, mention agents with <span className="text-text-1 font-medium">@</span>, attach files with <span className="text-text-1 font-medium">!!</span>
                    </p>
                    {userRoles.length > 0 ? (
                      <div className="grid grid-cols-3 gap-2 max-w-xs w-full">
                        {(userRoles.length > 6 ? userRoles.slice(0, 5) : userRoles.slice(0, 6)).map(role => (
                          <button
                            key={role.slug}
                            onClick={() => {
                              setInput(prev => `@${role.name} ${prev}`);
                              textareaRef.current?.focus();
                            }}
                            className="group flex flex-col items-center gap-2 p-3 rounded-xl bg-surface-2/60 hover:bg-surface-2 border border-transparent hover:border-border-1 transition-all cursor-pointer"
                          >
                            <div className="w-10 h-10 rounded-md overflow-hidden ring-1 ring-border-1 group-hover:ring-accent-primary/40 transition-all">
                              <img src={role.avatar_path} alt={role.name} className="w-10 h-10 rounded-md object-cover" />
                            </div>
                            <span className="text-xs font-medium text-text-2 group-hover:text-text-0 truncate w-full transition-colors">{role.name}</span>
                          </button>
                        ))}
                        {userRoles.length > 6 && (
                          <button
                            onClick={() => {
                              setInput('@');
                              textareaRef.current?.focus();
                              setMentionOpen(true);
                              setMentionFilter('');
                              mentionAnchorRef.current = 0;
                            }}
                            className="group flex flex-col items-center gap-2 p-3 rounded-xl bg-surface-2/60 hover:bg-surface-2 border border-transparent hover:border-border-1 transition-all cursor-pointer"
                          >
                            <div className="w-10 h-10 rounded-md bg-surface-3 flex items-center justify-center ring-1 ring-border-1 group-hover:ring-accent-primary/40 transition-all">
                              <Plus className="w-5 h-5 text-text-3 group-hover:text-accent-primary transition-colors" />
                            </div>
                            <span className="text-xs font-medium text-text-3 group-hover:text-text-1 transition-colors">+{userRoles.length - 5} more</span>
                          </button>
                        )}
                      </div>
                    ) : (
                      <p className="text-xs text-text-3">Add your agents to show up here</p>
                    )}
                  </div>
                )}
                {activePin?.pinned && (() => {
                  const pinnedThread = threads.find(t => t.id === activeThread);
                  return (
                  <div className="mb-6">
                    <div className="rounded-2xl border-2 border-accent-primary bg-surface-0/95 overflow-hidden">
                      <div className="flex items-center gap-2 px-4 py-2 border-b-2 border-accent-primary/40 bg-black/30">
                        <Pin className="w-3.5 h-3.5 text-accent-primary fill-current flex-shrink-0" aria-hidden="true" />
                        <span className="text-xs font-semibold uppercase tracking-wider text-accent-primary">Pinned Chat</span>
                        <span className="text-[10px] text-text-3 ml-auto">Read-only archive</span>
                      </div>
                      <div className="px-6 py-6 md:px-8 md:py-7 text-base font-medium text-text-1">
                        {/* Masthead. A pinned chat is a finished document rather
                            than a live thread, so it opens like one: title,
                            then who wrote it and when, then a rule. */}
                        <header className="prose-measure mb-7 pb-5 border-b border-border-1">
                          <h1 className="text-2xl md:text-3xl font-bold text-text-0 leading-tight tracking-tight">
                            {pinnedThread?.title || 'Untitled conversation'}
                          </h1>
                          <p className="mt-2.5 text-[11px] uppercase tracking-[0.14em] text-text-3">
                            {pinnedThread?.agent ? `By ${pinnedThread.agent}` : 'Archived conversation'}
                            {activePin.pinned_at && (
                              <>
                                <span className="mx-2 text-text-3/50">·</span>
                                {new Date(activePin.pinned_at).toLocaleDateString(undefined, {
                                  year: 'numeric',
                                  month: 'long',
                                  day: 'numeric',
                                })}
                              </>
                            )}
                            {pinnedThread?.message_count ? (
                              <>
                                <span className="mx-2 text-text-3/50">·</span>
                                {pinnedThread.message_count} messages
                              </>
                            ) : null}
                          </p>
                        </header>
                        {activePin.pin_summary ? (
                          <div className="prose-chat prose-measure">
                            <ReactMarkdown remarkPlugins={[remarkGfm]} components={markdownLinkComponents}>{activePin.pin_summary}</ReactMarkdown>
                          </div>
                        ) : (
                          <p className="text-sm text-text-3">
                            No summary was generated for this chat. The full conversation is below.
                          </p>
                        )}
                      </div>
                    </div>
                    <button
                      onClick={() => setTranscriptOpen(o => !o)}
                      aria-expanded={transcriptOpen}
                      className="mt-3 flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium text-text-2 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer"
                    >
                      <ChevronDown className={`w-3.5 h-3.5 transition-transform ${transcriptOpen ? 'rotate-180' : ''}`} aria-hidden="true" />
                      {transcriptOpen ? 'Hide full conversation' : `Show full conversation (${messages.length} messages)`}
                    </button>
                  </div>
                  );
                })()}
                {(!activePin?.pinned || transcriptOpen) &&
                  messages.map(msg => (
                    <MessageBubble
                      key={msg.id}
                      message={msg}
                      roles={roles}
                      userAvatarPath={user?.avatar_path}
                      onReact={handleReaction}
                      onOpenThread={setThreadRoot}
                    />
                  ))}
                {/* Teammates brought in by the lead agent talk live in their own
                    bubbles; each one hands off to its saved message once it loads. */}
                {subAgentTasks
                  .filter(t => t.status === 'started' || (!!t.message_id && !messages.some(m => m.id === t.message_id)))
                  .map(t => (
                    <StreamingMessage
                      key={t.subagent_id}
                      text={t.streaming_text || t.result_preview || ''}
                      tools={[]}
                      cost={null}
                      role={roles.find(r => r.slug === t.agent_slug) || null}
                      roles={roles}
                    />
                  ))}
                {isStreaming && (
                  <StreamingMessage
                    text={streamingText}
                    tools={streamingTools}
                    cost={costInfo}
                    role={thinkingRole || null}
                    roles={roles}
                  />
                )}
                {routingIndicator && !thinking && !isStreaming && (
                  <div className="flex items-start gap-3">
                    <AgentAvatar role={thinkingRole || null} active />
                    <div className="min-w-0 pt-0.5">
                      {thinkingRole && (
                        <p className="mb-1 text-xs font-medium text-accent-primary">{thinkingRole.name}</p>
                      )}
                      <div className="flex items-center gap-2 px-1 py-1.5">
                        <Loader2 className="w-3.5 h-3.5 flex-shrink-0 animate-spin text-accent-primary" />
                        <span className="text-xs font-medium text-text-2">{routingIndicator}</span>
                      </div>
                    </div>
                  </div>
                )}
                {thinking && !isStreaming && (
                  <div className="flex gap-3">
                    <AgentAvatar role={thinkingRole || null} active />
                    <div className="max-w-[85%] md:max-w-[75%]">
                      {thinkingRole && (
                        <p className="mb-1 px-1 text-xs font-medium text-accent-primary">{thinkingRole.name}</p>
                      )}
                      <div className="rounded-2xl rounded-bl-md px-4 py-3 bg-surface-2">
                        <div className="flex items-center gap-2 w-full">
                          <Loader2 className="w-4 h-4 text-accent-primary animate-spin flex-shrink-0" />
                          <span className="text-sm text-text-2 flex-1 text-left">{workStatus || 'Thinking...'}</span>
                        </div>
                      </div>
                    </div>
                  </div>
                )}
                <div ref={messagesEndRef} />
                </div>
              </div>
              {activePin?.pinned ? (
                <div ref={composerAreaRef} className="relative z-10 shrink-0 p-4 border-t border-white/[0.06] bg-black/40 backdrop-blur-xl">
                  <div className="max-w-[960px] mx-auto flex items-center gap-3">
                    <Pin className="w-4 h-4 text-accent-primary fill-current flex-shrink-0" aria-hidden="true" />
                    <p className="flex-1 text-sm text-text-2">
                      This chat is pinned and read-only.
                    </p>
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => {
                        const t = threads.find(x => x.id === activeThread);
                        if (t) unpinThread(t);
                      }}
                    >
                      Unpin to continue
                    </Button>
                  </div>
                </div>
              ) : (
              <div ref={composerAreaRef} className="relative z-10 shrink-0 p-3 md:p-4 border-t border-white/[0.06] bg-black/40 backdrop-blur-xl">
                <div className="max-w-[960px] mx-auto relative">
                  {/* Context file/folder !! autocomplete dropdown */}
                  {contextOpen && filteredContextItems.length > 0 && (
                    <div className="absolute bottom-full left-0 right-0 mb-1 rounded-xl border border-border-1 bg-surface-1 shadow-xl shadow-black/20 overflow-hidden z-50 max-h-64 overflow-y-auto" role="listbox" aria-label="Context files">
                      <div className="px-4 py-1.5 text-[11px] font-semibold text-text-3 uppercase tracking-wider border-b border-border-0">
                        Context
                      </div>
                      {filteredContextItems.map((item, i) => {
                        const key = item.kind === 'file' ? `f-${item.file.id}` : `d-${item.folder.id}`;
                        const name = item.kind === 'file' ? item.file.name : item.folder.name;
                        const sub = item.kind === 'file' ? item.file.mime_type : `${item.files.length} file${item.files.length !== 1 ? 's' : ''}`;
                        const isNested = item.kind === 'file' && item.file.folder_id;
                        return (
                          <button
                            key={key}
                            role="option"
                            aria-selected={i === contextIndex}
                            onClick={() => insertContextItem(item)}
                            className={`w-full flex items-center justify-between gap-3 px-4 py-2 text-left transition-colors cursor-pointer ${
                              i === contextIndex ? 'bg-accent-muted' : 'hover:bg-surface-2'
                            } ${isNested ? 'pl-8' : ''}`}
                          >
                            <div className="flex items-center gap-2 min-w-0">
                              {item.kind === 'folder'
                                ? <FolderOpen className="w-4 h-4 text-accent-primary flex-shrink-0" />
                                : <FileText className="w-4 h-4 text-text-3 flex-shrink-0" />
                              }
                              <span className="text-sm font-medium text-text-0 truncate">{name}{item.kind === 'folder' ? '/' : ''}</span>
                            </div>
                            <span className="text-xs text-text-3 flex-shrink-0">{sub}</span>
                          </button>
                        );
                      })}
                    </div>
                  )}
                  {/* Mention @ autocomplete dropdown */}
                  {mentionOpen && filteredMentionRoles.length > 0 && (
                    <div className="absolute bottom-full left-0 right-0 mb-1 rounded-xl border border-border-1 bg-surface-1 shadow-xl shadow-black/20 overflow-hidden z-50 max-h-64 overflow-y-auto" role="listbox" aria-label="Mention agents">
                      {filteredMentionRoles.map((role, i) => (
                        <button
                          key={role.slug}
                          role="option"
                          aria-selected={i === mentionIndex}
                          onClick={() => insertMention(role)}
                          className={`w-full flex items-center gap-3 px-4 py-2.5 text-left transition-colors cursor-pointer ${
                            i === mentionIndex ? 'bg-accent-muted' : 'hover:bg-surface-2'
                          }`}
                        >
                          <img src={role.avatar_path} alt={role.name} className="w-7 h-7 rounded-md flex-shrink-0" />
                          <div className="min-w-0">
                            <p className="text-sm font-medium text-text-0 truncate">@{role.name}</p>
                            {role.description && (
                              <p className="text-xs text-text-3 truncate">{role.description}</p>
                            )}
                          </div>
                        </button>
                      ))}
                    </div>
                  )}
                  {/* Queued messages — above the composer, in send order, so
                      what is waiting is visible without opening anything. */}
                  {threadQueue.length > 0 && (
                    <div className="mb-2 space-y-1">
                      <p className="flex items-center gap-1.5 px-1 text-[10px] font-semibold uppercase tracking-wider text-text-3">
                        <Clock className="w-3 h-3" aria-hidden="true" />
                        {threadQueue.length} queued — sent one at a time as each reply finishes
                      </p>
                      {threadQueue.map((q, i) => {
                        const extras =
                          q.contextFiles.length + q.attachments.length + q.images.length +
                          q.directories.length;
                        return (
                          <div
                            key={q.id}
                            className="group flex items-center gap-2 rounded-lg border border-border-0 border-dashed bg-surface-2/60 pl-2 pr-1 py-1.5"
                          >
                            <span className="flex-shrink-0 w-4 text-center text-[10px] font-semibold text-text-3 tabular-nums">
                              {i + 1}
                            </span>
                            <span className="min-w-0 flex-1 truncate text-xs text-text-2">{q.text}</span>
                            {extras > 0 && (
                              <span className="flex-shrink-0 flex items-center gap-1 text-[10px] text-text-3">
                                <Paperclip className="w-3 h-3" aria-hidden="true" />
                                {extras}
                              </span>
                            )}
                            <button
                              onClick={() => setQueue(prev => prev.filter(x => x.id !== q.id))}
                              className="flex-shrink-0 p-1 rounded text-text-3 hover:text-danger hover:bg-surface-3 transition-colors cursor-pointer opacity-0 group-hover:opacity-100 focus:opacity-100"
                              title="Remove from queue"
                              aria-label={`Remove queued message: ${q.text}`}
                            >
                              <X className="w-3 h-3" aria-hidden="true" />
                            </button>
                          </div>
                        );
                      })}
                    </div>
                  )}
                  <div
                    /* overflow-visible, not hidden: the attachment strips are
                       pulled above the top edge and would otherwise be clipped.
                       Nothing inside paints into the rounded corners, so there
                       is nothing left for the clip to do. */
                    className="rounded-2xl border border-border-1 bg-surface-1 shadow-lg shadow-black/10 focus-within:border-text-3 transition-colors"
                    onDragOver={(e) => e.preventDefault()}
                    onDrop={(e) => {
                      e.preventDefault();
                      if (e.dataTransfer.files.length > 0) {
                        setPendingAttachments(prev => [...prev, ...Array.from(e.dataTransfer.files)]);
                      }
                    }}
                  >
                  {/* Pasted image thumbnails — shown as previews rather than
                      filename chips, because the whole point of pasting a
                      screenshot is seeing that the right one landed. */}
                  {(pastedImages.length > 0 || pastingImage) && (
                    // -mt-4 against the h-16 thumbnails lifts them by exactly
                    // a quarter of their height, so they straddle the top edge.
                    <div className="relative z-10 flex flex-wrap gap-2 px-3 -mt-4 mb-1">
                      {pastedImages.map(({ image, preview }) => (
                        <div key={image.id} className="relative group">
                          <img
                            src={preview}
                            alt={image.name}
                            title={image.path}
                            className="h-16 w-16 rounded-lg object-cover border border-border-1"
                          />
                          <button
                            onClick={() => removePastedImage(image.id)}
                            aria-label={`Remove ${image.name}`}
                            className="absolute -top-1.5 -right-1.5 w-5 h-5 rounded-full bg-surface-0 border border-border-1 text-text-2 hover:text-text-0 hover:bg-surface-2 flex items-center justify-center opacity-0 group-hover:opacity-100 focus:opacity-100 transition-opacity cursor-pointer"
                          >
                            <X className="w-3 h-3" aria-hidden="true" />
                          </button>
                        </div>
                      ))}
                      {pastingImage && (
                        <div className="h-16 w-16 rounded-lg border border-dashed border-border-1 flex items-center justify-center">
                          <Loader2 className="w-4 h-4 text-text-3 animate-spin" aria-hidden="true" />
                        </div>
                      )}
                    </div>
                  )}

                  {/* Pending attachments / context files strip */}
                  {(pendingAttachments.length > 0 || attachedContextFiles.length > 0 || attachedDirectories.length > 0) && (
                    // Same quarter-height lift, scaled to the ~26px chips.
                    <div className="relative z-10 flex flex-wrap gap-1.5 px-3 -mt-1.5 mb-1">
                      {attachedContextFiles.map(cf => (
                        <span key={`ctx-${cf.id}`} className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-accent-muted text-accent-text text-xs font-medium">
                          <FileText className="w-3 h-3" />
                          {cf.name}
                          <button
                            onClick={() => setAttachedContextFiles(prev => prev.filter(f => f.id !== cf.id))}
                            className="ml-0.5 hover:text-red-400 cursor-pointer"
                          >
                            <X className="w-3 h-3" />
                          </button>
                        </span>
                      ))}
                      {attachedDirectories.map((dir, i) => (
                        <span key={`dir-${i}`} className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-surface-3 text-text-2 text-xs font-medium">
                          <FolderOpen className="w-3 h-3" />
                          {dir.split('/').filter(Boolean).pop() || dir}
                          <button
                            onClick={() => setAttachedDirectories(prev => prev.filter((_, j) => j !== i))}
                            className="ml-0.5 hover:text-red-400 cursor-pointer"
                          >
                            <X className="w-3 h-3" />
                          </button>
                        </span>
                      ))}
                      {pendingAttachments.map((file, i) => (
                        <span key={`att-${i}`} className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-surface-3 text-text-2 text-xs font-medium">
                          <Paperclip className="w-3 h-3" />
                          {file.name}
                          <button
                            onClick={() => setPendingAttachments(prev => prev.filter((_, j) => j !== i))}
                            className="ml-0.5 hover:text-red-400 cursor-pointer"
                          >
                            <X className="w-3 h-3" />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}
                  <textarea
                    ref={textareaRef}
                    value={input}
                    onChange={handleInputChange}
                    onKeyDown={handleInputKeyDown}
                    onPaste={handlePaste}
                    onFocus={() => {
                      const textarea = textareaRef.current;
                      if (!textarea) return;
                      activatePathInsertionTarget({
                        id: 'chat-composer',
                        label: 'chat',
                        insert: path => {
                          const target = textareaRef.current;
                          if (!target) return;
                          const start = target.selectionStart;
                          const end = target.selectionEnd;
                          setInput(current => `${current.slice(0, start)}${path}${current.slice(end)}`);
                          requestAnimationFrame(() => {
                            const next = textareaRef.current;
                            if (!next) return;
                            next.focus();
                            next.selectionStart = next.selectionEnd = start + path.length;
                            autoResize(next);
                          });
                        },
                      });
                    }}
                    placeholder="Ask anything…"
                    aria-label="Type a message"
                    aria-keyshortcuts="Enter"
                    /* Never disabled: typing ahead is the point of the queue,
                       and Enter during a turn queues rather than double-sends. */
                    rows={2}
                    className="w-full resize-none bg-transparent text-text-0 text-base font-medium placeholder:font-normal placeholder:text-text-3 px-4 pt-3 pb-1 focus:outline-none focus:ring-0 focus:border-transparent border-none shadow-none min-h-[56px]"
                    style={{ maxHeight: '350px' }}
                  />
                  <div
                    className="px-4 pb-0.5 text-[10px] leading-4 text-text-3"
                    aria-label="Message shortcuts"
                  >
                    <span className="font-medium text-text-2">@</span> agents
                    <span aria-hidden="true"> · </span>
                    <span className="font-medium text-text-2">!!</span> context
                  </div>
                  <div className="flex items-center justify-between px-3 pb-2.5 pt-1">
                    <div className="flex items-center gap-1">
                      <label className="p-1.5 rounded-lg text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer" title="Attach file" aria-label="Attach file">
                        <Paperclip className="w-4 h-4" aria-hidden="true" />
                        <input
                          ref={attachInputRef}
                          type="file"
                          multiple
                          className="hidden"
                          onChange={(e) => {
                            if (e.target.files) {
                              setPendingAttachments(prev => [...prev, ...Array.from(e.target.files!)]);
                            }
                            e.target.value = '';
                          }}
                        />
                      </label>
                      <button
                        className="p-1.5 rounded-lg text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer"
                        title="Attach directory"
                        aria-label="Attach directory"
                        onClick={async () => {
                          try {
                            const result = await api.post<{ path: string }>('/system/pick-folder', {});
                            if (result.path && !attachedDirectories.includes(result.path)) {
                              setAttachedDirectories(prev => [...prev, result.path]);
                            }
                          } catch {
                            // dialog cancelled or failed — ignore
                          }
                        }}
                      >
                        <FolderPlus className="w-4 h-4" aria-hidden="true" />
                      </button>
                      <span className="w-px h-4 bg-border-0 mx-0.5" aria-hidden="true" />
                      <ProviderSwitcher />
                    </div>
                    {(thinking || isStreaming) ? (
                      <div className="flex items-center gap-1.5">
                        {/* Queueing keeps its own button rather than replacing
                            Stop: interrupting and lining up the next message are
                            opposite intents and must not share a target. */}
                        {input.trim() && (
                          <button
                            onClick={sendMessage}
                            className="flex items-center justify-center w-8 h-8 rounded-full bg-surface-3 text-text-1 hover:bg-accent-primary hover:text-white transition-all cursor-pointer flex-shrink-0"
                            title="Queue — sends when this reply finishes"
                            aria-label="Queue message"
                          >
                            <CornerDownLeft className="w-3.5 h-3.5" aria-hidden="true" />
                          </button>
                        )}
                        <button
                          onClick={stopThread}
                          className="flex items-center justify-center w-8 h-8 rounded-full bg-surface-3 text-text-1 transition-all cursor-pointer flex-shrink-0 hover:bg-danger hover:text-white"
                          title="Stop"
                          aria-label="Stop generation"
                        >
                          <Square className="w-3.5 h-3.5 fill-current" aria-hidden="true" />
                        </button>
                      </div>
                    ) : (
                      <button
                        onClick={sendMessage}
                        disabled={!input.trim() || sending}
                        className="flex items-center justify-center w-8 h-8 rounded-full bg-accent-primary text-white disabled:opacity-30 disabled:cursor-not-allowed transition-all cursor-pointer flex-shrink-0 hover:bg-accent-hover"
                        aria-label="Send message"
                      >
                        {sending ? <Loader2 className="w-4 h-4 animate-spin" aria-hidden="true" /> : <ArrowUp className="w-4 h-4" aria-hidden="true" />}
                      </button>
                    )}
                  </div>
                  </div>
                </div>
              </div>
              )}
            </>
          ) : (
            <div className="flex-1 flex flex-col items-center justify-center text-center p-4 md:p-8">
              <div className="w-16 h-16 rounded-2xl bg-surface-2 flex items-center justify-center mb-4"><MessageSquare className="w-8 h-8 text-text-3" /></div>
              <h2 className="text-lg font-semibold text-text-1 mb-1">No chat selected</h2>
              <p className="text-sm text-text-2 mb-4 max-w-xs">Create a new chat or select an existing one to start talking with your AI agents.</p>
              <Button onClick={createThread} icon={<Plus className="w-4 h-4" />}>New Chat</Button>
            </div>
          )}
        </div>
        {threadRoot && (
          <>
            <div className="hidden md:block">
              <SplitDivider
                direction="horizontal"
                label="Resize thread panel"
                onDrag={(delta) => {
                  const availableWidth = chatRowRef.current?.clientWidth || window.innerWidth;
                  const maxWidth = Math.max(
                    THREAD_PANEL_MIN_WIDTH,
                    Math.min(THREAD_PANEL_MAX_WIDTH, availableWidth - THREAD_PANEL_MIN_WIDTH),
                  );
                  setThreadPanelWidth((current) => (
                    Math.min(maxWidth, Math.max(THREAD_PANEL_MIN_WIDTH, current - delta))
                  ));
                }}
              />
            </div>
            <MessageThreadPanel
              rootMessage={threadRoot}
              roles={roles}
              userAvatarPath={user?.avatar_path}
              width={threadPanelWidth}
              onClose={closeMessageThread}
              onError={handleMessageThreadError}
              onReplyCountChange={handleThreadReplyCountChange}
            />
          </>
        )}
        {activeThread && showRightPanel && !threadRoot && (
          <>
            {!rightPanelCollapsed && <div className="md:hidden fixed inset-0 bg-black/40 z-20" onClick={() => setShowRightPanel(false)} />}
            <div className={`absolute md:relative right-0 z-30 h-full flex flex-col border-l border-border-0 bg-surface-1 transition-all duration-200 ${
              rightPanelCollapsed ? 'w-10' : 'w-[85vw] max-w-72 md:w-56'
            }`}>
              {rightPanelCollapsed ? (
                <div className="flex flex-col items-center py-3 gap-2">
                  <button
                    onClick={() => setRightPanelCollapsed(false)}
                    className="p-1.5 rounded text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer"
                    aria-label="Expand panel"
                  >
                    <ChevronLeft className="w-4 h-4" />
                  </button>
                  <span className="text-[10px] font-semibold text-text-3 uppercase tracking-wider [writing-mode:vertical-rl] rotate-180 select-none">Panel</span>
                </div>
              ) : (
                <>
                  <div className="p-2 border-b border-border-0 flex items-center justify-between">
                    <span className="text-[10px] font-semibold uppercase tracking-wider text-text-3">Chat Panel</span>
                    <div className="flex items-center gap-1">
                      <button onClick={() => setRightPanelCollapsed(true)} className="hidden md:block p-1 rounded text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer" aria-label="Collapse panel">
                        <ChevronRight className="w-4 h-4" />
                      </button>
                      <button onClick={() => setShowRightPanel(false)} className="md:hidden p-1 rounded text-text-3 hover:text-text-1 hover:bg-surface-2 transition-colors cursor-pointer">
                        <X className="w-4 h-4" />
                      </button>
                    </div>
                  </div>
                  <div className="flex-1 overflow-y-auto">
                    {/* Agents in Chat */}
                    <div className="border-b border-border-0">
                      <button
                        onClick={() => setSectionAgents(p => !p)}
                        className="w-full flex items-center gap-2 px-3 py-2 text-left hover:bg-surface-2 transition-colors cursor-pointer"
                      >
                        {sectionAgents ? <ChevronDown className="w-3 h-3 text-text-3" /> : <ChevronRight className="w-3 h-3 text-text-3" />}
                        <Users className="w-3.5 h-3.5 text-text-3" />
                        <span className="text-[11px] font-semibold uppercase tracking-wider text-text-2 flex-1">Agents in Chat</span>
                        {members.length > 0 && <span className="text-[10px] text-text-3">{members.length}</span>}
                      </button>
                      {sectionAgents && (
                        <div className="px-2 pb-2 space-y-0.5">
                          {members.length === 0 ? (
                            <p className="text-[11px] text-text-3 px-2 py-1">No agents yet</p>
                          ) : members.map(m => (
                            <div key={m.agent_role_slug} className="group flex items-center gap-2 px-2 py-1 rounded-lg hover:bg-surface-2 transition-colors">
                              <button
                                onClick={() => chatNavigate(`/agents/${m.agent_role_slug}`)}
                                className="flex items-center gap-2 flex-1 min-w-0 cursor-pointer text-left"
                                title={`Edit ${m.name}`}
                              >
                                <div className="relative flex-shrink-0">
                                  {m.avatar_path ? (
                                    <img src={m.avatar_path} alt={m.name} className="w-6 h-6 rounded-md object-cover ring-1 ring-border-1" />
                                  ) : (
                                    <div className="w-6 h-6 rounded-md bg-surface-3 flex items-center justify-center ring-1 ring-border-1">
                                      <Bot className="w-3 h-3 text-text-3" />
                                    </div>
                                  )}
                                  {activeAgentSlug === m.agent_role_slug && (
                                    <div className="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full bg-emerald-400 ring-2 ring-surface-1" />
                                  )}
                                </div>
                                <p className="text-[11px] font-medium text-text-1 truncate flex-1">{m.name}</p>
                              </button>
                              <button
                                onClick={() => removeMember(m.agent_role_slug)}
                                className="p-0.5 rounded text-text-3 hover:text-red-400 hover:bg-red-500/10 opacity-0 group-hover:opacity-100 transition-all cursor-pointer"
                                title="Remove from chat"
                              >
                                <X className="w-3 h-3" />
                              </button>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>

                    {/* Context */}
                    <div className="border-b border-border-0">
                      <button
                        onClick={() => setSectionContext(p => !p)}
                        className="w-full flex items-center gap-2 px-3 py-2 text-left hover:bg-surface-2 transition-colors cursor-pointer"
                      >
                        {sectionContext ? <ChevronDown className="w-3 h-3 text-text-3" /> : <ChevronRight className="w-3 h-3 text-text-3" />}
                        <FolderOpen className="w-3.5 h-3.5 text-text-3" />
                        <span className="text-[11px] font-semibold uppercase tracking-wider text-text-2 flex-1">Context</span>
                        {filteredContextItems.filter(i => i.kind === 'file').length > 0 && (
                          <span className="text-[10px] text-text-3">{filteredContextItems.filter(i => i.kind === 'file').length}</span>
                        )}
                      </button>
                      {sectionContext && (
                        // Capped: a large library would otherwise push Tasks
                        // off the bottom of the panel entirely.
                        <div className="px-2 pb-2 space-y-0.5 max-h-[300px] overflow-y-auto">
                          {contextPanelFiles.length === 0 ? (
                            <p className="text-[11px] text-text-3 px-2 py-1">No context files</p>
                          ) : (
                            contextPanelFiles.map(file => {
                              const isAttached = attachedContextFiles.some(f => f.id === file.id);
                              const folderName = contextFileFolder.get(file.id);
                              return (
                                <button
                                  key={file.id}
                                  onClick={() => {
                                    if (isAttached) {
                                      setAttachedContextFiles(prev => prev.filter(f => f.id !== file.id));
                                    } else {
                                      setAttachedContextFiles(prev => [...prev, file]);
                                    }
                                  }}
                                  className={`w-full flex items-center gap-1.5 text-left px-2 py-1 rounded-md text-[11px] transition-colors cursor-pointer ${
                                    isAttached ? 'bg-accent-muted text-accent-text' : 'text-text-2 hover:bg-surface-2'
                                  }`}
                                  title={file.name}
                                >
                                  <FileText className="w-3 h-3 flex-shrink-0" aria-hidden="true" />
                                  <span className="truncate flex-1 min-w-0">{file.name}</span>
                                  {/* A span carries the tooltip rather than the
                                      icon: a title on the wrapper reliably
                                      overrides the row's own title, where an
                                      SVG <title> child does not everywhere. */}
                                  {folderName && (
                                    <span
                                      className="flex-shrink-0 text-text-3"
                                      title={folderName}
                                      aria-label={`In folder ${folderName}`}
                                    >
                                      <FolderOpen className="w-3 h-3" aria-hidden="true" />
                                    </span>
                                  )}
                                </button>
                              );
                            })
                          )}
                        </div>
                      )}
                    </div>

                    {/* Todo Lists */}
                    <div>
                      <button
                        onClick={() => { setSectionTodos(p => !p); if (!sectionTodos && todoLists.length === 0) loadTodoLists(); }}
                        className="w-full flex items-center gap-2 px-3 py-2 text-left hover:bg-surface-2 transition-colors cursor-pointer"
                      >
                        {sectionTodos ? <ChevronDown className="w-3 h-3 text-text-3" /> : <ChevronRight className="w-3 h-3 text-text-3" />}
                        <ListTodo className="w-3.5 h-3.5 text-text-3" />
                        <span className="text-[11px] font-semibold uppercase tracking-wider text-text-2 flex-1">Tasks</span>
                        {todoLists.length > 0 && <span className="text-[10px] text-text-3">{todoLists.length}</span>}
                      </button>
                      {sectionTodos && (
                        <div className="px-2 pb-2 space-y-0.5">
                          {todoLists.length === 0 ? (
                            <p className="text-[11px] text-text-3 px-2 py-1">No tasks</p>
                          ) : todoLists.map(list => (
                            <div key={list.id}>
                              <button
                                onClick={() => {
                                  const expanding = todoExpandedList !== list.id;
                                  setTodoExpandedList(expanding ? list.id : null);
                                  if (expanding && !todoItems[list.id]) loadTodoItems(list.id);
                                }}
                                className="w-full flex items-center gap-2 px-2 py-1.5 rounded-md text-left hover:bg-surface-2 transition-colors cursor-pointer"
                              >
                                {list.color && <div className="w-2 h-2 rounded-full flex-shrink-0" style={{ backgroundColor: list.color }} />}
                                <span className="text-[11px] text-text-1 truncate flex-1">{list.name}</span>
                                <span className="text-[10px] text-text-3 tabular-nums">{list.completed_items ?? 0}/{list.total_items ?? 0}</span>
                                {todoExpandedList === list.id ? <ChevronUp className="w-3 h-3 text-text-3" /> : <ChevronDown className="w-3 h-3 text-text-3" />}
                              </button>
                              {todoExpandedList === list.id && todoItems[list.id] && (
                                <div className="ml-2 pl-2 border-l border-border-0 space-y-0.5 py-1">
                                  {todoItems[list.id].length === 0 ? (
                                    <p className="text-[10px] text-text-3 py-0.5 px-1">No items</p>
                                  ) : todoItems[list.id].map(item => (
                                    <button
                                      key={item.id}
                                      onClick={() => toggleTodoItem(list.id, item.id)}
                                      className="w-full flex items-start gap-1.5 px-1 py-0.5 rounded text-left hover:bg-surface-2 transition-colors cursor-pointer group/todo"
                                    >
                                      {item.completed ? (
                                        <CircleCheck className="w-3.5 h-3.5 text-accent-primary flex-shrink-0 mt-px" />
                                      ) : item.in_progress ? (
                                        // Underway — visibly different from an
                                        // untouched item, because that is the
                                        // difference that decides what gets
                                        // picked up next.
                                        <CircleDot className="w-3.5 h-3.5 text-accent-primary flex-shrink-0 mt-px" />
                                      ) : (
                                        <div className="w-3.5 h-3.5 rounded-full border border-border-1 flex-shrink-0 mt-px group-hover/todo:border-accent-primary transition-colors" />
                                      )}
                                      <span className={`text-[11px] leading-tight ${item.completed ? 'text-text-3 line-through' : 'text-text-1'}`}>
                                        {item.title}
                                      </span>
                                      {item.last_actor_agent_slug && item.last_actor_avatar && (
                                        <img
                                          src={item.last_actor_avatar}
                                          alt={item.last_actor_agent_name || ''}
                                          className="w-3.5 h-3.5 rounded-full flex-shrink-0 ml-auto mt-px"
                                          title={`${item.last_actor_agent_name}: ${item.last_actor_note}`}
                                        />
                                      )}
                                    </button>
                                  ))}
                                </div>
                              )}
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  </div>
                </>
              )}
            </div>
          </>
        )}
      </div>

      <Modal open={!!pinTarget} onClose={() => !pinning && setPinTarget(null)} title="Pin this chat?" size="sm">
        <div className="space-y-4">
          <p className="text-sm text-text-2">
            Pinning turns <span className="font-medium text-text-1">"{pinTarget?.title}"</span> into a saved reference.
          </p>
          <ul className="space-y-2 text-sm text-text-2">
            <li className="flex gap-2">
              <Pin className="w-4 h-4 text-accent-primary flex-shrink-0 mt-0.5" aria-hidden="true" />
              <span>It moves to the <span className="text-text-1 font-medium">Pinned</span> tab.</span>
            </li>
            <li className="flex gap-2">
              <Sparkles className="w-4 h-4 text-accent-primary flex-shrink-0 mt-0.5" aria-hidden="true" />
              <span>The AI writes a detailed summary so you can catch up without re-reading everything.</span>
            </li>
            <li className="flex gap-2">
              <CircleCheck className="w-4 h-4 text-accent-primary flex-shrink-0 mt-0.5" aria-hidden="true" />
              <span>The chat becomes <span className="text-text-1 font-medium">read-only</span> — nothing is deleted, and the full conversation stays available behind a toggle.</span>
            </li>
          </ul>
          <p className="text-xs text-text-3">You can unpin at any time to carry on the conversation.</p>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="secondary" size="sm" onClick={() => setPinTarget(null)} disabled={pinning}>Cancel</Button>
            <Button size="sm" onClick={() => pinTarget && pinThread(pinTarget)} loading={pinning}>
              {pinning ? 'Summarising…' : 'Pin chat'}
            </Button>
          </div>
        </div>
      </Modal>

      <Modal open={!!deleteTarget} onClose={() => setDeleteTarget(null)} title="Delete Chat" size="sm">
        <div className="space-y-4">
          <p className="text-sm text-text-2">
            Are you sure you want to delete <span className="font-medium text-text-1">"{deleteTarget?.title}"</span>? All messages in this chat will be permanently removed.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" onClick={() => setDeleteTarget(null)}>Cancel</Button>
            <Button variant="danger" size="sm" onClick={() => deleteTarget && deleteThread(deleteTarget)}>Delete</Button>
          </div>
        </div>
      </Modal>

      <Modal open={showCompactConfirm} onClose={() => setShowCompactConfirm(false)} title="Compact Chat" size="sm">
        <div className="space-y-4">
          <p className="text-sm text-text-2">
            This will summarize all messages into a single compact summary. This cannot be undone.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" size="sm" onClick={() => setShowCompactConfirm(false)}>Cancel</Button>
            <Button size="sm" onClick={compactThread}>Compact</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
