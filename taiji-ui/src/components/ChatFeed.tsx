import { useCallback, useEffect, useMemo, useRef } from 'react';
import type { ChatTurn, InFlightTurn } from '../types/protocol';
import { visibleActivityEvents } from '../lib/activityVisibility';
import { isNearBottom, shouldAutoScroll } from '../lib/autoScroll';
import { renderMarkdown } from '../lib/markdown';
import { TaijiLogo } from './TaijiLogo';
import { ActivityTrace } from './ActivityTrace';
import { ThinkingIndicator } from './ThinkingIndicator';
import { AssistantMessage } from './AssistantMessage';
import { UserMessage } from './UserMessage';
import { TurnMetricsRow } from './TurnMetricsRow';

interface ChatFeedProps {
  turns: ChatTurn[];
  inFlight: InFlightTurn | null;
  running: boolean;
  workDir: string;
  modelLabel?: string;
  onQuickAction: (prompt: string) => void;
  onRedoTurn?: (userPrompt: string) => void;
  onBranchTurn?: () => void;
  onEditUser?: (text: string) => void;
}

const QUICK_ACTIONS = [
  {
    key: '1/c',
    icon: '◈',
    colorVar: 'var(--quick-code)',
    label: 'Index codebase',
    prompt: 'Index this codebase and give me a concise architectural overview.',
  },
  {
    key: '2/t',
    icon: '❖',
    colorVar: 'var(--quick-test)',
    label: 'Generate tests',
    prompt: 'Generate tests for the code I have been working on and summarize any gaps.',
  },
  {
    key: '3/g',
    icon: '⎇',
    colorVar: 'var(--quick-git)',
    label: 'Analyze git diff',
    prompt: 'Analyze the current git diff and summarize the changes.',
  },
];

function assistantTitle(author?: string, modelLabel?: string): string {
  const base = author?.trim() || 'Taiji';
  if (!modelLabel?.trim() || base.includes(modelLabel)) return base;
  return `${base} (${modelLabel})`;
}

function MarkdownView({ text }: { text: string }) {
  const html = useMemo(() => renderMarkdown(text), [text]);
  return <div className="md-body" dangerouslySetInnerHTML={{ __html: html }} />;
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    /* ignore */
  }
}

