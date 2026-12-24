import type { SettingsAppearance, WebSettings } from '../types/protocol';
import { normalizeContextBarStyle, type ContextBarStyle } from './contextBar';
import { applyTaijiTheme } from './themes';

export type ToolCallDensity = 'inline' | 'subtree' | 'clustered' | 'ignore';
export type MessageStyleId =
  | 'plain'
  | 'messenger'
  | 'header'
  | 'terminal'
  | 'log'
  | 'card'
  | 'section'
  | 'cornered'
  | 'block';

export interface AppearancePrefs extends SettingsAppearance {
  tool_call_density: ToolCallDensity;
  ui_corners: string;
  context_bar_style: ContextBarStyle;
}

export const DEFAULT_APPEARANCE: AppearancePrefs = {
  ui_locale: 'en',
  ui_theme: 'dark',
  ui_corners: 'square',
  context_bar_style: 'subcell',
  tool_call_density: 'subtree',
  file_diff_layout: 'stacked',
  activity_spacing_lines: 0,
  message_spacing_lines: 1,
  activity_show_pipeline_title: true,
  tool_expand_show_parameters: true,
  tool_expand_show_result: true,
  tool_expand_args_format: 'yaml',
  tool_expand_result_format: 'text',
  turn_metrics_show_actions: true,
  code_block_wrap: true,
  chat_width: 'auto',
  reduce_motion: false,
  message_timestamps: false,
  message_time_clock: '24h',
  sticky_user_message: false,
  message_fill_background: true,
  user_message_fill_background: true,
  assistant_message_fill_background: true,
  user_message_style: 'messenger',
  user_message_align: 'end',
  user_message_max_width_pct: 85,
  assistant_message_style: 'header',
  assistant_message_align: 'start',
  assistant_message_max_width_pct: 100,
  auto_compact_context_pct: 0,
};

export function normalizeCorners(raw: string | undefined): string {
  const v = (raw || 'square').trim().toLowerCase();
  if (v === 'rounded' || v === 'flat' || v === 'square') return v;
  return 'square';
}

export function normalizeMessageStyle(raw: string | undefined): MessageStyleId {
  switch ((raw || '').trim().toLowerCase()) {
    case 'plain':
    case 'inline':
    case 'text':
      return 'plain';
    case 'header':
    case 'header_strip':
    case 'title':
      return 'header';
    case 'terminal':
    case 'prompt':
    case 'cli':
      return 'terminal';
    case 'log':
      return 'log';
    case 'card':
    case 'pill':
    case 'chip':
    case 'bubble':
    case 'chat':
      return 'card';
    case 'section':
    case 'divider':
    case 'rule':
      return 'section';
    case 'cornered':
    case 'corners':
    case 'corner_box':
    case 'bracket':
      return 'cornered';
    case 'block':
    case 'framed':
    case 'card_block':
      return 'block';
    case 'messenger':
    default:
      return 'messenger';
  }
}

export function normalizeToolCallDensity(raw: string | undefined): ToolCallDensity {
  switch ((raw || '').trim().toLowerCase()) {
    case 'inline':
      return 'inline';
    case 'clustered':
    case 'compact':
      return 'clustered';
    case 'ignore':
      return 'ignore';
    case 'subtree':
    case 'detailed':
    case 'normal':
    case 'verbose':
    case 'flat':
      return 'subtree';
    default:
      return 'subtree';
  }
}

export function normalizeMessageAlign(raw: string | undefined): 'start' | 'center' | 'end' {
  switch ((raw || '').trim().toLowerCase()) {
    case 'center':
    case 'middle':
      return 'center';
    case 'start':
    case 'left':
      return 'start';
    case 'end':
    case 'right':
    default:
      return 'end';
  }
}

function chatWidthToMaxWidth(chatWidth: string | undefined): string {
  switch ((chatWidth || 'auto').trim().toLowerCase()) {
    case 'narrow':
      return '88ch';
    case 'medium':
      return '120ch';
    case 'wide':
      return '160ch';
    default:
      return 'min(100%, 88ch)';
  }
}

