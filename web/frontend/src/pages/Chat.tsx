import { useState, useRef, useEffect, useCallback, useMemo } from 'react';
import { useParams, useNavigate } from 'react-router';
import {
  Plus, MessageSquare, ArrowUp, Loader2, X, Square, History,
  Paperclip, FolderOpen, FolderPlus, Clock, CornerDownLeft,
} from 'lucide-react';
import { Header } from '../components/Header';
import { Button } from '../components/Button';
import { api, type ChatThread, type ChatMessage, type AgentRole, type StreamEvent, type WSMessage, type SubAgentTask, contextApi, type PastedImage } from '../lib/api';
import { useToast } from '../components/Toast';
import { EnginePicker } from '../components/chat/EnginePicker';
import { TeamAvatars, PastChats } from '../components/chat/TeamBar';
import { useAuth } from '../contexts/AuthContext';
import { useWebSocket } from '../lib/useWebSocket';
import { getToolDetail, resolveMessageRole } from '../lib/chatUtils';
import { MessageBubble, StreamingMessage, AgentAvatar } from '../components/chat/MessageBubbles';
import { ApprovalCard, type PendingApproval } from '../components/chat/ApprovalCard';
import { MessageThreadPanel } from '../components/chat/MessageThreadPanel';
import { SplitDivider } from '../components/chat/SplitDivider';
import { useStreamingState } from '../hooks/useStreamingState';
import { useAutocomplete } from '../hooks/useAutocomplete';
import { activatePathInsertionTarget, clearPathInsertionTarget } from '../lib/path-insertion';

// The room opens on its newest messages; earlier ones load on request.
const MESSAGE_PAGE = 10;
const EARLIER_PAGE = 30;
const THREAD_PANEL_MIN_WIDTH = 340;
const THREAD_PANEL_MAX_WIDTH = 720;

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
  attachments: File[];
  images: { image: PastedImage; preview: string }[];
  directories: string[];
}

/** Corner remove button on an attachment; floats in on hover, always shown on touch. */
function RemoveChip({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={`Remove ${label}`}
      className="absolute -right-1.5 -top-1.5 z-10 flex h-5 w-5 items-center justify-center rounded-full border border-white/[0.18] bg-surface-2 text-text-1 opacity-0 shadow transition-opacity hover:bg-surface-3 hover:text-text-0 focus:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100 cursor-pointer"
    >
      <X className="h-3 w-3" aria-hidden="true" />
    </button>
  );
}

/** Drop finished teammates; keep the ones still working in the background. */
const keepRunning = (tasks: SubAgentTask[]) => tasks.filter(t => t.status === 'started');

