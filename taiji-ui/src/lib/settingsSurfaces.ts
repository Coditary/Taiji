export type SettingsSurface = 'personal' | 'project' | 'chat' | 'admin';

export interface SurfaceFieldMeta {
  ownerSurface: SettingsSurface;
  overrideSurfaces: SettingsSurface[];
}

/**
 * Mirrors ui-spec/components/settings.yaml:
 * - ownerSurface: where the setting fundamentally lives
 * - overrideSurfaces: where an explicit override (with Inherited state + Reset ↺) may be rendered
 *
 * Personal ergonomics & accessibility (ui_locale, reduce_motion, keybindings,
 * message_time_clock, code_block_wrap, stt_enabled) NEVER override per project or chat.
 */
export const SETTINGS_SURFACE_MAP: Record<string, SurfaceFieldMeta> = {
  // Chat & General
  session_name: { ownerSurface: 'chat', overrideSurfaces: [] },
  template_id: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  preset_combo: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },

  // Model
  provider: { ownerSurface: 'project', overrideSurfaces: ['personal', 'chat'] },
  model: { ownerSurface: 'project', overrideSurfaces: ['personal', 'chat'] },
  temperature: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  max_tokens: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  context_window: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  thinking_level: { ownerSurface: 'project', overrideSurfaces: ['chat'] },

  // Agent & Behaviour
  max_steps: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  auto_compact_context_pct: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  decisions_enabled: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  memory_enabled: { ownerSurface: 'chat', overrideSurfaces: ['project'] },
  council_enabled: { ownerSurface: 'chat', overrideSurfaces: [] },
  council_actors: { ownerSurface: 'chat', overrideSurfaces: [] },
  chain_of_thought: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  thought_max_chars: { ownerSurface: 'personal', overrideSurfaces: [] },
  stream_pacing: { ownerSurface: 'personal', overrideSurfaces: [] },
  system_prompt_extra: { ownerSurface: 'project', overrideSurfaces: ['chat'] },

  // Tools & Skills
  mcp_enabled: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  mcp_tools_deny: { ownerSurface: 'chat', overrideSurfaces: [] },
  builtin_tools_allow: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  builtin_tools_deny: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  skills_allow: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  skills_deny: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  packs_allow: { ownerSurface: 'project', overrideSurfaces: ['chat'] },
  permissions: { ownerSurface: 'admin', overrideSurfaces: [] },

  // Audio & Speech (personal client toggles vs admin host hardware)
  stt_enabled: { ownerSurface: 'personal', overrideSurfaces: [] },
  stt_language: { ownerSurface: 'personal', overrideSurfaces: [] },
  stt_indicator_mode: { ownerSurface: 'personal', overrideSurfaces: [] },
  stt_trim_silence: { ownerSurface: 'personal', overrideSurfaces: [] },
  stt_silence_level: { ownerSurface: 'personal', overrideSurfaces: [] },
  stt_quality: { ownerSurface: 'personal', overrideSurfaces: ['project'] },
  stt_sample_rate: { ownerSurface: 'personal', overrideSurfaces: ['project'] },
  stt_backend: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_driver: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_model: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_base_url: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_api_key_env: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_command: { ownerSurface: 'admin', overrideSurfaces: [] },
  stt_capture_device: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_enabled: { ownerSurface: 'personal', overrideSurfaces: [] },
  tts_voice: { ownerSurface: 'personal', overrideSurfaces: [] },
  tts_language: { ownerSurface: 'personal', overrideSurfaces: [] },
  tts_speed: { ownerSurface: 'personal', overrideSurfaces: [] },
  tts_backend: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_driver: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_model: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_base_url: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_api_key_env: { ownerSurface: 'admin', overrideSurfaces: [] },
  tts_command: { ownerSurface: 'admin', overrideSurfaces: [] },

  // Personal Ergonomics & Accessibility (NEVER override per project or chat)
  ui_locale: { ownerSurface: 'personal', overrideSurfaces: [] },
  ui_corners: { ownerSurface: 'personal', overrideSurfaces: [] },
  context_bar_style: { ownerSurface: 'personal', overrideSurfaces: [] },
  reduce_motion: { ownerSurface: 'personal', overrideSurfaces: [] },
  code_block_wrap: { ownerSurface: 'personal', overrideSurfaces: [] },
  message_time_clock: { ownerSurface: 'personal', overrideSurfaces: [] },
  message_timestamps: { ownerSurface: 'personal', overrideSurfaces: [] },
  sticky_user_message: { ownerSurface: 'personal', overrideSurfaces: [] },
  allow_project_theme_override: { ownerSurface: 'personal', overrideSurfaces: [] },
  keybinding_style: { ownerSurface: 'personal', overrideSurfaces: [] },
  vim_escape_sequence: { ownerSurface: 'personal', overrideSurfaces: [] },
  leader_key: { ownerSurface: 'personal', overrideSurfaces: [] },
  key_open_theme_picker: { ownerSurface: 'personal', overrideSurfaces: [] },

  // Content Look (can cascade / override per project or chat)
  ui_theme: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  tool_call_density: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  file_diff_layout: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  user_message_style: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  user_message_align: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  user_message_max_width_pct: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  user_message_fill_background: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  assistant_message_style: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  assistant_message_align: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  assistant_message_max_width_pct: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },
  assistant_message_fill_background: { ownerSurface: 'personal', overrideSurfaces: ['project', 'chat'] },

  // Admin Console (host & infrastructure)
  lan_server: { ownerSurface: 'admin', overrideSurfaces: [] },
  qr_mode: { ownerSurface: 'admin', overrideSurfaces: [] },
  allow_signup: { ownerSurface: 'admin', overrideSurfaces: [] },
};

