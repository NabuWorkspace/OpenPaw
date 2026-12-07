import { useState, useEffect, useRef, type ReactNode } from 'react';
import { DollarSign, Zap, Download, Wrench, Minimize2, OctagonX, MessageSquare, UserRound } from 'lucide-react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import type { ChatMessage, AgentRole, Reaction } from '../../lib/api';
import { api } from '../../lib/api';
import { cleanToolColons, resolveMessageRole, type StreamingTool, type CostInfo } from '../../lib/chatUtils';
import { mentionComponents } from './MentionSystem';
import { ToolActivityPanel, StreamingToolPanel } from './ToolPanels';
import { EmojiPicker } from './EmojiPicker';
import { localFileSrc, splitPastedImages } from './messageDisplay';

function ReactionBar({ reactions, onReact, trailing, meta, end }: { reactions?: Reaction[]; onReact: (emoji: string) => void; trailing?: ReactNode; meta?: ReactNode; end?: boolean }) {
  return (
    <div className={`flex items-center gap-1 mt-1 px-1 flex-wrap min-h-6 ${end ? 'justify-end' : ''}`}>
      {reactions && reactions.length > 0 && reactions.map((r) => (
        <button
          key={`${r.emoji}-${r.source}`}
          onClick={() => onReact(r.emoji)}
          title={r.source !== 'user' ? `@${r.source}` : undefined}
          className={`inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded-full text-sm border cursor-pointer transition-colors ${
            r.source === 'user'
              ? 'bg-accent-muted border-accent-primary text-accent-primary'
              : 'bg-surface-2 border-border-1 text-text-2'
          } hover:bg-surface-2`}
        >
          <span>{r.emoji}</span>
          {r.count > 1 && <span className="text-xs">{r.count}</span>}
        </button>
      ))}
      <span className="opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100 transition-opacity op-touch-visible inline-flex">
        <EmojiPicker onSelect={onReact} />
      </span>
      {trailing}
      {meta && <span className="flex items-center gap-2 px-1 text-[10px] text-text-3">{meta}</span>}
    </div>
  );
}

function ThreadAction({
  message,
  roles,
  userAvatarPath,
  onOpen,
}: {
  message: ChatMessage;
  roles: AgentRole[];
  userAvatarPath?: string;
  onOpen?: () => void;
}) {
  const count = message.thread_reply_count ?? 0;
  const [replies, setReplies] = useState<ChatMessage[]>([]);

  useEffect(() => {
    const childThreadId = message.child_thread_id;
    if (!childThreadId || count === 0) {
      return;
    }
    let cancelled = false;
    api.get<ChatMessage[]>(`/chat/threads/${childThreadId}/messages`)
      .then((next) => {
        if (!cancelled) setReplies(Array.isArray(next) ? next : []);
      })
      .catch(() => {
        // The reply count remains useful if participant previews cannot load.
      });
    return () => { cancelled = true; };
  }, [count, message.child_thread_id]);

  if (!onOpen) return null;
  const label = count > 0
    ? `Open thread with ${count} ${count === 1 ? 'reply' : 'replies'}`
    : 'Reply in thread';

  const participantMap = new Map<string, { label: string; avatarPath?: string }>();
  for (const participantMessage of [message, ...replies]) {
    if (participantMessage.role === 'user') {
      participantMap.set('user', { label: 'You', avatarPath: userAvatarPath });
      continue;
    }
    if (participantMessage.role !== 'assistant') continue;
    const role = resolveMessageRole(roles, participantMessage.agent_role_slug);
    const key = participantMessage.agent_role_slug || 'assistant';
    participantMap.set(key, {
      label: role?.name || 'Assistant',
      avatarPath: role?.avatar_path || '/gateway-avatar.png',
    });
  }
  const participants = [...participantMap.entries()];
  const shownParticipants = participants.slice(0, 4);
  const hiddenParticipantCount = participants.length - shownParticipants.length;

  return (
    <button
      type="button"
      onClick={onOpen}
      aria-label={label}
      title={label}
      className={`inline-flex items-center gap-1 rounded-full border px-1.5 py-0.5 text-xs transition-colors active:translate-y-px ${
        count > 0
          ? 'border-accent-primary/30 bg-accent-muted text-accent-primary hover:bg-accent-primary/20'
          : 'border-transparent text-text-3 hover:border-border-1 hover:bg-surface-2 hover:text-text-1 opacity-0 group-hover/msg:opacity-100 group-focus-within/msg:opacity-100 transition-opacity op-touch-visible'
      }`}
    >
      {count > 0 && shownParticipants.length > 0 && (
        <span className="mr-0.5 flex -space-x-1.5" aria-hidden="true">
          {shownParticipants.map(([key, participant]) => (
            participant.avatarPath ? (
              <img
                key={key}
                src={participant.avatarPath}
                alt=""
                title={participant.label}
                className="h-5 w-5 rounded-full border border-surface-0 bg-surface-2 object-cover"
              />
            ) : (
              <span
                key={key}
                title={participant.label}
                className="flex h-5 w-5 items-center justify-center rounded-full border border-surface-0 bg-surface-2 text-text-2"
              >
                <UserRound className="h-3 w-3" />
              </span>
            )
          ))}
          {hiddenParticipantCount > 0 && (
            <span className="flex h-5 min-w-5 items-center justify-center rounded-full border border-surface-0 bg-surface-3 px-1 text-[9px] font-semibold text-text-2">
              +{hiddenParticipantCount}
            </span>
          )}
        </span>
      )}
      <MessageSquare className="h-3.5 w-3.5" aria-hidden="true" />
      {count > 0 && <span className="tabular-nums">{count}</span>}
    </button>
  );
}