export function Chat() {
  const { threadId: urlThreadId } = useParams<{ threadId?: string }>();
  const chatNavigate = useNavigate();
  const { user } = useAuth();
  const { toast } = useToast();
  // Past chats from before the team room; the room itself is not in this list.
  const [threads, setThreads] = useState<ChatThread[]>([]);
  const [roomId, setRoomId] = useState<string | null>(null);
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
  } = useAutocomplete();
  // The team room is home; /chat/:id opens a past chat or a linked one.
  const activeThread = urlThreadId ?? roomId;
  const inRoom = !!activeThread && activeThread === roomId;
  const [hasEarlier, setHasEarlier] = useState(false);
  // Which thread the messages on screen belong to, so the empty state never
  // flashes while a room with history is still loading.
  const [loadedThread, setLoadedThread] = useState<string | null>(null);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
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

  const chatRowRef = useRef<HTMLDivElement>(null);
  const [sending, setSending] = useState(false);
  const [thinking, setThinking] = useState(false);
  const [streamActive, setStreamActive] = useState(false);
  const [pendingApproval, setPendingApproval] = useState<PendingApproval | null>(null);
  const [workStatus, setWorkStatus] = useState<string | null>(null);
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const pollingRef = useRef<number | null>(null);
  const messagesScrollRef = useRef<HTMLDivElement>(null);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const composerAreaRef = useRef<HTMLDivElement>(null);
  const keepMessagesPinnedRef = useRef(true);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => () => clearPathInsertionTarget('chat-composer'), []);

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

  // From the team avatars: address someone without hunting for the @.
  const mentionRole = (role: AgentRole) => {
    const tag = `@${role.name} `;
    setInput(prev => (prev.startsWith(tag) ? prev : tag + prev));
    setTimeout(() => {
      const ta = textareaRef.current;
      if (!ta) return;
      ta.focus();
      ta.selectionStart = ta.selectionEnd = ta.value.length;
      autoResize(ta);
    }, 0);
  };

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
    } else {
      setMentionOpen(false);
      setMentionFilter('');
      mentionAnchorRef.current = null;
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
    await addImages(files);
  };

  // Images are uploaded straight away and shown as thumbnails; anything else
  // rides along as a file chip.
  const addImages = async (files: File[]) => {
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

  const addFiles = (files: File[]) => {
    const images = files.filter(f => f.type.startsWith('image/'));
    const others = files.filter(f => !f.type.startsWith('image/'));
    if (others.length) setPendingAttachments(prev => [...prev, ...others]);
    if (images.length) void addImages(images);
  };

  const [dragging, setDragging] = useState(false);
  const dragDepthRef = useRef(0);

  const removePastedImage = (id: string) => {
    setPastedImages(prev => {
      const hit = prev.find(p => p.image.id === id);
      if (hit) URL.revokeObjectURL(hit.preview);
      return prev.filter(p => p.image.id !== id);
    });
  };

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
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

  const [routingIndicator, setRoutingIndicator] = useState<string | null>(null);
  const [activeAgentSlug, setActiveAgentSlug] = useState<string | null>(null);
  const [subAgentTasks, setSubAgentTasks] = useState<SubAgentTask[]>([]);

  // Messages typed while a turn was running, in the order they were typed.
  const [queue, setQueue] = useState<QueuedMessage[]>([]);
  // The lead's own turn. Teammates working in the background don't count, so
  // the chat stays open while they work.
  const isStreaming = streamActive || streamingText.length > 0 || streamingTools.length > 0;
  const liveTeammates = subAgentTasks.filter(t => t.status === 'started' || (!!t.message_id && !messages.some(m => m.id === t.message_id)));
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
  const hadToolSinceLastTextRef = useRef(false);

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

    // Live-update emoji reactions
    if (msg.type === 'message_reacted') {
      const messageId = payload?.message_id as string;
      const reactions = payload?.reactions as { emoji: string; source: string; count: number }[] | undefined;
      if (messageId) {
        setMessages(prev => prev.map(m => m.id === messageId ? { ...m, reactions: reactions || [] } : m));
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

    // Live-update agent avatars when agents change their own avatar
    if (msg.type === 'agent_avatar_updated') {
      loadRoles();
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
          // The lead is done; teammates it left working in the background
          // keep their rows (a stopped one reports 'failed' and drops out).
          setSubAgentTasks(keepRunning);
          setThinking(false);
          setStreamActive(false);
          setPendingApproval(null);
          setWorkStatus(null);
          setRoutingIndicator(null);
          setActiveAgentSlug(null);
          stopPolling();
          if (threadId) loadMessages(threadId);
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
        case 'approval':
          if (event.approval) setPendingApproval(event.approval);
          break;
        case 'approval_done':
          setPendingApproval(null);
          break;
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
      setPendingApproval(null);
      setSubAgentTasks(keepRunning);
      setThinking(false);
      setWorkStatus(null);
      setRoutingIndicator(null);
      setActiveAgentSlug(null);
      stopPolling();
      if (threadId) loadMessages(threadId);
      setTimeout(() => textareaRef.current?.focus(), 100);
    }
  }, [resetStreaming, setCostInfo, appendStreamingText, setStreamingTools, setThreads, stopPolling]); // eslint-disable-line react-hooks/exhaustive-deps

  const { connected: wsConnected } = useWebSocket({
    onMessage: handleWSMessage,
    enabled: true,
  });

  useEffect(() => {
    api.get<ChatThread>('/chat/room')
      .then(room => setRoomId(room.id))
      .catch(e => { console.warn('load team room failed:', e); toast('error', 'Could not open the team room'); });
    loadPastChats();
    loadRoles();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // "New chat" from the palette or hotkey now means: talk to the team.
  useEffect(() => {
    const requested = () => {
      chatNavigate('/chat');
      setTimeout(() => textareaRef.current?.focus(), 50);
    };
    window.addEventListener('openpaw:new-chat', requested);
    return () => window.removeEventListener('openpaw:new-chat', requested);
  }, [chatNavigate]);

  useEffect(() => {
    // Clear all transient streaming/thinking state when switching threads
    resetStreaming();
    setStreamActive(false);
    setPendingApproval(null);
    setSubAgentTasks([]);
    setThinking(false);
    setWorkStatus(null);
    hadToolSinceLastTextRef.current = false;
    stopPolling();

    setRoutingIndicator(null);
    setActiveAgentSlug(null);
    setThreadRoot(null);
    setMessages([]);
    setHasEarlier(false);

    if (!activeThread) return;
    // The activity dock reads this to skip the chat already on screen.
    localStorage.setItem('openpaw_active_thread', activeThread);
    loadMessages(activeThread);

    // Recover streaming state if agent is mid-stream
    api.get<{ active: boolean; subagents?: { subagent_id: string; agent_slug: string; agent_name: string }[]; stream_state?: { text: string; tools: { name: string; id: string; done: boolean; detail?: string }[]; agent_slug: string; active: boolean; approval?: PendingApproval } }>(`/chat/threads/${activeThread}/status`).then(status => {
      if (status.subagents?.length) {
        setSubAgentTasks(status.subagents.map(t => ({ ...t, task_summary: '', status: 'started' as const })));
      }
      if (status.stream_state && status.stream_state.active) {
        const ss = status.stream_state;
        if (ss.approval) setPendingApproval(ss.approval);
        if (ss.text) setStreamingText(ss.text);
        if (ss.agent_slug) setActiveAgentSlug(ss.agent_slug);
        if (ss.tools && ss.tools.length > 0) {
          setStreamingTools(ss.tools.map(t => ({ name: t.name, id: t.id, done: t.done, detail: t.detail || '' })));
        }
        setStreamActive(true);
        setThinking(false);
        setWorkStatus(null);
      } else if (status.active) {
        setThinking(true);
        setWorkStatus('Working...');
      }
    }).catch((e) => { console.warn('recoverStreamState failed:', e); });

    setTimeout(() => textareaRef.current?.focus(), 100);
  }, [activeThread, resetStreaming, setStreamingText, setStreamingTools, stopPolling]); // eslint-disable-line react-hooks/exhaustive-deps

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

  useEffect(() => {
    keepMessagesPinnedRef.current = true;
  }, [activeThread]);

  // Follow new messages only while the reader is at the bottom. Loading
  // earlier messages, or scrolling back to reread, must not yank them down.
  const scrollTimeoutRef = useRef<number>(0);
  useEffect(() => {
    if (!keepMessagesPinnedRef.current || scrollTimeoutRef.current) return;
    scrollTimeoutRef.current = window.setTimeout(() => {
      const scroller = messagesScrollRef.current;
      if (scroller) scroller.scrollTo({ top: scroller.scrollHeight, behavior: 'smooth' });
      scrollTimeoutRef.current = 0;
    }, 60);
  }, [messages, streamingText, thinking]);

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
  }, [activeThread]);

  const loadPastChats = async () => {
    try { setThreads((await api.get<ChatThread[]>('/chat/threads')) || []); }
    catch (e) { console.warn('load past chats failed:', e); }
  };

  // The newest page, grown to cover whatever earlier pages were already
  // opened, so a refresh after a reply never drops what the reader loaded.
  const loadedCountRef = useRef(0);
  loadedCountRef.current = messages.filter(m => !m.id.startsWith('temp-')).length;
  const fetchLatest = async (threadId: string) => {
    const limit = Math.max(MESSAGE_PAGE, loadedCountRef.current + 4);
    const data = (await api.getFresh<ChatMessage[]>(`/chat/threads/${threadId}/messages?limit=${limit}`)) || [];
    if (threadId === activeThreadRef.current) setHasEarlier(data.length >= limit);
    return data;
  };
  const loadMessages = async (threadId: string) => {
    try {
      const data = await fetchLatest(threadId);
      if (threadId === activeThreadRef.current) { setMessages(data); setLoadedThread(threadId); }
    } catch (e) { console.warn('loadMessages failed:', e); }
  };

  // Prepend the page before the oldest loaded message and hold the reader's
  // place: the content above grows, so scrollTop moves by the same amount.
  const loadEarlier = async () => {
    const oldest = messages.find(m => !m.id.startsWith('temp-'));
    const scroller = messagesScrollRef.current;
    if (!activeThread || !oldest || loadingEarlier) return;
    setLoadingEarlier(true);
    try {
      const page = (await api.getFresh<ChatMessage[]>(`/chat/threads/${activeThread}/messages?limit=${EARLIER_PAGE}&before=${oldest.id}`)) || [];
      const before = scroller ? scroller.scrollHeight - scroller.scrollTop : 0;
      keepMessagesPinnedRef.current = false;
      setHasEarlier(page.length >= EARLIER_PAGE);
      setMessages(prev => [...page.filter(p => !prev.some(m => m.id === p.id)), ...prev]);
      requestAnimationFrame(() => {
        if (scroller) scroller.scrollTop = scroller.scrollHeight - before;
      });
    } catch (e) {
      toast('error', e instanceof Error ? e.message : 'Could not load earlier messages');
    } finally {
      setLoadingEarlier(false);
    }
  };
  const loadRoles = async () => { try { const data = await api.get<AgentRole[]>('/agent-roles?enabled=true'); setRoles(data || []); } catch (e) { console.warn('loadRoles failed:', e); setRoles([]); } };
  const handleReaction = async (messageId: string, emoji: string) => {
    try {
      const data = await api.post<{ message_id: string; reactions: { emoji: string; source: string; count: number }[] }>(`/chat/messages/${messageId}/reactions`, { emoji });
      setMessages(prev => prev.map(m => m.id === messageId ? { ...m, reactions: data.reactions } : m));
    } catch (e) { console.warn('handleReaction failed:', e); }
  };

  const finishTurn = () => {
    resetStreaming();
    setStreamActive(false);
    setPendingApproval(null);
    setSubAgentTasks(keepRunning);
    setThinking(false);
    setWorkStatus(null);
    setRoutingIndicator(null);
    setActiveAgentSlug(null);
    stopPolling();
  };

  const pollTick = async (threadId: string, sentMsgId: string) => {
    try {
      const [latest, status] = await Promise.all([
        fetchLatest(threadId),
        api.get<{ active: boolean }>(`/chat/threads/${threadId}/status`),
      ]);
      if (threadId === activeThreadRef.current) setMessages(latest);

      const hasAssistantReply = latest.some(m => m.role === 'assistant' && m.id !== sentMsgId);

      if (status.active) {
        setWorkStatus('Processing...');
        setThinking(true);
      } else if (hasAssistantReply) {
        finishTurn();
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
      if (ticks > 720) { finishTurn(); return; }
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
      attachments: pendingAttachments,
      images: pastedImages,
      directories: attachedDirectories,
    };
    setInput('');
    setPendingAttachments([]);
    setPastedImages([]);
    setAttachedDirectories([]);
    if (textareaRef.current) { textareaRef.current.style.height = 'auto'; }
    return snapshot;
  };

  const deliverMessage = async (msg: QueuedMessage) => {
    const typed = msg.text;
    const threadId = msg.threadId;

    const attachFiles = msg.attachments;
    const images = msg.images;
    const dirs = msg.directories;
    const hasAttachments = attachFiles.length > 0 || dirs.length > 0 || images.length > 0;

    // Reset streaming state
    resetStreaming();
    setStreamActive(false);
    setPendingApproval(null);
    setSubAgentTasks(keepRunning);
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

  const stopThread = async () => {
    if (!activeThread) return;
    try {
      await api.post(`/chat/threads/${activeThread}/stop`);
    } catch (e) { console.warn('stopThread failed:', e); }
  };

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
  const pastChat = !inRoom ? threads.find(t => t.id === activeThread) : undefined;

  return (
    <div className="flex flex-col h-full">
      <Header
        title={inRoom || !activeThread ? 'Team' : (pastChat?.title || 'Chat')}
        actions={
          <>
            <TeamAvatars roles={userRoles} activeSlug={activeAgentSlug} onMention={mentionRole} />
            <PastChats threads={threads} activeId={activeThread} onOpen={(id) => chatNavigate(`/chat/${id}`)} />
          </>
        }
      />
      <div ref={chatRowRef} className="flex flex-1 overflow-hidden relative">
        <div className="flex-1 min-w-0 flex flex-col overflow-hidden relative">
          {activeThread ? (
            <>
              {!inRoom && (
                <div className="flex items-center gap-3 border-b border-border-0 bg-surface-1/90 px-4 py-2">
                  <History className="h-4 w-4 flex-shrink-0 text-text-2" aria-hidden="true" />
                  <p className="min-w-0 flex-1 truncate text-sm text-text-1">This chat is outside the team room.</p>
                  <Button size="sm" variant="secondary" onClick={() => chatNavigate('/chat')}>Back to the team</Button>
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
                {hasEarlier && (
                  <div className="flex justify-center pb-2">
                    <button
                      type="button"
                      onClick={loadEarlier}
                      disabled={loadingEarlier}
                      className="op-edge-pill inline-flex h-9 items-center gap-2 rounded-full px-4 text-sm font-medium text-text-1 cursor-pointer disabled:opacity-60"
                    >
                      {loadingEarlier
                        ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
                        : <ArrowUp className="h-4 w-4" aria-hidden="true" />}
                      Show earlier messages
                    </button>
                  </div>
                )}
                {loadedThread === activeThread && messages.length === 0 && !hasEarlier && !isStreaming && !thinking && (
                  <div className="flex flex-col items-center justify-center min-h-[calc(100vh-320px)] text-center">
                    <div className="w-14 h-14 rounded-2xl bg-gradient-to-br from-accent-primary/20 to-accent-primary/5 flex items-center justify-center mb-5 ring-1 ring-accent-primary/20">
                      <MessageSquare className="w-7 h-7 text-accent-primary" />
                    </div>
                    <h2 className="text-xl font-bold text-text-0 mb-1.5 text-balance">What should the team work on?</h2>
                    <p className="text-sm text-text-2 max-w-sm mb-8 text-balance">
                      Chief picks it up, or tap an agent to ask them directly.
                    </p>
                    {userRoles.length > 0 ? (
                      <div className={`grid gap-2 w-full ${userRoles.length === 4 ? 'grid-cols-2 sm:grid-cols-4 max-w-md' : 'grid-cols-3 max-w-xs'}`}>
                        {(userRoles.length > 6 ? userRoles.slice(0, 5) : userRoles.slice(0, 6)).map(role => (
                          <button
                            key={role.slug}
                            onClick={() => {
                              setInput(prev => `@${role.name} ${prev}`);
                              textareaRef.current?.focus();
                            }}
                            type="button"
                            title={`Ask ${role.name}`}
                            className="group flex flex-col items-center gap-2 p-3 rounded-xl bg-surface-2/60 hover:bg-surface-2 border border-transparent hover:border-border-1 transition-colors cursor-pointer"
                          >
                            <div className="w-10 h-10 rounded-md overflow-hidden ring-1 ring-border-1 group-hover:ring-accent-primary/40 transition-all">
                              <img src={role.avatar_path} alt="" className="w-10 h-10 rounded-md object-cover" />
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
                            type="button"
                            className="group flex flex-col items-center gap-2 p-3 rounded-xl bg-surface-2/60 hover:bg-surface-2 border border-transparent hover:border-border-1 transition-colors cursor-pointer"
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
                {messages.map(msg => (
                    <MessageBubble
                      key={msg.id}
                      message={msg}
                      roles={roles}
                      userAvatarPath={user?.avatar_path}
                      onReact={handleReaction}
                      onOpenThread={setThreadRoot}
                    />
                  ))}
                {/* The lead (usually Chief) sits on top; teammates it brought in
                    branch off below it like a git graph, each in its own live
                    bubble until its saved message loads. */}
                {(isStreaming || liveTeammates.length > 0) && (
                  <div>
                    {isStreaming && (
                    <div className="relative">
                      {liveTeammates.length > 0 && (
                        <span aria-hidden="true" className="absolute left-[19px] top-10 bottom-0 w-0.5 bg-accent-primary/35" />
                      )}
                      <StreamingMessage
                        text={streamingText}
                        tools={streamingTools}
                        cost={costInfo}
                        role={thinkingRole || null}
                        roles={roles}
                      />
                    </div>
                    )}
                    {liveTeammates.map((t, i) => (
                      <div key={t.subagent_id} className="relative pl-12 pt-4">
                        {i < liveTeammates.length - 1 && (
                          <span aria-hidden="true" className="absolute left-[19px] top-0 bottom-0 w-0.5 bg-accent-primary/35" />
                        )}
                        <span aria-hidden="true" className="absolute left-[19px] top-0 h-[38px] w-[29px] rounded-bl-xl border-b-2 border-l-2 border-accent-primary/35" />
                        <StreamingMessage
                          text={t.streaming_text || t.result_preview || ''}
                          tools={[]}
                          cost={null}
                          role={roles.find(r => r.slug === t.agent_slug) || null}
                          roles={roles}
                        />
                      </div>
                    ))}
                    {!isStreaming && !thinking && liveTeammates.some(t => t.status === 'started') && (
                      <button
                        type="button"
                        onClick={stopThread}
                        className="ml-12 mt-2 inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-xs font-medium text-text-2 hover:bg-surface-2 hover:text-text-0 transition-colors cursor-pointer"
                      >
                        <Square className="h-2.5 w-2.5 fill-current" aria-hidden="true" />
                        Stop teammates
                      </button>
                    )}
                  </div>
                )}
                {pendingApproval && (
                  <ApprovalCard
                    approval={pendingApproval}
                    agentName={thinkingRole?.name || 'Hermes'}
                    onDone={() => setPendingApproval(null)}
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
              <div ref={composerAreaRef} className="relative z-10 shrink-0 bg-gradient-to-t from-black/60 via-black/35 to-transparent px-3 pb-3 pt-6 md:px-4 md:pb-4">
                <div className="max-w-[840px] mx-auto relative">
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
                      <p className="flex items-center gap-1.5 px-1 text-xs font-semibold text-text-2">
                        <Clock className="w-3 h-3" aria-hidden="true" />
                        {threadQueue.length} queued — sent one at a time as each reply finishes
                      </p>
                      {threadQueue.map((q, i) => {
                        const extras =
                          q.attachments.length + q.images.length +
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
                    className="op-prompt-box relative rounded-2xl bg-surface-1"
                    data-dragging={dragging ? 'true' : undefined}
                    onDragEnter={(e) => { e.preventDefault(); dragDepthRef.current += 1; setDragging(true); }}
                    onDragOver={(e) => e.preventDefault()}
                    onDragLeave={(e) => {
                      e.preventDefault();
                      dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
                      if (dragDepthRef.current === 0) setDragging(false);
                    }}
                    onDrop={(e) => {
                      e.preventDefault();
                      dragDepthRef.current = 0;
                      setDragging(false);
                      addFiles(Array.from(e.dataTransfer.files));
                    }}
                  >
                  {dragging && (
                    <div className="pointer-events-none absolute inset-0 z-30 flex items-center justify-center rounded-2xl bg-surface-0/80 backdrop-blur-[2px]">
                      <span className="inline-flex items-center gap-2 rounded-xl border border-accent-primary/40 bg-accent-muted px-3.5 py-2 text-sm font-medium text-accent-text">
                        <Paperclip className="h-4 w-4" aria-hidden="true" />
                        Drop to attach
                      </span>
                    </div>
                  )}

                  {/* Attachments: images as thumbnails, files and folders as chips. */}
                  {(pastedImages.length > 0 || pastingImage || pendingAttachments.length > 0 || attachedDirectories.length > 0) && (
                    <div className="flex flex-wrap items-center gap-2 px-4 pt-4">
                      {pastedImages.map(({ image, preview }) => (
                        <div key={image.id} className="group relative">
                          <img
                            src={preview}
                            alt={image.name}
                            title={image.path}
                            className="h-14 max-w-[184px] rounded-xl bg-surface-0 object-contain p-0.5 ring-1 ring-white/[0.14] shadow-[0_4px_14px_rgba(0,0,0,0.35)]"
                          />
                          <RemoveChip label={image.name} onClick={() => removePastedImage(image.id)} />
                        </div>
                      ))}
                      {pastingImage && (
                        <div className="flex h-14 w-14 items-center justify-center rounded-xl ring-1 ring-dashed ring-white/[0.14]">
                          <Loader2 className="h-4 w-4 animate-spin text-text-3" aria-hidden="true" />
                        </div>
                      )}
                      {attachedDirectories.map((dir, i) => (
                        <span key={`dir-${i}`} className="group relative inline-flex h-9 items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.05] px-3 text-xs font-medium text-text-1">
                          <FolderOpen className="h-3.5 w-3.5 text-text-2" aria-hidden="true" />
                          {dir.split('/').filter(Boolean).pop() || dir}
                          <RemoveChip label={dir} onClick={() => setAttachedDirectories(prev => prev.filter((_, j) => j !== i))} />
                        </span>
                      ))}
                      {pendingAttachments.map((file, i) => (
                        <span key={`att-${i}`} className="group relative inline-flex h-9 max-w-[220px] items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.05] px-3 text-xs font-medium text-text-1">
                          <Paperclip className="h-3.5 w-3.5 flex-shrink-0 text-text-2" aria-hidden="true" />
                          <span className="truncate">{file.name}</span>
                          <RemoveChip label={file.name} onClick={() => setPendingAttachments(prev => prev.filter((_, j) => j !== i))} />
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
                    placeholder="Ask anything, or @ a teammate…"
                    aria-label="Type a message"
                    aria-keyshortcuts="Enter"
                    /* Never disabled: typing ahead is the point of the queue,
                       and Enter during a turn queues rather than double-sends. */
                    rows={1}
                    className="block w-full resize-none border-none bg-transparent px-5 pb-2 pt-4 text-base font-medium leading-[1.5] text-text-0 shadow-none placeholder:font-normal placeholder:text-text-3 focus:border-transparent focus:outline-none focus:ring-0 md:text-[17px] min-h-[58px]"
                    style={{ maxHeight: '350px' }}
                  />
                  <div className="flex items-center justify-between gap-2 px-3 pb-3 pt-1">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <EnginePicker threadId={activeThread!} />
                    </div>
                    <div className="flex flex-shrink-0 items-center gap-1">
                      <label className="inline-flex h-8 w-8 items-center justify-center rounded-xl text-text-2 transition-colors hover:bg-white/[0.07] hover:text-text-0 cursor-pointer focus-within:ring-2 focus-within:ring-accent-primary" title="Attach images or files">
                        <Paperclip className="h-4 w-4" aria-hidden="true" />
                        <span className="sr-only">Attach images or files</span>
                        <input
                          ref={attachInputRef}
                          type="file"
                          multiple
                          className="sr-only"
                          onChange={(e) => {
                            if (e.target.files) addFiles(Array.from(e.target.files));
                            e.target.value = '';
                          }}
                        />
                      </label>
                      <button
                        type="button"
                        className="inline-flex h-8 w-8 items-center justify-center rounded-xl text-text-2 transition-colors hover:bg-white/[0.07] hover:text-text-0 cursor-pointer"
                        title="Attach a folder"
                        aria-label="Attach a folder"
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
                        <FolderPlus className="h-4 w-4" aria-hidden="true" />
                      </button>
                      {(thinking || isStreaming) ? (
                        <>
                          {/* Queueing keeps its own button rather than replacing
                              Stop: interrupting and lining up the next message are
                              opposite intents and must not share a target. */}
                          {input.trim() && (
                            <button
                              type="button"
                              onClick={sendMessage}
                              className="op-orb op-orb--queue ml-1 inline-flex h-8 w-8 items-center justify-center rounded-xl cursor-pointer"
                              title="Queue: sends when this reply finishes"
                              aria-label="Queue message"
                            >
                              <CornerDownLeft className="h-3.5 w-3.5" aria-hidden="true" />
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={stopThread}
                            className="op-orb op-orb--stop ml-1 inline-flex h-8 w-8 items-center justify-center rounded-xl cursor-pointer"
                            title="Stop"
                            aria-label="Stop generation"
                          >
                            <Square className="h-3 w-3 fill-current" aria-hidden="true" />
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          onClick={sendMessage}
                          disabled={!input.trim() || sending}
                          className="op-orb op-orb--send ml-1 inline-flex h-8 w-8 items-center justify-center rounded-xl cursor-pointer"
                          aria-label="Send message"
                        >
                          {sending ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <ArrowUp className="h-4 w-4 stroke-[2.5]" aria-hidden="true" />}
                        </button>
                      )}
                    </div>
                  </div>
                  </div>
                </div>
              </div>
            </>
          ) : (
            <div className="flex flex-1 items-center justify-center" role="status">
              <Loader2 className="h-6 w-6 animate-spin text-accent-primary" aria-hidden="true" />
              <span className="sr-only">Opening the team room</span>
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
      </div>
    </div>
  );
}