function spacingLinesToRem(lines: number | undefined): string {
  const n = Math.max(0, Math.min(4, lines ?? 0));
  if (n === 0) return '0.35rem';
  if (n === 1) return '0.85rem';
  return `${0.35 + n * 0.35}rem`;
}

export function mergeAppearance(partial: Partial<WebSettings> | Partial<AppearancePrefs>): AppearancePrefs {
  return {
    ...DEFAULT_APPEARANCE,
    ...partial,
    ui_corners: normalizeCorners(partial.ui_corners),
    context_bar_style: normalizeContextBarStyle(partial.context_bar_style),
    tool_call_density: normalizeToolCallDensity(partial.tool_call_density),
    user_message_style: partial.user_message_style
      ? normalizeMessageStyle(partial.user_message_style)
      : DEFAULT_APPEARANCE.user_message_style,
    assistant_message_style: partial.assistant_message_style
      ? normalizeMessageStyle(partial.assistant_message_style)
      : DEFAULT_APPEARANCE.assistant_message_style,
    user_message_align: normalizeMessageAlign(partial.user_message_align),
    assistant_message_align: normalizeMessageAlign(partial.assistant_message_align),
  };
}

/** Apply TUI appearance settings to the live document (theme, CSS vars, data-* hooks). */
export function applyWebAppearance(partial: Partial<WebSettings> | Partial<AppearancePrefs>): AppearancePrefs {
  const prefs = mergeAppearance(partial);
  const root = document.documentElement;

  applyTaijiTheme(prefs.ui_theme);

  root.dataset.uiCorners = prefs.ui_corners;
  root.dataset.contextBarStyle = prefs.context_bar_style;
  root.dataset.userMessageStyle = prefs.user_message_style;
  root.dataset.assistantMessageStyle = prefs.assistant_message_style;
  root.dataset.userMessageAlign = prefs.user_message_align;
  root.dataset.assistantMessageAlign = prefs.assistant_message_align;
  root.dataset.toolCallDensity = prefs.tool_call_density;
  root.dataset.fileDiffLayout = prefs.file_diff_layout === 'side_by_side' ? 'side_by_side' : 'stacked';
  root.dataset.codeBlockWrap = prefs.code_block_wrap ? 'true' : 'false';
  root.dataset.reduceMotion = prefs.reduce_motion ? 'true' : 'false';
  root.dataset.stickyUserMessage = prefs.sticky_user_message ? 'true' : 'false';
  root.dataset.messageTimestamps = prefs.message_timestamps ? 'true' : 'false';
  root.dataset.messageTimeClock = prefs.message_time_clock === '12h' ? '12h' : '24h';
  root.dataset.userMsgFill = prefs.user_message_fill_background ? 'true' : 'false';
  root.dataset.asstMsgFill = prefs.assistant_message_fill_background ? 'true' : 'false';
  root.dataset.msgFill = prefs.message_fill_background ? 'true' : 'false';

  root.style.setProperty('--chat-stream-max', chatWidthToMaxWidth(prefs.chat_width));
  root.style.setProperty('--user-msg-max-width', `${prefs.user_message_max_width_pct}%`);
  root.style.setProperty('--assistant-msg-max-width', `${prefs.assistant_message_max_width_pct}%`);
  root.style.setProperty('--turn-pair-gap', spacingLinesToRem(prefs.message_spacing_lines));
  root.style.setProperty('--chat-column-gap', spacingLinesToRem(prefs.message_spacing_lines));
  root.style.setProperty('--activity-row-gap', spacingLinesToRem(prefs.activity_spacing_lines));

  return prefs;
}

export function formatMessageTime(iso: string | undefined, clock: '12h' | '24h'): string {
  if (!iso?.trim()) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    hour12: clock === '12h',
  });
}