/** Minimum time a status label stays on screen before it may be replaced. */
const STATUS_LABEL_HOLD_MS = 600;

/**
 * Holds a label for a short minimum before letting the next one through.
 *
 * The activity line can flip between "Thinking…", "Working…" and tool activity
 * several times a second while a turn runs. Rendering every change reads as a
 * flicker, so a new label waits out the remainder of the hold and only the
 * latest pending value is applied — a burst of changes settles on the final
 * one rather than replaying the whole sequence.
 */
function useHeldLabel(label: string): string {
  const [shown, setShown] = useState(label);
  // 0 until the first swap; set inside the effect so render stays pure.
  const shownAtRef = useRef(0);

  useEffect(() => {
    if (label === shown) return;
    if (shownAtRef.current === 0) shownAtRef.current = Date.now();
    const elapsed = Date.now() - shownAtRef.current;
    const wait = Math.max(0, STATUS_LABEL_HOLD_MS - elapsed);
    const timer = setTimeout(() => {
      shownAtRef.current = Date.now();
      setShown(label);
    }, wait);
    return () => clearTimeout(timer);
  }, [label, shown]);

  return shown;
}

function ThinkingIndicator({ label = 'Thinking…' }: { label?: string }) {
  const shown = useHeldLabel(label);
  return (
    <div className="status-row flex items-center gap-2 px-1 py-1.5" aria-live="polite">
      <div className="flex items-center gap-1">
        {[0, 150, 300].map((d) => (
          <span
            key={d}
            className="w-1.5 h-1.5 rounded-full bg-accent-primary animate-bounce"
            style={{ animationDelay: `${d}ms` }}
          />
        ))}
      </div>
      {/* Keyed on the text so React remounts it and the fade replays. */}
      <span key={shown} className="status-label-swap text-sm text-text-2 font-medium">
        {shown}
      </span>
    </div>
  );
}

