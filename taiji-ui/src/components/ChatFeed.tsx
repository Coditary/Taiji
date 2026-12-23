import { useCallback, useEffect, useMemo, useRef } from 'react';
import type { ChatTurn, InFlightTurn, TurnMetrics } from '../types/protocol';
import { visibleActivityEvents } from '../lib/activityVisibility';
import { isNearBottom, shouldAutoScroll } from '../lib/autoScroll';
import { renderMarkdown } from '../lib/markdown';
import { parsePersonaSegments } from '../lib/personaSegments';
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
  onSpeakTurn?: (turnKey: string, text: string) => void;
  speakingTurnKey?: string | null;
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

function splitAgentAndModel(author?: string, modelLabel?: string): { agent: string; model: string } {
  const raw = (author || '').trim();
  const parenStart = raw.indexOf(' (');
  const parenEnd = raw.lastIndexOf(')');
  if (parenStart > 0 && parenEnd > parenStart + 2) {
    return {
      agent: raw.slice(0, parenStart).trim(),
      model: raw.slice(parenStart + 2, parenEnd).trim(),
    };
  }
  return {
    agent: raw || 'Taiji',
    model: (modelLabel || '').trim(),
  };
}

function recordedTurnModelLabel(
  metrics?: TurnMetrics,
  fallbackAuthor?: string,
): { agent: string; model: string } {
  // Never fall back to the currently selected live model on finished historical turns.
  const parsed = splitAgentAndModel(fallbackAuthor, '');
  const recordedModel = metrics?.model?.trim() || metrics?.provider?.trim() || '';
  const thinking = metrics?.thinking_level?.trim() || '';
  const hasThinking = Boolean(thinking && thinking.toLowerCase() !== 'off');
  if (recordedModel) {
    return {
      agent: parsed.agent,
      model: hasThinking ? `${recordedModel} · ${thinking}` : recordedModel,
    };
  }
  if (hasThinking && parsed.model) {
    return {
      agent: parsed.agent,
      model: `${parsed.model} · ${thinking}`,
    };
  }
  return parsed;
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
  onSpeakTurn,
  speakingTurnKey,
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
          const title = assistantTitle(turn.assistant_author_label, turn.metrics?.model);
          const identity = recordedTurnModelLabel(turn.metrics, turn.assistant_author_label);
          const segments = hasAssistantBody ? parsePersonaSegments(turn.assistant) : [];
          const turnKey = `turn:${idx}`;
          const metricsNode = (
            <TurnMetricsRow
              metrics={turn.metrics}
              agentLabel={identity.agent}
              modelLabel={identity.model}
              isSpeaking={speakingTurnKey === turnKey}
              onSpeak={
                onSpeakTurn && hasAssistantBody
                  ? () => onSpeakTurn(turnKey, turn.assistant)
                  : undefined
              }
              onRedo={
                onRedoTurn && turn.user
                  ? () => onRedoTurn(turn.user)
                  : undefined
              }
              onCopy={() => void copyText(turn.assistant)}
              onBranch={onBranchTurn}
            />
          );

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
                      segments.length > 1 || (segments.length === 1 && segments[0].persona) ? (
                        <div className="persona-stack">
                          {segments.map((seg, sIdx) => (
                            <AssistantMessage
                              key={sIdx}
                              title={seg.persona}
                              footer={sIdx === segments.length - 1 ? metricsNode : undefined}
                            >
                              <MarkdownView text={seg.content} />
                            </AssistantMessage>
                          ))}
                        </div>
                      ) : (
                        <AssistantMessage title="" footer={metricsNode}>
                          <MarkdownView text={turn.assistant} />
                        </AssistantMessage>
                      )
                    ) : (
                      <TurnMetricsRow
                        metrics={turn.metrics}
                        agentLabel={identity.agent}
                        modelLabel={identity.model}
                        actionsDisabled
                      />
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
                {inFlight.answer_text?.trim() ? (() => {
                  const streamSegments = parsePersonaSegments(inFlight.answer_text);
                  if (streamSegments.length > 1 || (streamSegments.length === 1 && streamSegments[0].persona)) {
                    return (
                      <div className="persona-stack">
                        {streamSegments.map((seg, sIdx) => (
                          <AssistantMessage
                            key={sIdx}
                            title={seg.persona}
                            streaming={sIdx === streamSegments.length - 1}
                          >
                            <MarkdownView text={seg.content} />
                          </AssistantMessage>
                        ))}
                      </div>
                    );
                  }
                  return (
                    <AssistantMessage title="" streaming>
                      <MarkdownView text={inFlight.answer_text} />
                    </AssistantMessage>
                  );
                })() : null}
              </div>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
}