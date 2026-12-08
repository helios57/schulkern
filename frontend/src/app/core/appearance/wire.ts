import { Contrast, Scheme, Appearance as WireAppearance } from '../../../gen/schulkern/core/v1/session';
import { DEFAULT_LOCALE, LOCALES } from '../i18n/i18n';
import type { Prefs, TextSize } from './appearance';

/**
 * Between the wire (core.v1.Appearance and a locale tag) and the device's choices. In its own module,
 * so only the signed-in shell, which has the RPC client, loads the generated code.
 */
export function fromWire(appearance: WireAppearance | undefined, locale: string): Prefs {
  const size = String(appearance?.textSize ?? 100);
  return {
    scheme:
      appearance?.scheme === Scheme.SCHEME_DARK
        ? 'dark'
        : appearance?.scheme === Scheme.SCHEME_LIGHT
          ? 'light'
          : 'device',
    contrast: appearance?.contrast === Contrast.CONTRAST_HIGH ? 'high' : 'normal',
    text: size === '112' || size === '125' ? (size as TextSize) : '100',
    locale: LOCALES.find((l) => l === locale) ?? DEFAULT_LOCALE,
  };
}

export function toWire(prefs: Prefs): { appearance: WireAppearance; locale: string } {
  return {
    appearance: {
      scheme:
        prefs.scheme === 'dark'
          ? Scheme.SCHEME_DARK
          : prefs.scheme === 'light'
            ? Scheme.SCHEME_LIGHT
            : Scheme.SCHEME_DEVICE,
      contrast: prefs.contrast === 'high' ? Contrast.CONTRAST_HIGH : Contrast.CONTRAST_NORMAL,
      textSize: Number(prefs.text),
    },
    locale: prefs.locale,
  };
}
