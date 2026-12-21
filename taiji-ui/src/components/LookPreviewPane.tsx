import { useMemo, useRef } from 'react';
import type { AgentEvent, ApplyWebSettingsRequest, TurnMetrics } from '../types/protocol';
import { mergeAppearance } from '../lib/appearance';
import { AppearanceProvider } from '../lib/appearanceContext';
import {
  PREVIEW_ZONE_META,
  settingAutoExpandsTools,
  type PreviewZone,
} from '../lib/lookPreviewZones';
import { ActivityTrace } from './ActivityTrace';
import { AssistantMessage } from './AssistantMessage';
import { Composer } from './Composer';
import { TurnMetricsRow } from './TurnMetricsRow';
import { UserMessage } from './UserMessage';

interface LookPreviewPaneProps {
  draft: ApplyWebSettingsRequest;
  focusedSettingKey: string | null;
}

const MOCK_SENT_AT = '2026-12-21T12:04:00.000Z';

const MOCK_METRICS: TurnMetrics = {
  duration_ms: 12000,
  prompt_eval_ms: 2100,
  eval_ms: 400,
  completion_tokens: 18,
  eval_tokens_per_second: 42.5,
};

const MOCK_DIFF = [
  '--- a/src/auth.rs',
  '+++ b/src/auth.rs',
  '@@ -10,8 +10,8 @@',
  ' pub fn check_auth(tok: &Token) -> Result {',
  '     let now = SystemTime::now();',
  '-    if !tok { return err }',
  '-    return ok(tok)',
  '+    if !tok.valid() { return err }',
  '+    return ok(tok.claims())',
  '     // save verified session',
  '     Ok(claims)',
  ' }',
].join('\n');

const MOCK_EVENTS: AgentEvent[] = [
  {
    type: 'tool_call',
    tool: 'read_file',
    args: JSON.stringify({ path: 'src/auth.rs', lines: '1-24' }),
    text: '{"file":"src/auth.rs","lines":24,"ok":true}',
    duration_ms: 180,
  },
  {
    type: 'tool_call',
    tool: 'edit_file',
    args: JSON.stringify({ path: 'src/auth.rs' }),
    text: 'Updated src/auth.rs (+2 -2)',
    diff: MOCK_DIFF,
    duration_ms: 420,
  },
];

function spacingToRem(lines: number | undefined): string {
  const n = Math.max(0, Math.min(4, lines ?? 0));
  if (n === 0) return '0.35rem';
  if (n === 1) return '0.85rem';
  return `${0.35 + n * 0.35}rem`;
}

