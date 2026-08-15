import AsyncStorage from "@react-native-async-storage/async-storage";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState
} from "react";
import type { ReactNode } from "react";

/**
 * Centralized theme system (Phase 1 of the BitBites UI redesign).
 *
 * Screens and components must consume semantic tokens — `theme.colors.background`,
 * `theme.colors.card`, `theme.colors.primary`, etc. — instead of hard-coding
 * hex values. This lets future themes (Light, Midnight, Ocean, Minimal,
 * High Contrast) be added without rewriting screens.
 *
 * The default theme is "c1", the dark premium digital-vault theme described in
 * the Phase 1 design document.
 */

export type ThemeName = "c1" | "aurora" | "light" | "midnight" | "ocean" | "minimal" | "highContrast";

export interface ThemeColors {
  /** App background. */
  background: string;
  /** Secondary background (headers, empty covers, surfaces behind cards). */
  surface: string;
  /** Card / panel / input background. */
  card: string;
  /** Elevated card background (modals, active pills, floating elements). */
  elevated: string;
  /** Default hairline border. */
  border: string;
  /** Stronger border (focusable inputs, outlined controls). */
  borderStrong: string;
  /** Row / section divider. */
  divider: string;
  /** Primary text. */
  text: string;
  /** Secondary text (subtitles, labels, panel bodies). */
  textSecondary: string;
  /** Muted text (captions, metadata). */
  textMuted: string;
  /** Faint text (placeholders, disabled hints). */
  textFaint: string;
  /** Text drawn on top of the accent color. */
  onAccent: string;
  /** Primary accent (cyan/blue): active nav, primary buttons, progress. */
  primary: string;
  /** Soft tinted background derived from the primary accent. */
  primarySoft: string;
  /** Glow/shadow color for the primary accent. */
  primaryGlow: string;
  /** Secondary accent (indigo). */
  secondary: string;
  /** Success (backup complete, device healthy, sync done). */
  success: string;
  /** Soft success background. */
  successSoft: string;
  /** Success text on soft background. */
  successText: string;
  /** Warning (backup pending, storage attention). */
  warning: string;
  /** Soft warning background. */
  warningSoft: string;
  /** Danger (errors, destructive actions). */
  danger: string;
  /** Soft danger background. */
  dangerSoft: string;
  /** Danger text on soft background. */
  dangerText: string;
  /** Information accent. */
  info: string;
  /** Full-screen / modal scrim. */
  scrim: string;
  /** Dark overlay for badges sitting on media (thumbnails, video tiles). */
  overlay: string;
  /** Light overlay for the "in album" check circle on media. */
  overlayLight: string;
  /** Icons/text drawn on media overlays. */
  onImage: string;
  /** Fullscreen media viewer backdrop (always dark for immersion). */
  viewerBackdrop: string;
  /** Media viewer translucent button background. */
  viewerButton: string;
  /** Media viewer primary text. */
  viewerText: string;
  /** Media viewer metadata text. */
  viewerMeta: string;
  /** Media viewer monospace hash text. */
  viewerHash: string;
  /** Progress / segmented-control track. */
  track: string;
  /** Input field background. */
  input: string;
  /** Switch thumb when off / track colors. */
  switchOff: string;
  /** Switch track when on. */
  switchOn: string;
  /** Folder / category amber accent. */
  folder: string;
}

export interface Theme {
  name: ThemeName;
  label: string;
  description: string;
  dark: boolean;
  colors: ThemeColors;
  /** Primary -> secondary accent gradient for hero cards / CTAs. */
  gradient: { start: string; end: string };
  /** 8-point spacing scale. */
  spacing: {
    xs: number; // 4
    sm: number; // 8
    md: number; // 12
    lg: number; // 16
    xl: number; // 20
    xxl: number; // 24
    xxxl: number; // 32
    huge: number; // 40
  };
  /** Consistent corner-radius language. */
  radius: {
    sm: number; // 10  (small controls)
    md: number; // 14  (buttons)
    lg: number; // 20  (cards)
    xl: number; // 26  (hero cards, bottom sheets)
    pill: number; // 999 (pills, badges)
  };
  /** Typography scale. */
  typography: {
    screenTitle: number; // 26
    sectionTitle: number; // 20
    cardTitle: number; // 16
    body: number; // 15
    secondary: number; // 13
    tiny: number; // 11
  };
}