export const PERSONAL_ERGONOMICS_KEYS = new Set<string>([
  'ui_locale',
  'reduce_motion',
  'keybinding_style',
  'vim_escape_sequence',
  'leader_key',
  'message_time_clock',
  'code_block_wrap',
  'stt_enabled',
]);

export function isFieldVisibleOnSurface(fieldId: string, surface: SettingsSurface): boolean {
  const meta = SETTINGS_SURFACE_MAP[fieldId];
  if (!meta) return false;
  return meta.ownerSurface === surface || meta.overrideSurfaces.includes(surface);
}

export function isOverrideOnSurface(fieldId: string, surface: SettingsSurface): boolean {
  const meta = SETTINGS_SURFACE_MAP[fieldId];
  if (!meta) return false;
  return meta.ownerSurface !== surface && meta.overrideSurfaces.includes(surface);
}

export interface LookPresetOption {
  id: string;
  label: string;
  patch: {
    tool_call_density?: string;
    file_diff_layout?: string;
    user_message_style?: string;
    assistant_message_style?: string;
    chat_width?: string;
  };
}

export const LOOK_PRESETS: LookPresetOption[] = [
  { id: '', label: 'Inherit', patch: {} },
  {
    id: 'coding',
    label: 'Coding',
    patch: {
      tool_call_density: 'subtree',
      file_diff_layout: 'side_by_side',
      user_message_style: 'terminal',
      assistant_message_style: 'header',
      chat_width: 'wide',
    },
  },
  {
    id: 'story',
    label: 'Story / Writing',
    patch: {
      tool_call_density: 'ignore',
      file_diff_layout: 'stacked',
      user_message_style: 'plain',
      assistant_message_style: 'plain',
      chat_width: 'narrow',
    },
  },
  {
    id: 'whatsapp',
    label: 'Messenger',
    patch: {
      tool_call_density: 'inline',
      file_diff_layout: 'stacked',
      user_message_style: 'messenger',
      assistant_message_style: 'card',
      chat_width: 'medium',
    },
  },
  {
    id: 'minimal',
    label: 'Minimal',
    patch: {
      tool_call_density: 'clustered',
      file_diff_layout: 'stacked',
      user_message_style: 'section',
      assistant_message_style: 'plain',
      chat_width: 'auto',
    },
  },
];