export function ChatFeed({
  turns,
  inFlight,
  running,
  workDir,
  modelLabel,
  onQuickAction,
  onRedoTurn,
  onBranchTurn,
  onEditUser,
}: ChatFeedProps) {
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const stickToBottomRef = useRef(true);
  const lastRunKeyRef = useRef<string>('');

  const inFlightActivity = visibleActivityEvents(inFlight?.events);
  const toolsStarted = inFlightActivity.length > 0;
  const showWaitSpinner =
    running && !toolsStarted && !inFlight?.answer_text?.trim();

  const handleScroll = useCallback(() => {
    const el = scrollContainerRef.current;
    if (!el) return;
    stickToBottomRef.current = isNearBottom(el.scrollTop, el.clientHeight, el.scrollHeight);
  }, []);

  useEffect(() => {
    const el = scrollContainerRef.current;
    if (!el) return;

    const runKey = inFlight ? `inflight:${inFlight.run_id || inFlight.goal}` : `turns:${turns.length}`;
    const isNewTurnOrRun = runKey !== lastRunKeyRef.current && Boolean(inFlight);
    lastRunKeyRef.current = runKey;

    if (isNewTurnOrRun) {
      stickToBottomRef.current = true;
    }

    if (shouldAutoScroll({ stickToBottom: stickToBottomRef.current, isNewTurnOrRun })) {
      el.scrollTop = el.scrollHeight;
    }
  }, [turns.length, inFlight?.run_id, inFlight?.goal, inFlight?.answer_text, inFlight?.thinking_text, inFlight?.events?.length]);

  const isEmpty = turns.length === 0 && !inFlight;

  if (isEmpty) {
    return (
      <div className="chat-scroll is-empty" data-testid="chat.middle-pane">
        <div className="chat-stream-column empty-state" data-testid="chat.empty-state">
          <TaijiLogo />
          {workDir && <div className="empty-workdir">{workDir}</div>}
          <div className="quick-actions">
            {QUICK_ACTIONS.map((qa) => (
              <button
                key={qa.key}
                type="button"
                className="quick-pill"
                onClick={() => onQuickAction(qa.prompt)}
              >
                <span className="quick-pill-left">
                  <span className="quick-pill-icon" style={{ color: qa.colorVar }}>
                    {qa.icon}
                  </span>
                  <span className="quick-pill-label">{qa.label}</span>
                </span>
                <span className="quick-pill-key">{qa.key}</span>
              </button>
            ))}
          </div>
          <div className="empty-start-hint">Send a message to start</div>
        </div>
      </div>
    );
  }

  return (
    <div
      ref={scrollContainerRef}
      className="chat-scroll"
      data-testid="chat.middle-pane"
      onScroll={handleScroll}
    >
      <div className="chat-stream-column">
        {turns.map((turn, idx) => {
          const activity = visibleActivityEvents(turn.activity);
          const hasAssistantBody = Boolean(turn.assistant?.trim());
          const title = assistantTitle(turn.assistant_author_label, modelLabel);

          return (
            <div key={idx} className="turn-pair">
              {turn.user ? (
                <div className="msg-row is-user">
                  <UserMessage text={turn.user} sentAt={turn.user_sent_at} />
                  <div className="user-actions">
                    {onEditUser ? (
                      <button type="button" className="turn-action-btn" title="Edit" onClick={() => onEditUser(turn.user)}>
                        ✎
                      </button>
                    ) : null}
                    <button type="button" className="turn-action-btn" title="Copy" onClick={() => void copyText(turn.user)}>
                      ⧉
                    </button>
                  </div>
                </div>
              ) : null}
              {(hasAssistantBody || activity.length > 0) && (
                <div className="msg-row is-assistant">
                  <div className="msg-assistant-stream">
                    {activity.length > 0 ? (
                      <ActivityTrace
                        events={turn.activity}
                        actorLabel={title}
                        pipelineTitle={!hasAssistantBody ? title : undefined}
                      />
                    ) : null}
                    {hasAssistantBody ? (
                      <AssistantMessage
                        title={title}
                        footer={
                          <TurnMetricsRow
                            metrics={turn.metrics}
                            onRedo={
                              onRedoTurn && turn.user
                                ? () => onRedoTurn(turn.user)
                                : undefined
                            }
                            onCopy={() => void copyText(turn.assistant)}
                            onBranch={onBranchTurn}
                          />
                        }
                      >
                        <MarkdownView text={turn.assistant} />
                      </AssistantMessage>
                    ) : (
                      <TurnMetricsRow metrics={turn.metrics} actionsDisabled />
                    )}
                  </div>
                </div>
              )}
            </div>
          );
        })}

        {inFlight ? (
          <div className="turn-pair is-inflight">
            {inFlight.goal ? (
              <div className="msg-row is-user">
                <UserMessage text={inFlight.goal} sentAt={inFlight.user_sent_at} />
              </div>
            ) : null}
            <div className="msg-row is-assistant">
              <div className="msg-assistant-stream is-streaming">
                {inFlightActivity.length > 0 ? (
                  <ActivityTrace
                    events={inFlight.events}
                    actorLabel={assistantTitle('Taiji', modelLabel)}
                    pipelineTitle={
                      !inFlight.answer_text?.trim()
                        ? assistantTitle('Taiji', modelLabel)
                        : undefined
                    }
                    generating={running && !inFlight.answer_text?.trim()}
                  />
                ) : null}
                <ThinkingIndicator active={showWaitSpinner} />
                {inFlight.thinking_text ? (
                  <details className="thinking-box" open={!inFlight.answer_text}>
                    <summary className="thinking-summary">Thinking…</summary>
                    <pre className="thinking-pre">{inFlight.thinking_text}</pre>
                  </details>
                ) : null}
                {inFlight.answer_text?.trim() ? (
                  <AssistantMessage title={assistantTitle('Taiji', modelLabel)} streaming>
                    <MarkdownView text={inFlight.answer_text} />
                  </AssistantMessage>
                ) : null}
              </div>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
}