const spacing = {
  xs: 4,
  sm: 8,
  md: 12,
  lg: 16,
  xl: 20,
  xxl: 24,
  xxxl: 32,
  huge: 40
} as const;

const radius = {
  sm: 12,
  md: 16,
  lg: 20,
  xl: 26,
  pill: 999
} as const;

const typography = {
  screenTitle: 26,
  sectionTitle: 20,
  cardTitle: 16,
  body: 15,
  secondary: 13,
  tiny: 11
} as const;

// The media viewer and on-image overlays stay dark in every theme so photos
// and video always pop regardless of the surrounding palette.
const darkOverlays = {
  scrim: "rgba(2, 6, 23, 0.6)",
  overlay: "rgba(2, 6, 23, 0.65)",
  overlayLight: "rgba(255, 255, 255, 0.92)",
  onImage: "#ffffff",
  viewerBackdrop: "rgba(2, 6, 23, 0.96)",
  viewerButton: "rgba(255, 255, 255, 0.15)",
  viewerText: "#ffffff",
  viewerMeta: "rgba(255, 255, 255, 0.75)",
  viewerHash: "rgba(255, 255, 255, 0.85)"
};

/**
 * C1 — "Graphic" mobile design. The default BitBites theme, matching the
 * BitBites_Mobile_Graphic_Variant design: light green-tinted surfaces, white
 * cards and a deep-emerald hero.
 */
const c1: Theme = {
  name: "c1",
  label: "Graphic",
  description: "Fresh green design — light surfaces with a deep emerald hero.",
  dark: false,
  spacing,
  radius,
  typography,
  gradient: { start: "#043825", end: "#15B86E" },
  colors: {
    background: "#F4F8F6",
    surface: "#EAF1ED",
    card: "#FFFFFF",
    elevated: "#FFFFFF",
    border: "#E2EBE6",
    borderStrong: "#C9D8D0",
    divider: "#E8F0EB",
    text: "#10251B",
    textSecondary: "#3E5A4C",
    textMuted: "#718078",
    textFaint: "#9AA8A0",
    onAccent: "#FFFFFF",
    primary: "#07834D",
    primarySoft: "#E5F8EE",
    primaryGlow: "rgba(7, 131, 77, 0.25)",
    secondary: "#19CF7C",
    success: "#16A34A",
    successSoft: "#DCFCE7",
    successText: "#15803D",
    warning: "#F2A83B",
    warningSoft: "#FEF3C7",
    danger: "#DC2626",
    dangerSoft: "#FEE2E2",
    dangerText: "#B91C1C",
    info: "#6DA9FF",
    ...darkOverlays,
    track: "#E8EFEB",
    input: "#FFFFFF",
    switchOff: "#D8DFDB",
    switchOn: "rgba(7, 131, 77, 0.35)",
    folder: "#F2A83B"
  }
};

/**
 * Aurora — indigo/cyan light theme, matching the
 * BitBites_Mobile_Aurora_Color_Variant design.
 */
