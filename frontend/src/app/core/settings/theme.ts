import { SchoolTheme, ThemeCorners, ThemeFont, ThemeScheme, ThemeState } from '../../../gen/schulkern/core/v1/theme';
import type { I18nKey } from '../i18n/i18n';

/** The stored theme a form was opened with, and a newer one that somebody else saved meanwhile. */
export interface Opened {
  state: ThemeState;
  newer: ThemeState | null;
}

/**
 * A stored theme arrives (the first answer, a live change, a gap). A form without a choice of its own follows it. One with
 * choices stays on the state it was opened with, and so on its version: the server then refuses its save instead of taking
 * back what the other person saved (UJ-11.E8).
 */
export function arrived(held: Opened | null, state: ThemeState, dirty: boolean): Opened {
  if (!held) return { state, newer: null };
  if (state.version <= (held.newer ?? held.state).version) return held;
  return dirty ? { state: held.state, newer: state } : { state, newer: null };
}

/** A preset of the studio (design/README §3): a hue, an intensity and an accent. */
export interface Preset {
  id: string;
  key: I18nKey;
  hue: number;
  chroma: number;
  accentHue: number;
}

export const PRESETS: readonly Preset[] = [
  { id: 'aare', key: 'settings.theme.preset.aare', hue: 220, chroma: 11, accentHue: 70 },
  { id: 'wald', key: 'settings.theme.preset.wald', hue: 155, chroma: 10, accentHue: 60 },
  { id: 'beere', key: 'settings.theme.preset.beere', hue: 355, chroma: 13, accentHue: 200 },
  { id: 'schiefer', key: 'settings.theme.preset.schiefer', hue: 255, chroma: 5, accentHue: 70 },
  { id: 'terrakotta', key: 'settings.theme.preset.terrakotta', hue: 40, chroma: 12, accentHue: 220 },
  { id: 'violett', key: 'settings.theme.preset.violett', hue: 300, chroma: 12, accentHue: 85 },
];

/** The three steps of the intensity; a preset between two steps shows the nearer one as chosen. */
export const INTENSITIES: readonly { id: string; key: I18nKey; chroma: number; from: number; to: number }[] = [
  { id: 'subtle', key: 'settings.theme.intensity.subtle', chroma: 5, from: 0, to: 7 },
  { id: 'normal', key: 'settings.theme.intensity.normal', chroma: 11, from: 8, to: 13 },
  { id: 'strong', key: 'settings.theme.intensity.strong', chroma: 16, from: 14, to: 99 },
];

export const ACCENTS: readonly { key: I18nKey; hue: number }[] = [
  { key: 'settings.theme.accent.amber', hue: 70 },
  { key: 'settings.theme.accent.coral', hue: 30 },
  { key: 'settings.theme.accent.turquoise', hue: 200 },
  { key: 'settings.theme.accent.lilac', hue: 300 },
];

export const CORNERS: readonly { id: string; key: I18nKey; value: ThemeCorners; radius: string }[] = [
  { id: 'sharp', key: 'settings.theme.corners.sharp', value: ThemeCorners.THEME_CORNERS_SHARP, radius: '3px' },
  { id: 'soft', key: 'settings.theme.corners.soft', value: ThemeCorners.THEME_CORNERS_SOFT, radius: '10px' },
  { id: 'round', key: 'settings.theme.corners.round', value: ThemeCorners.THEME_CORNERS_ROUND, radius: '18px' },
];

/** The fonts; a preview shows one through the class sk-ts-font--<id> (theme-studio.css). */
export const FONTS: readonly { id: string; key: I18nKey; value: ThemeFont }[] = [
  { id: 'inter', key: 'settings.theme.font.inter', value: ThemeFont.THEME_FONT_INTER },
  { id: 'system', key: 'settings.theme.font.system', value: ThemeFont.THEME_FONT_SYSTEM },
  { id: 'atkinson', key: 'settings.theme.font.atkinson', value: ThemeFont.THEME_FONT_ATKINSON },
];

export const DEFAULT_SCHEMES: readonly { id: string; key: I18nKey; value: ThemeScheme }[] = [
  { id: 'device', key: 'settings.theme.scheme.device', value: ThemeScheme.THEME_SCHEME_DEVICE },
  { id: 'light', key: 'settings.theme.scheme.light', value: ThemeScheme.THEME_SCHEME_LIGHT },
  { id: 'dark', key: 'settings.theme.scheme.dark', value: ThemeScheme.THEME_SCHEME_DARK },
];

/** The preset whose three values a theme has, if any. */
export function presetOf(t: SchoolTheme): Preset | undefined {
  return PRESETS.find((p) => p.hue === t.hue && p.chroma === t.chroma && p.accentHue === t.accentHue);
}

export function sameTheme(a: SchoolTheme, b: SchoolTheme): boolean {
  return (
    a.hue === b.hue &&
    a.chroma === b.chroma &&
    a.accentHue === b.accentHue &&
    a.corners === b.corners &&
    a.font === b.font &&
    a.defaultScheme === b.defaultScheme
  );
}

/** The relative luminance (WCAG) of an OKLCH colour, each sRGB channel clamped to 0–1 as a browser shows it. */
function luminance(lightness: number, chroma: number, hue: number): number {
  const a = chroma * Math.cos((hue * Math.PI) / 180);
  const b = chroma * Math.sin((hue * Math.PI) / 180);
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3;
  const clamp = (x: number) => Math.min(1, Math.max(0, x));
  return (
    0.2126 * clamp(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s) +
    0.7152 * clamp(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s) +
    0.0722 * clamp(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s)
  );
}

function ratio(x: number, y: number): number {
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/**
 * The contrast of the text on the main colour in both schemes: the tokens --sk-on-primary on --sk-primary of
 * design/project/sk.css. Their lightness is fixed, so every hue and intensity stays above 4.5:1 (settings.TestTheme… on
 * the server checks every pair of tokens).
 */
export function primaryContrast(hue: number, chroma: number): { light: number; dark: number } {
  const c = chroma / 100;
  return {
    light: ratio(luminance(0.99, 0, 0), luminance(0.5, c, hue)),
    dark: ratio(luminance(0.78, c * 0.9, hue), luminance(0.18, 0.03, hue)),
  };
}

/** The largest logo the server takes, and the largest file the studio reads. */
export const MAX_LOGO_BYTES = 200 * 1024;

/** "40 KB", "1 MB", "1.4 MB". */
export function fileSize(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${Number((bytes / (1024 * 1024)).toFixed(1))} MB`;
}
