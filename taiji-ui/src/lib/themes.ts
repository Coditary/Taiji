/** CSS variable presets aligned with taiji-tui/themes/*.theme */

export type ThemeTokenMap = Record<string, string>;

export const THEME_PRESETS: Record<string, ThemeTokenMap> = {
  catppuccin_mocha: {
    '--main-bg': '#1e1e2e',
    '--sidebar-bg': '#181825',
    '--secondary-text': '#6c7086',
    '--section-heading': '#cdd6f4',
    '--session-active-bg': '#313244',
    '--session-active-bar': '#cba6f7',
    '--badge-bg': '#313244',
    '--pill-bg': '#292e42',
    '--quick-code': '#89b4fa',
    '--quick-test': '#a6e3a1',
    '--quick-git': '#fab387',
    '--logo-shadow': '#45475a',
    '--logo-top': '#b4befe',
    '--logo-mid': '#cba6f7',
    '--logo-bottom': '#a58cd2',
    '--status-ok': '#a6e3a1',
    '--status-warn': '#f9e2af',
    '--status-idle': '#6c7086',
    '--git-branch': '#89dceb',
    '--input-fill': '#292e42',
    '--text': '#cdd6f4',
    '--accent': '#cba6f7',
    '--border-chrome': '#89b4fa',
    '--border-chrome-alt': '#b4befe',
    '--input-chrome-border': '#6c7086',
    '--divider': '#313244',
    '--user-bubble': '#cba6f7',
    '--assistant-chrome': '#fab387',
  },
  gruvbox_dark: {
    '--main-bg': '#282828',
    '--sidebar-bg': '#1d2021',
    '--secondary-text': '#928374',
    '--section-heading': '#ebdbb2',
    '--session-active-bg': '#3c3836',
    '--session-active-bar': '#fe8019',
    '--badge-bg': '#3c3836',
    '--pill-bg': '#32302f',
    '--quick-code': '#83a598',
    '--quick-test': '#8ec07c',
    '--quick-git': '#d79921',
    '--logo-shadow': '#504945',
    '--logo-top': '#fabd2f',
    '--logo-mid': '#fe8019',
    '--logo-bottom': '#d65d0e',
    '--status-ok': '#b8bb26',
    '--status-warn': '#fabd2f',
    '--status-idle': '#928374',
    '--git-branch': '#83a598',
    '--input-fill': '#32302f',
    '--text': '#ebdbb2',
    '--accent': '#d3869b',
    '--border-chrome': '#a89984',
    '--border-chrome-alt': '#c9b99a',
    '--input-chrome-border': '#928374',
    '--divider': '#3c3836',
    '--user-bubble': '#d3869b',
    '--assistant-chrome': '#fe8019',
  },
  dark: {
    '--main-bg': '#222222',
    '--sidebar-bg': '#1a1a1a',
    '--secondary-text': '#7e7a74',
    '--section-heading': '#e0dcd5',
    '--session-active-bg': '#2a2a2a',
    '--session-active-bar': '#d68ca5',
    '--badge-bg': '#2a2a2a',
    '--pill-bg': '#2a2a2a',
    '--quick-code': '#89b4fa',
    '--quick-test': '#94e2d5',
    '--quick-git': '#fab387',
    '--logo-shadow': '#45475a',
    '--logo-top': '#b4befe',
    '--logo-mid': '#cba6f7',
    '--logo-bottom': '#a58cd2',
    '--status-ok': '#73daca',
    '--status-warn': '#e0af68',
    '--status-idle': '#565f89',
    '--git-branch': '#7dcfff',
    '--input-fill': '#222222',
    '--text': '#e0dcd5',
    '--accent': '#d68ca5',
    '--border-chrome': '#585550',
    '--border-chrome-alt': '#585550',
    '--input-chrome-border': '#585550',
    '--divider': '#585550',
    '--user-bubble': '#d68ca5',
    '--assistant-chrome': '#e07a16',
  },
};

const ALIASES: Record<string, string> = {
  mocha: 'catppuccin_mocha',
  catppuccin: 'catppuccin_mocha',
  gruvbox: 'gruvbox_dark',
  gruvbox_dark: 'gruvbox_dark',
  gruvbox_light: 'gruvbox_dark',
};

export function resolveThemeId(raw: string): string {
  const key = (raw || 'dark').trim().toLowerCase().replace(/\.theme$/, '').replace(/-/g, '_');
  if (THEME_PRESETS[key]) return key;
  if (ALIASES[key]) return ALIASES[key];
  if (key.includes('gruvbox')) return 'gruvbox_dark';
  if (key.includes('catppuccin') || key.includes('mocha')) return 'catppuccin_mocha';
  return 'dark';
}

export function applyTaijiTheme(themeId: string): void {
  const id = resolveThemeId(themeId);
  const preset = THEME_PRESETS[id] ?? THEME_PRESETS.dark;
  const root = document.documentElement;
  root.dataset.taijiTheme = id;
  for (const [prop, value] of Object.entries(preset)) {
    root.style.setProperty(prop, value);
  }
}