const aurora: Theme = {
  name: "aurora",
  label: "Aurora",
  description: "Indigo and cyan aurora — light surfaces with a deep violet hero.",
  dark: false,
  spacing,
  radius,
  typography,
  gradient: { start: "#17144A", end: "#0EA5C9" },
  colors: {
    background: "#F5F5FF",
    surface: "#ECECFA",
    card: "#FFFFFF",
    elevated: "#FFFFFF",
    border: "#E5E5F2",
    borderStrong: "#C9C8E0",
    divider: "#ECECF6",
    text: "#17172F",
    textSecondary: "#3F3F63",
    textMuted: "#74758F",
    textFaint: "#9C9DB5",
    onAccent: "#FFFFFF",
    primary: "#5B5CF0",
    primarySoft: "#ECEBFF",
    primaryGlow: "rgba(91, 92, 240, 0.25)",
    secondary: "#22D3EE",
    success: "#16A34A",
    successSoft: "#DCFCE7",
    successText: "#15803D",
    warning: "#FF9F68",
    warningSoft: "#FFF0E8",
    danger: "#E11D48",
    dangerSoft: "#FFE4E6",
    dangerText: "#BE123C",
    info: "#6DA9FF",
    ...darkOverlays,
    track: "#E9E9F4",
    input: "#FFFFFF",
    switchOff: "#D8D8EA",
    switchOn: "rgba(91, 92, 240, 0.35)",
    folder: "#FF9F68"
  }
};

/**
 * Light — bright, airy theme for daytime use.
 */
const light: Theme = {
  name: "light",
  label: "Light",
  description: "Bright, calm surfaces with the teal BitBites accent.",
  dark: false,
  spacing,
  radius,
  typography,
  gradient: { start: "#0F766E", end: "#6366F1" },
  colors: {
    background: "#F7FAF8",
    surface: "#F1F5F4",
    card: "#FFFFFF",
    elevated: "#FFFFFF",
    border: "#D9E2DC",
    borderStrong: "#CBD5E1",
    divider: "#E2E8F0",
    text: "#0F172A",
    textSecondary: "#475569",
    textMuted: "#64748B",
    textFaint: "#94A3B8",
    onAccent: "#FFFFFF",
    primary: "#0F766E",
    primarySoft: "#E6F4F0",
    primaryGlow: "rgba(15, 118, 110, 0.25)",
    secondary: "#6366F1",
    success: "#16A34A",
    successSoft: "#DCFCE7",
    successText: "#166534",
    warning: "#D97706",
    warningSoft: "#FEF3C7",
    danger: "#DC2626",
    dangerSoft: "#FEE2E2",
    dangerText: "#B91C1C",
    info: "#3B82F6",
    ...darkOverlays,
    track: "#E2E8F0",
    input: "#FFFFFF",
    switchOff: "#E2E8F0",
    switchOn: "#99C7C1",
    folder: "#D97706"
  }
};

/**
 * Midnight — deep indigo night theme.
 */
const midnight: Theme = {
  name: "midnight",
  label: "Midnight",
  description: "Deep indigo night palette with an electric violet accent.",
  dark: true,
  spacing,
  radius,
  typography,
  gradient: { start: "#818CF8", end: "#38BDF8" },
  colors: {
    background: "#0A0E1A",
    surface: "#10162B",
    card: "#151C33",
    elevated: "#1B2440",
    border: "rgba(255, 255, 255, 0.08)",
    borderStrong: "rgba(255, 255, 255, 0.14)",
    divider: "rgba(255, 255, 255, 0.07)",
    text: "#F1F5F9",
    textSecondary: "#A5B4D4",
    textMuted: "#66738F",
    textFaint: "#4A5570",
    onAccent: "#FFFFFF",
    primary: "#818CF8",
    primarySoft: "rgba(129, 140, 248, 0.14)",
    primaryGlow: "rgba(129, 140, 248, 0.35)",
    secondary: "#38BDF8",
    success: "#34D399",
    successSoft: "rgba(52, 211, 153, 0.15)",
    successText: "#6EE7B7",
    warning: "#FBBF24",
    warningSoft: "rgba(251, 191, 36, 0.15)",
    danger: "#FB7185",
    dangerSoft: "rgba(251, 113, 133, 0.15)",
    dangerText: "#FDA4AF",
    info: "#60A5FA",
    ...darkOverlays,
    track: "rgba(255, 255, 255, 0.10)",
    input: "#1B2440",
    switchOff: "rgba(255, 255, 255, 0.25)",
    switchOn: "rgba(129, 140, 248, 0.4)",
    folder: "#FBBF24"
  }
};

