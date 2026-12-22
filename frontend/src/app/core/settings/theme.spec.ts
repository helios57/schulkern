import { ThemeCorners, ThemeFont, ThemeScheme } from '../../../gen/schulkern/core/v1/theme';
import { INTENSITIES, PRESETS, arrived, fileSize, presetOf, primaryContrast, sameTheme } from './theme';

const AARE = {
  hue: 220,
  chroma: 11,
  accentHue: 70,
  corners: ThemeCorners.THEME_CORNERS_SOFT,
  font: ThemeFont.THEME_FONT_INTER,
  defaultScheme: ThemeScheme.THEME_SCHEME_DEVICE,
};

describe('the school theme', () => {
  it('names the preset only while all three of its values stand', () => {
    expect(presetOf(AARE)?.id).toBe('aare');
    expect(presetOf({ ...AARE, corners: ThemeCorners.THEME_CORNERS_ROUND })?.id).toBe('aare');
    expect(presetOf({ ...AARE, accentHue: 200 })).toBeUndefined();
  });

  it('shows one intensity for every preset and every permitted value', () => {
    for (let chroma = 5; chroma <= 16; chroma++) {
      expect(INTENSITIES.filter((i) => chroma >= i.from && chroma <= i.to)).toHaveLength(1);
    }
    expect(PRESETS.every((p) => p.chroma >= 5 && p.chroma <= 16)).toBe(true);
  });

  it('sees every single change', () => {
    expect(sameTheme(AARE, { ...AARE })).toBe(true);
    for (const change of [
      { hue: 221 },
      { chroma: 12 },
      { accentHue: 71 },
      { corners: ThemeCorners.THEME_CORNERS_SHARP },
      { font: ThemeFont.THEME_FONT_SYSTEM },
      { defaultScheme: ThemeScheme.THEME_SCHEME_DARK },
    ]) {
      expect(sameTheme(AARE, { ...AARE, ...change })).toBe(false);
    }
  });

  it('computes the contrast of the text on the main colour', () => {
    // A pair with a known answer: hue and intensity do not count without chroma.
    const grey = primaryContrast(0, 0);
    expect(grey.light).toBeCloseTo(5.84, 1);
    for (let hue = 0; hue <= 360; hue += 5) {
      const strong = primaryContrast(hue, 16);
      expect(Math.min(strong.light, strong.dark)).toBeGreaterThanOrEqual(4.5);
    }
  });

  it('writes a file size as the warning says it', () => {
    expect(fileSize(40 * 1024)).toBe('40 KB');
    expect(fileSize(10)).toBe('1 KB');
    expect(fileSize(1024 * 1024)).toBe('1 MB');
    expect(fileSize(1.5 * 1024 * 1024)).toBe('1.5 MB');
  });

  it('keeps the version it was opened with while something is chosen', () => {
    const at = (version: bigint) => ({ theme: { ...AARE, hue: Number(version) }, hasLogo: false, version });
    const opened = arrived(null, at(1n), false);
    // Nothing chosen: the form follows.
    expect(arrived(opened, at(2n), false)).toEqual({ state: at(2n), newer: null });
    // Something chosen: a save goes out with the version of the opening.
    const waiting = arrived(opened, at(2n), true);
    expect(waiting).toEqual({ state: at(1n), newer: at(2n) });
    expect(arrived(waiting, at(3n), true)).toEqual({ state: at(1n), newer: at(3n) });
    // The same or an older state again changes nothing.
    expect(arrived(waiting, at(2n), true)).toBe(waiting);
    expect(arrived(waiting, at(1n), false)).toBe(waiting);
  });
});