export function LookPreviewPane({ draft, focusedSettingKey }: LookPreviewPaneProps) {
  const composerRef = useRef<HTMLTextAreaElement>(null);

  const previewPrefs = useMemo(() => mergeAppearance(draft), [draft]);
  const autoExpand = focusedSettingKey ? settingAutoExpandsTools(focusedSettingKey) : false;

  const isPresentation = focusedSettingKey === 'presentation';
  const activeZone: PreviewZone = useMemo(() => {
    if (!focusedSettingKey) return 'chat.prompt';
    if (focusedSettingKey === 'file_diff_layout') return 'chat.file_diff';
    if (focusedSettingKey === 'turn_metrics_show_actions') return 'chat.turn_actions';
    if (focusedSettingKey.startsWith('user_message_') || focusedSettingKey === 'sticky_user_message') {
      return 'chat.user_message';
    }
    if (
      focusedSettingKey === 'tool_call_density' ||
      focusedSettingKey.startsWith('activity_') ||
      focusedSettingKey.startsWith('tool_expand_')
    ) {
      return 'chat.tool_activity';
    }
    if (
      focusedSettingKey === 'presentation' ||
      focusedSettingKey.startsWith('assistant_message_') ||
      focusedSettingKey === 'message_spacing_lines' ||
      focusedSettingKey === 'message_timestamps' ||
      focusedSettingKey === 'message_time_clock' ||
      focusedSettingKey === 'code_block_wrap' ||
      focusedSettingKey === 'chat_width'
    ) {
      return 'chat.assistant_message';
    }
    return 'chat.prompt';
  }, [focusedSettingKey]);

  const headerTitle = `Preview · ${PREVIEW_ZONE_META[activeZone].label}`;

  const scopeStyle = useMemo(
    () =>
      ({
        '--turn-pair-gap': spacingToRem(previewPrefs.message_spacing_lines),
        '--chat-column-gap': spacingToRem(previewPrefs.message_spacing_lines),
        '--activity-row-gap': spacingToRem(previewPrefs.activity_spacing_lines),
        '--user-msg-max-width': `${previewPrefs.user_message_max_width_pct}%`,
        '--assistant-msg-max-width': `${previewPrefs.assistant_message_max_width_pct}%`,
      }) as React.CSSProperties,
    [previewPrefs],
  );

  const effectiveEvents = useMemo(() => {
    if (activeZone === 'chat.file_diff') {
      return [MOCK_EVENTS[1]];
    }
    if (autoExpand && activeZone === 'chat.tool_activity') {
      return [MOCK_EVENTS[0]];
    }
    return MOCK_EVENTS;
  }, [activeZone, autoExpand]);

  const effectivePrefs = useMemo(() => {
    let next = autoExpand ? { ...previewPrefs, tool_call_density: 'subtree' as const } : previewPrefs;
    if (isPresentation) {
      const pres = String((draft as { presentation?: string }).presentation ?? 'markdown').toLowerCase();
      if (pres === 'whatsapp' || pres === 'bubbles' || pres === 'chat') {
        next = {
          ...next,
          user_message_style: 'messenger',
          user_message_align: 'right',
          user_message_max_width_pct: 80,
          assistant_message_style: 'messenger',
          assistant_message_align: 'left',
          assistant_message_max_width_pct: 80,
        };
      } else if (pres === 'story' || pres === 'narrative') {
        next = {
          ...next,
          user_message_style: 'plain',
          user_message_align: 'auto',
          user_message_max_width_pct: 100,
          assistant_message_style: 'header',
          assistant_message_align: 'auto',
          assistant_message_max_width_pct: 100,
        };
      } else {
        next = {
          ...next,
          user_message_style: 'plain',
          user_message_align: 'auto',
          user_message_max_width_pct: 80,
          assistant_message_style: 'plain',
          assistant_message_align: 'auto',
          assistant_message_max_width_pct: 80,
        };
      }
    }
    return next;
  }, [autoExpand, draft, isPresentation, previewPrefs]);

  const showUser = activeZone === 'chat.user_message' || isPresentation;
  const showTools = activeZone === 'chat.tool_activity' || activeZone === 'chat.file_diff';
  const showAssistant = activeZone === 'chat.assistant_message' || isPresentation;
  const showMetrics = activeZone === 'chat.turn_metrics' || activeZone === 'chat.turn_actions';
  const showPrompt = activeZone === 'chat.prompt' || activeZone === 'global.chrome';

  return (
    <aside
      className="look-preview-pane"
      data-testid="settings.look.preview"
      data-preview-zone={activeZone}
      data-ui-corners={effectivePrefs.ui_corners}
      data-user-message-style={effectivePrefs.user_message_style}
      data-assistant-message-style={effectivePrefs.assistant_message_style}
      data-user-message-align={effectivePrefs.user_message_align}
      data-assistant-message-align={effectivePrefs.assistant_message_align}
      data-tool-call-density={effectivePrefs.tool_call_density}
      data-file-diff-layout={effectivePrefs.file_diff_layout === 'side_by_side' ? 'side_by_side' : 'stacked'}
      data-user-msg-fill={effectivePrefs.user_message_fill_background ? 'true' : 'false'}
      data-asst-msg-fill={effectivePrefs.assistant_message_fill_background ? 'true' : 'false'}
      style={scopeStyle}
    >
      <div className="look-preview-header">{headerTitle}</div>
      <AppearanceProvider value={effectivePrefs}>
        <div className="look-preview-scroll">
          {showUser ? (
            <div className="look-preview-zone is-focused" data-preview-zone="chat.user_message">
              <UserMessage
                text="Fix the auth token check in the session middleware so expired bearer tokens are rejected with a clear error before reaching any route."
                sentAt={MOCK_SENT_AT}
              />
            </div>
          ) : null}

          {showTools ? (
            <div className="look-preview-zone is-focused" data-preview-zone="chat.tool_activity">
              {effectivePrefs.tool_call_density === 'ignore' ? (
                <div className="look-preview-hidden-note">(Tool activity hidden)</div>
              ) : (
                <ActivityTrace
                  events={effectiveEvents}
                  pipelineTitle={effectivePrefs.activity_show_pipeline_title ? 'Taiji (qwen3.8_27b)' : undefined}
                  defaultExpandAll={autoExpand}
                />
              )}
            </div>
          ) : null}

          {showAssistant ? (
            <div className="look-preview-zone is-focused" data-preview-zone="chat.assistant_message">
              <AssistantMessage title="◈ Taiji (qwen3.8_27b)">
                <p>
                  Updated <strong>token validation</strong> in <code>verify_session()</code> so incoming bearer tokens
                  are checked for expiration and rejected early with a clear response:
                </p>
                <ul>
                  <li>Rejects missing or expired bearer tokens before route handlers run</li>
                </ul>
                <pre className="md-code-block">
                  <code>if !tok.valid() &#123; return Err(AuthError::Expired); &#125;</code>
                </pre>
              </AssistantMessage>
            </div>
          ) : null}

          {showMetrics ? (
            <div className="look-preview-zone is-focused" data-preview-zone="chat.turn_actions">
              <TurnMetricsRow
                metrics={MOCK_METRICS}
                onRedo={() => {}}
                onCopy={() => {}}
                onBranch={() => {}}
              />
              {!effectivePrefs.turn_metrics_show_actions ? (
                <div className="look-preview-hidden-note">(Turn actions hidden)</div>
              ) : null}
            </div>
          ) : null}

          {showPrompt ? (
            <div className="look-preview-zone is-focused" data-preview-zone="chat.prompt">
              <div className="look-preview-composer-wrap">
                <Composer
                  textareaRef={composerRef}
                  draft=""
                  onDraftChange={() => {}}
                  running={false}
                  onSend={() => {}}
                  onCancel={() => {}}
                  onOpenModelPicker={() => {}}
                  modelLabel="qwen3.8_27b"
                  providerLabel="llama"
                  corners={effectivePrefs.ui_corners}
                  overlay="none"
                  onOverlay={() => {}}
                  themes={[]}
                  onPreviewTheme={() => {}}
                  onPickTheme={() => {}}
                  thinkingChoices={[]}
                  onPickThinking={() => {}}
                  actorChoices={[]}
                  onPickActor={() => {}}
                  onPalette={() => {}}
                  images={[]}
                  onAddImages={() => {}}
                  onRemoveImage={() => {}}
                  onOpenImage={() => {}}
                  chips={[]}
                  onRemoveChip={() => {}}
                  sttEnabled={false}
                  recording={false}
                  onToggleMic={() => {}}
                />
              </div>
            </div>
          ) : null}
        </div>
      </AppearanceProvider>
    </aside>
  );
}