/**
 * Ocean — cool cyan/teal underwater theme.
 */
const ocean: Theme = {
  name: "ocean",
  label: "Ocean",
  description: "Cool teal and cyan palette inspired by deep water.",
  dark: true,
  spacing,
  radius,
  typography,
  gradient: { start: "#22D3EE", end: "#38BDF8" },
  colors: {
    background: "#04141F",
    surface: "#08202E",
    card: "#0C2A3B",
    elevated: "#12354A",
    border: "rgba(255, 255, 255, 0.08)",
    borderStrong: "rgba(255, 255, 255, 0.14)",
    divider: "rgba(255, 255, 255, 0.07)",
    text: "#ECFEFF",
    textSecondary: "#9BC4D4",
    textMuted: "#5F8A9C",
    textFaint: "#45697A",
    onAccent: "#04141F",
    primary: "#22D3EE",
    primarySoft: "rgba(34, 211, 238, 0.14)",
    primaryGlow: "rgba(34, 211, 238, 0.35)",
    secondary: "#38BDF8",
    success: "#2DD4BF",
    successSoft: "rgba(45, 212, 191, 0.15)",
    successText: "#5EEAD4",
    warning: "#FBBF24",
    warningSoft: "rgba(251, 191, 36, 0.15)",
    danger: "#FB7185",
    dangerSoft: "rgba(251, 113, 133, 0.15)",
    dangerText: "#FDA4AF",
    info: "#60A5FA",
    ...darkOverlays,
    track: "rgba(255, 255, 255, 0.10)",
    input: "#12354A",
    switchOff: "rgba(255, 255, 255, 0.25)",
    switchOn: "rgba(34, 211, 238, 0.4)",
    folder: "#FBBF24"
  }
};

/**
 * Minimal — quiet, neutral grayscale theme.
 */
const minimal: Theme = {
  name: "minimal",
  label: "Minimal",
  description: "Quiet neutral gray with a clean white accent.",
  dark: true,
  spacing,
  radius,
  typography,
  gradient: { start: "#E4E7EC", end: "#9AA3AF" },
  colors: {
    background: "#0C0E11",
    surface: "#131519",
    card: "#171A1F",
    elevated: "#1E2228",
    border: "rgba(255, 255, 255, 0.08)",
    borderStrong: "rgba(255, 255, 255, 0.14)",
    divider: "rgba(255, 255, 255, 0.07)",
    text: "#F5F7FA",
    textSecondary: "#A9B0BA",
    textMuted: "#6B7280",
    textFaint: "#4D535C",
    onAccent: "#0C0E11",
    primary: "#E4E7EC",
    primarySoft: "rgba(228, 231, 236, 0.12)",
    primaryGlow: "rgba(228, 231, 236, 0.3)",
    secondary: "#9AA3AF",
    success: "#6EE7B7",
    successSoft: "rgba(110, 231, 183, 0.14)",
    successText: "#A7F3D0",
    warning: "#FBBF24",
    warningSoft: "rgba(251, 191, 36, 0.14)",
    danger: "#F87171",
    dangerSoft: "rgba(248, 113, 113, 0.14)",
    dangerText: "#FCA5A5",
    info: "#93C5FD",
    ...darkOverlays,
    track: "rgba(255, 255, 255, 0.10)",
    input: "#1E2228",
    switchOff: "rgba(255, 255, 255, 0.25)",
    switchOn: "rgba(228, 231, 236, 0.4)",
    folder: "#FBBF24"
  }
};

/**
 * High Contrast — maximum readability theme.
 */
