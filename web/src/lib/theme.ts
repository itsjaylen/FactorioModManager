export interface ThemePalette {
  bg: string;
  surface: string;
  well: string;
  elevated: string;
  hover: string;
  border: string;
  divider: string;
  text: string;
  muted: string;
  accent: string;
  accent_text: string;
  secondary: string;
}

export interface ThemePreset {
  id: string;
  label: string;
  palette: ThemePalette;
}

export const THEME_PRESETS: ThemePreset[] = [
  {
    id: 'prism',
    label: 'Prism Charcoal',
    palette: {
      bg: '#221f24',
      surface: '#2b272e',
      well: '#1b181d',
      elevated: '#312c36',
      hover: '#3a3440',
      border: '#3d3842',
      divider: '#302b34',
      text: '#e5e1e8',
      muted: '#9b93a3',
      accent: '#86d156',
      accent_text: '#161418',
      secondary: '#e69b35',
    },
  },
  {
    id: 'catppuccin-mocha',
    label: 'Catppuccin Mocha',
    palette: {
      bg: '#1e1e2e',
      surface: '#181825',
      well: '#11111b',
      elevated: '#24273a',
      hover: '#313244',
      border: '#3b3d52',
      divider: '#2a2b3d',
      text: '#cdd6f4',
      muted: '#9399b2',
      accent: '#a6e3a1',
      accent_text: '#11111b',
      secondary: '#cba6f7',
    },
  },
  {
    id: 'gruvbox',
    label: 'Gruvbox Dark',
    palette: {
      bg: '#1d2021',
      surface: '#282828',
      well: '#141617',
      elevated: '#32302f',
      hover: '#3c3836',
      border: '#45403d',
      divider: '#32302f',
      text: '#ebdbb2',
      muted: '#a89984',
      accent: '#b8bb26',
      accent_text: '#1d2021',
      secondary: '#fe8019',
    },
  },
  {
    id: 'nord',
    label: 'Nord',
    palette: {
      bg: '#242933',
      surface: '#2e3440',
      well: '#1c2028',
      elevated: '#353c4a',
      hover: '#3b4252',
      border: '#434c5e',
      divider: '#323846',
      text: '#eceff4',
      muted: '#9aa5b8',
      accent: '#88c0d0',
      accent_text: '#1c2028',
      secondary: '#ebcb8b',
    },
  },
  {
    id: 'tokyo-night',
    label: 'Tokyo Night',
    palette: {
      bg: '#1a1b26',
      surface: '#16161e',
      well: '#11121a',
      elevated: '#222436',
      hover: '#292e42',
      border: '#333952',
      divider: '#24283b',
      text: '#c0caf5',
      muted: '#787fa0',
      accent: '#7aa2f7',
      accent_text: '#11121a',
      secondary: '#e0af68',
    },
  },
  {
    id: 'factorio',
    label: 'Factorio Industrial',
    palette: {
      bg: '#1c1a17',
      surface: '#26221e',
      well: '#141210',
      elevated: '#302b25',
      hover: '#3b352d',
      border: '#474037',
      divider: '#322d27',
      text: '#ece6dc',
      muted: '#a89f91',
      accent: '#e69b35',
      accent_text: '#181512',
      secondary: '#86d156',
    },
  },
  {
    id: 'oled',
    label: 'OLED Pitch Black',
    palette: {
      bg: '#000000',
      surface: '#0b0b0e',
      well: '#050507',
      elevated: '#141419',
      hover: '#1d1d24',
      border: '#272730',
      divider: '#18181f',
      text: '#f0f0f4',
      muted: '#8c8c9c',
      accent: '#86d156',
      accent_text: '#090b08',
      secondary: '#f59e0b',
    },
  },
];

export const THEME_COLOR_KEYS: Array<{ key: keyof ThemePalette; label: string }> = [
  { key: 'bg', label: 'Canvas' },
  { key: 'surface', label: 'Toolbar & Panels' },
  { key: 'well', label: 'Inputs & Code' },
  { key: 'elevated', label: 'Buttons' },
  { key: 'hover', label: 'Hover' },
  { key: 'border', label: 'Borders' },
  { key: 'divider', label: 'Row Dividers' },
  { key: 'text', label: 'Primary Text' },
  { key: 'muted', label: 'Muted Text' },
  { key: 'accent', label: 'Accent' },
  { key: 'accent_text', label: 'Accent Text' },
  { key: 'secondary', label: 'Secondary' },
];

export function resolveThemePalette(
  themeId?: string,
  overrides?: Record<string, string> | null
): ThemePalette {
  const id = (themeId || 'prism').trim().toLowerCase();
  const preset = THEME_PRESETS.find((p) => p.id === id) ?? THEME_PRESETS[0];
  const merged: ThemePalette = { ...preset.palette };
  if (overrides) {
    for (const { key } of THEME_COLOR_KEYS) {
      const v = overrides[key];
      if (v && /^#[0-9a-fA-F]{3,6}$/.test(v.trim())) {
        merged[key] = v.trim();
      }
    }
  }
  return merged;
}

export function applyTheme(themeId?: string, overrides?: Record<string, string> | null): ThemePalette {
  const p = resolveThemePalette(themeId, overrides);
  const root = document.documentElement;
  root.style.setProperty('--t-bg', p.bg);
  root.style.setProperty('--t-surface', p.surface);
  root.style.setProperty('--t-well', p.well);
  root.style.setProperty('--t-elevated', p.elevated);
  root.style.setProperty('--t-hover', p.hover);
  root.style.setProperty('--t-border', p.border);
  root.style.setProperty('--t-divider', p.divider);
  root.style.setProperty('--t-text', p.text);
  root.style.setProperty('--t-muted', p.muted);
  root.style.setProperty('--t-accent', p.accent);
  root.style.setProperty('--t-accent-text', p.accent_text);
  root.style.setProperty('--t-secondary', p.secondary);
  return p;
}