export function AgentAvatar({ role, active = false }: { role: AgentRole | null; active?: boolean }) {
  return (
    <div className="relative flex h-10 w-10 flex-shrink-0 items-center justify-center overflow-hidden rounded-xl bg-surface-2/90 ring-1 ring-border-1">
      {role ? (
        <img src={role.avatar_path} alt={role.name} className="h-10 w-10 rounded-xl object-cover" />
      ) : !active ? (
        <img src="/gateway-avatar.png" alt="AI" className="h-10 w-10 rounded-xl object-cover" />
      ) : (
        <span className="h-4 w-4 animate-pulse rounded-full bg-surface-3" aria-hidden="true" />
      )}
    </div>
  );
}

export function StreamingMessage({ text, tools, cost, role, roles }: {
  text: string;
  tools: StreamingTool[];
  cost: CostInfo | null;
  role: AgentRole | null;
  roles: AgentRole[];
}) {
  return (
    <div className="streaming-entrance flex flex-col md:flex-row gap-1 md:gap-3">
      <div className="flex items-center gap-2 md:block">
        {/* Neutral placeholder until the working agent is known. */}
        <AgentAvatar role={role} active />
        {role ? (
          <p className="text-sm font-semibold text-accent-primary md:hidden">{role.name}</p>
        ) : (
          <span className="h-3 w-20 rounded bg-surface-2 animate-pulse md:hidden" aria-hidden="true" />
        )}
      </div>
      <div className="max-w-full md:max-w-[75%]">
        {role ? (
          <p className="text-xs font-medium text-accent-primary mb-0.5 px-1 hidden md:block">{role.name}</p>
        ) : (
          <span className="mb-0.5 mx-1 hidden md:block h-3 w-24 rounded bg-surface-2 animate-pulse" aria-hidden="true" />
        )}
        {text ? (
          <div className="chat-bubble rounded-2xl rounded-tl-md px-4 py-2.5 text-base font-medium text-text-1">
            <div className="prose-chat">
              <ReactMarkdown remarkPlugins={[remarkGfm]} components={mentionComponents(roles)}>{cleanToolColons(text, tools.length > 0)}</ReactMarkdown>
              {tools.length > 0 ? (
                // This turn is using tools — keep "Working…" visible through the
                // gaps between tool calls (when all are done but the model is
                // still working) instead of dropping to a lone blinking cursor.
                <ThinkingIndicator label="Working…" />
              ) : (
                <span className="inline-block w-0.5 h-4 bg-accent-primary animate-pulse ml-0.5 align-text-bottom" />
              )}
            </div>
          </div>
        ) : (
          <ThinkingIndicator />
        )}
        <StreamingToolPanel tools={tools} />
        {cost && (
          <div className="flex items-center gap-3 mt-2 px-1 text-[10px] text-text-3">
            <span className="flex items-center gap-1"><DollarSign className="w-3 h-3" />${cost.total_cost_usd.toFixed(4)}</span>
            {cost.usage && (
              <span className="flex items-center gap-1"><Zap className="w-3 h-3" />{((cost.usage.input_tokens || 0) + (cost.usage.output_tokens || 0)).toLocaleString()} tokens</span>
            )}
            {cost.num_turns && cost.num_turns > 1 && (
              <span>{cost.num_turns} turns</span>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

function UserMessageBubble({ message, roles, userAvatarPath, onReact, onOpenThread }: { message: ChatMessage; roles: AgentRole[]; userAvatarPath?: string; onReact?: (messageId: string, emoji: string) => void; onOpenThread?: (message: ChatMessage) => void }) {
  const [expanded, setExpanded] = useState(false);
  const [clamped, setClamped] = useState(false);
  const contentRef = useRef<HTMLDivElement>(null);

  const { text, images } = splitPastedImages(message.content);

  useEffect(() => {
    const el = contentRef.current;
    if (el) setClamped(el.scrollHeight > el.clientHeight);
  }, [message.content]);

  return (
    <div className="group/msg flex flex-col items-end md:flex-row md:justify-end gap-1 md:gap-3">
      <div className="max-w-[90%] md:max-w-[75%]">
        <div
          className="chat-bubble rounded-2xl rounded-tr-md px-4 py-2.5 text-base font-medium text-text-1 cursor-pointer"
          onClick={() => clamped && setExpanded(!expanded)}
        >
          <div
            ref={contentRef}
            className={`prose-chat prose-chat-user ${!expanded ? 'line-clamp-5' : ''}`}
          >
            <ReactMarkdown remarkPlugins={[remarkGfm]} components={mentionComponents(roles)}>{text}</ReactMarkdown>
          </div>
          {images.length > 0 && (
            <div className={`flex flex-wrap gap-2 ${text ? 'mt-2.5' : ''}`}>
              {images.map(img => (
                <img
                  key={img.path}
                  src={localFileSrc(img.path)}
                  alt={img.name}
                  title={img.name}
                  loading="lazy"
                  className="max-h-40 max-w-[220px] rounded-lg border border-border-1 object-cover"
                />
              ))}
            </div>
          )}
          {clamped && (
            <button className="text-xs text-accent-primary mt-1 hover:underline cursor-pointer">
              {expanded ? 'Show less' : 'Show more'}
            </button>
          )}
        </div>
        <ReactionBar
          reactions={message.reactions}
          onReact={(emoji) => onReact?.(message.id, emoji)}
          trailing={<ThreadAction message={message} roles={roles} userAvatarPath={userAvatarPath} onOpen={onOpenThread ? () => onOpenThread(message) : undefined} />}
          meta={<time dateTime={message.created_at}>{new Date(message.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time>}
          end
        />
      </div>
    </div>
  );
}

/**
 * The summary left behind by context compaction. It stands in for messages that
 * no longer exist, so it gets a labelled 2px accent border rather than looking
 * like just another reply in the thread.
 */
function ChatSummaryBubble({ message, roles }: { message: ChatMessage; roles: AgentRole[] }) {
  // mb-8 gives a generous bottom gap so the summary reads as a divider between
  // the compacted history and what follows, not as part of the next message.
  return (
    <div className="mt-2 mb-8">
      {/* Dark, near-opaque fill: the page background art shows through a
          transparent card and makes the summary text hard to read. */}
      <div className="rounded-2xl border-2 border-accent-primary bg-surface-0/95 overflow-hidden">
        <div className="flex items-center gap-2 px-4 py-2 border-b-2 border-accent-primary/40 bg-black/30">
          <Minimize2 className="w-3.5 h-3.5 text-accent-primary flex-shrink-0" aria-hidden="true" />
          <span className="text-xs font-semibold text-accent-primary">
            Chat summary
          </span>
          <span className="text-[10px] text-text-3 ml-auto">
            Earlier messages were compacted
          </span>
        </div>
        <div className="px-6 py-6 md:px-8 md:py-7 text-base font-medium text-text-1">
          <div className="prose-chat prose-measure">
            <ReactMarkdown remarkPlugins={[remarkGfm]} components={mentionComponents(roles)}>{message.content}</ReactMarkdown>
          </div>
        </div>
      </div>
    </div>
  );
}

export function MessageBubble({ message, roles, userAvatarPath, onReact, onOpenThread }: { message: ChatMessage; roles: AgentRole[]; userAvatarPath?: string; onReact?: (messageId: string, emoji: string) => void; onOpenThread?: (message: ChatMessage) => void }) {
  const isUser = message.role === 'user';
  const role = resolveMessageRole(roles, message.agent_role_slug);

  const [toolsOpen, setToolsOpen] = useState(false);

  if (isUser) return <UserMessageBubble message={message} roles={roles} userAvatarPath={userAvatarPath} onReact={onReact} onOpenThread={onOpenThread} />;
  if (message.role === 'system') return <ChatSummaryBubble message={message} roles={roles} />;

  const toolCalls = message.tool_calls ?? [];
  const hasTools = toolCalls.length > 0;

  return (
    <div className="group/msg flex flex-col md:flex-row gap-1 md:gap-3">
      <div className="flex items-center gap-2 md:block">
        <AgentAvatar role={role} />
        {role && (
          <p className="text-sm font-semibold text-accent-primary md:hidden">{role.name}</p>
        )}
      </div>
      <div className="max-w-full md:max-w-[75%]">
        {role && (
          <p className="text-xs font-medium text-accent-primary mb-0.5 px-1 hidden md:block">{role.name}</p>
        )}
        <>
            <div className="chat-bubble rounded-2xl rounded-tl-md px-5 py-4 md:px-6 md:py-5 text-base font-medium text-text-1">
              <div className="prose-chat">
                <ReactMarkdown remarkPlugins={[remarkGfm]} components={mentionComponents(roles)}>{cleanToolColons(message.content, (message.tool_calls?.length ?? 0) > 0)}</ReactMarkdown>
              </div>
              {/* Inside the bubble, under the text: this reply is partial, and
                  saying so next to the words is the only way to tell. */}
              {message.stopped && (
                <div className="mt-3 pt-2.5 border-t border-border-0 flex items-center gap-1.5 text-[11px] font-semibold text-text-3">
                  <OctagonX className="w-3 h-3 flex-shrink-0" aria-hidden="true" />
                  <span>Stopped by you — this reply is incomplete</span>
                </div>
              )}
            </div>
            {message.image_url && (
              <div className="mt-2 px-1">
                <div className="relative group inline-block rounded-xl overflow-hidden border border-border-1">
                  <img
                    src={message.image_url}
                    alt="Generated image"
                    className="max-w-full max-h-[400px] rounded-xl object-contain"
                  />
                  <a
                    href={message.image_url}
                    download
                    className="absolute top-2 right-2 p-1.5 rounded-lg bg-black/50 text-white opacity-0 group-hover:opacity-100 transition-opacity hover:bg-black/70"
                    title="Download image"
                  >
                    <Download className="w-4 h-4" />
                  </a>
                </div>
              </div>
            )}
        </>
        {hasTools && toolsOpen && (
          <ToolActivityPanel tools={toolCalls} defaultExpanded />
        )}
        <ReactionBar
          reactions={message.reactions}
          onReact={(emoji) => onReact?.(message.id, emoji)}
          trailing={
            <>
              {hasTools && (
                <button
                  type="button"
                  onClick={() => setToolsOpen((o) => !o)}
                  aria-expanded={toolsOpen}
                  aria-label={toolsOpen ? 'Hide tool calls' : 'Show tool calls'}
                  title={`${toolCalls.length} tool call${toolCalls.length !== 1 ? 's' : ''}`}
                  className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded-full text-sm border cursor-pointer transition-colors ${
                    toolsOpen
                      ? 'bg-surface-2 border-border-1 text-text-1'
                      : 'border-transparent text-text-3 hover:text-text-1 hover:bg-surface-2'
                  }`}
                >
                  <Wrench className="w-3.5 h-3.5" />
                  {toolCalls.length > 1 && <span className="text-xs">{toolCalls.length}</span>}
                </button>
              )}
              <ThreadAction message={message} roles={roles} userAvatarPath={userAvatarPath} onOpen={onOpenThread ? () => onOpenThread(message) : undefined} />
            </>
          }
          meta={
            <>
              <time dateTime={message.created_at}>{new Date(message.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time>
              {message.cost_usd > 0 && (
                <>
                  <span className="flex items-center gap-0.5"><DollarSign className="w-2.5 h-2.5" />{message.cost_usd.toFixed(4)}</span>
                  <span className="flex items-center gap-0.5"><Zap className="w-2.5 h-2.5" />{((message.input_tokens || 0) + (message.output_tokens || 0)).toLocaleString()} tokens</span>
                </>
              )}
            </>
          }
        />
      </div>
    </div>
  );
}