const highContrast: Theme = {
  name: "highContrast",
  label: "High Contrast",
  description: "Maximum contrast for readability and accessibility.",
  dark: true,
  spacing,
  radius,
  typography,
  gradient: { start: "#00E5FF", end: "#7C4DFF" },
  colors: {
    background: "#000000",
    surface: "#0A0A0A",
    card: "#141414",
    elevated: "#1C1C1C",
    border: "rgba(255, 255, 255, 0.22)",
    borderStrong: "rgba(255, 255, 255, 0.4)",
    divider: "rgba(255, 255, 255, 0.18)",
    text: "#FFFFFF",
    textSecondary: "#E0E0E0",
    textMuted: "#B0B0B0",
    textFaint: "#8A8A8A",
    onAccent: "#000000",
    primary: "#00E5FF",
    primarySoft: "rgba(0, 229, 255, 0.18)",
    primaryGlow: "rgba(0, 229, 255, 0.45)",
    secondary: "#7C4DFF",
    success: "#00FF88",
    successSoft: "rgba(0, 255, 136, 0.18)",
    successText: "#7DFFBE",
    warning: "#FFD600",
    warningSoft: "rgba(255, 214, 0, 0.18)",
    danger: "#FF4D4D",
    dangerSoft: "rgba(255, 77, 77, 0.18)",
    dangerText: "#FF8A8A",
    info: "#4DA6FF",
    ...darkOverlays,
    track: "rgba(255, 255, 255, 0.25)",
    input: "#1C1C1C",
    switchOff: "rgba(255, 255, 255, 0.45)",
    switchOn: "rgba(0, 229, 255, 0.55)",
    folder: "#FFD600"
  }
};

export const themes: Record<ThemeName, Theme> = {
  c1,
  aurora,
  light,
  midnight,
  ocean,
  minimal,
  highContrast
};

/** Ordered theme list for pickers (Settings -> Appearance -> Theme). */
export const themeList: Theme[] = [
  c1,
  aurora,
  light,
  midnight,
  ocean,
  minimal,
  highContrast
];

export const DEFAULT_THEME_NAME: ThemeName = "c1";

const STORAGE_KEY = "bitbites.themeName";

function isThemeName(value: string | null | undefined): value is ThemeName {
  return value !== null && value !== undefined && value in themes;
}

interface ThemeContextValue {
  theme: Theme;
  themeName: ThemeName;
  setThemeName: (name: ThemeName) => void;
}

const ThemeContext = createContext<ThemeContextValue | undefined>(undefined);

/**
 * Provides the active theme to the whole app and persists the selection to
 * AsyncStorage so it survives restarts.
 */
export function ThemeProvider({ children }: { children: ReactNode }) {
  const [themeName, setThemeNameState] = useState<ThemeName>(DEFAULT_THEME_NAME);

  useEffect(() => {
    AsyncStorage.getItem(STORAGE_KEY)
      .then((value) => {
        if (isThemeName(value)) {
          setThemeNameState(value);
        }
      })
      .catch(() => {
        // Default theme applies if storage is unavailable.
      });
  }, []);

  const setThemeName = useCallback((name: ThemeName) => {
    setThemeNameState(name);
    AsyncStorage.setItem(STORAGE_KEY, name).catch(() => {
      // Persistence is best-effort; the in-memory theme still applies.
    });
  }, []);

  const value = useMemo<ThemeContextValue>(
    () => ({ theme: themes[themeName], themeName, setThemeName }),
    [themeName, setThemeName]
  );

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

/** Access the active theme and theme switcher. */
export function useTheme(): ThemeContextValue {
  const context = useContext(ThemeContext);
  if (!context) {
    throw new Error("useTheme must be used within a ThemeProvider");
  }
  return context;
}

/**
 * Build styles from the active theme. Pass a module-level factory
 * (e.g. `createStyles`) so the memoized result is stable per theme.
 */
export function useThemeStyles<T>(factory: (theme: Theme) => T): { styles: T; theme: Theme } {
  const { theme } = useTheme();
  const styles = useMemo(() => factory(theme), [factory, theme]);
  return { styles, theme };
}
