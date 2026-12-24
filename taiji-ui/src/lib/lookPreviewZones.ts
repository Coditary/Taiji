export type PreviewZone =
  | 'global.chrome'
  | 'chat.user_message'
  | 'chat.tool_activity'
  | 'chat.file_diff'
  | 'chat.assistant_message'
  | 'chat.turn_metrics'
  | 'chat.turn_actions'
  | 'chat.prompt';

export interface PreviewZoneMeta {
  id: PreviewZone;
  label: string;
  settingKeys: string[];
}

export const PREVIEW_ZONE_META: Record<PreviewZone, PreviewZoneMeta> = {
  'global.chrome': {
    id: 'global.chrome',
    label: 'Theme',
    settingKeys: ['ui_theme', 'ui_corners'],
  },
  'chat.user_message': {
    id: 'chat.user_message',
    label: 'Your messages',
    settingKeys: [
      'user_message_style',
      'user_message_align',
      'user_message_max_width_pct',
      'user_message_fill_background',
    ],
  },
  'chat.tool_activity': {
    id: 'chat.tool_activity',
    label: 'Tool activity',
    settingKeys: [
      'tool_call_density',
      'activity_spacing_lines',
      'activity_show_pipeline_title',
      'tool_expand_show_parameters',
      'tool_expand_show_result',
    ],
  },
  'chat.file_diff': {
    id: 'chat.file_diff',
    label: 'File diff',
    settingKeys: ['file_diff_layout'],
  },
  'chat.assistant_message': {
    id: 'chat.assistant_message',
    label: 'Assistant messages',
    settingKeys: [
      'assistant_message_style',
      'assistant_message_align',
      'assistant_message_max_width_pct',
      'assistant_message_fill_background',
      'message_spacing_lines',
      'message_timestamps',
      'message_time_clock',
      'code_block_wrap',
      'chat_width',
    ],
  },
  'chat.turn_metrics': {
    id: 'chat.turn_metrics',
    label: 'Turn metrics',
    settingKeys: ['turn_metrics_show_actions'],
  },
  'chat.turn_actions': {
    id: 'chat.turn_actions',
    label: 'Turn actions',
    settingKeys: ['turn_metrics_show_actions'],
  },
  'chat.prompt': {
    id: 'chat.prompt',
    label: 'Prompt composer',
    settingKeys: ['ui_corners', 'ui_theme'],
  },
};

export const SETTING_PREVIEW_ZONE: Record<string, PreviewZone> = {
  ui_locale: 'global.chrome',
  ui_theme: 'global.chrome',
  ui_corners: 'global.chrome',
  context_bar_style: 'global.chrome',
  tool_call_density: 'chat.tool_activity',
  activity_spacing_lines: 'chat.tool_activity',
  activity_show_pipeline_title: 'chat.tool_activity',
  tool_expand_show_parameters: 'chat.tool_activity',
  tool_expand_show_result: 'chat.tool_activity',
  file_diff_layout: 'chat.file_diff',
  message_spacing_lines: 'chat.assistant_message',
  message_timestamps: 'chat.assistant_message',
  message_time_clock: 'chat.assistant_message',
  code_block_wrap: 'chat.assistant_message',
  chat_width: 'chat.assistant_message',
  reduce_motion: 'global.chrome',
  sticky_user_message: 'chat.user_message',
  auto_compact_context_pct: 'global.chrome',
  turn_metrics_show_actions: 'chat.turn_actions',
  user_message_style: 'chat.user_message',
  user_message_align: 'chat.user_message',
  user_message_max_width_pct: 'chat.user_message',
  user_message_fill_background: 'chat.user_message',
  assistant_message_style: 'chat.assistant_message',
  assistant_message_align: 'chat.assistant_message',
  assistant_message_max_width_pct: 'chat.assistant_message',
  assistant_message_fill_background: 'chat.assistant_message',
  message_fill_background: 'chat.assistant_message',
};

export function settingPreviewZone(key: string): PreviewZone {
  return SETTING_PREVIEW_ZONE[key] ?? 'global.chrome';
}

export function settingAutoExpandsTools(key: string): boolean {
  return (
    key === 'file_diff_layout' ||
    key === 'tool_expand_show_parameters' ||
    key === 'tool_expand_show_result'
  );
}
