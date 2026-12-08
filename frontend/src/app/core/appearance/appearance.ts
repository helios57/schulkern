import { DOCUMENT, Injectable, computed, inject, signal } from '@angular/core';
import { I18n, LOCALES, Locale, MIRROR_KEY } from '../i18n/i18n';

/** The person's choices of the Appearance board (REQ-CUST-GOV-023): device follows the system. */
export type Scheme = 'device' | 'light' | 'dark';
export type Contrast = 'normal' | 'high';
export type TextSize = '100' | '112' | '125';

export interface Prefs {
  scheme: Scheme;
  contrast: Contrast;
  text: TextSize;
  locale: Locale;
}

const SCHEMES: readonly Scheme[] = ['device', 'light', 'dark'];
const CONTRASTS: readonly Contrast[] = ['normal', 'high'];
const SIZES: readonly TextSize[] = ['100', '112', '125'];

const pick = <T extends string>(options: readonly T[], value: unknown): T | undefined =>
  options.find((option) => option === value);

/**
 * The local mirror of the person's choices (localStorage): what this device last knew. Storage can
 * be blocked (a private window); then the mirror is empty and nothing fails.
 */
export function readMirror(storage: Storage | undefined): Partial<Prefs> {
  try {
    const raw: unknown = JSON.parse(storage?.getItem(MIRROR_KEY) ?? '{}');
    if (typeof raw !== 'object' || raw === null) return {};
    const value = raw as Record<string, unknown>;
    const out: Partial<Prefs> = {};
    const scheme = pick(SCHEMES, value['scheme']);
    const contrast = pick(CONTRASTS, value['contrast']);
    const text = pick(SIZES, value['text']);
    const locale = pick(LOCALES, value['locale']);
    if (scheme) out.scheme = scheme;
    if (contrast) out.contrast = contrast;
    if (text) out.text = text;
    if (locale) out.locale = locale;
    return out;
  } catch {
    return {};
  }
}

function writeMirror(storage: Storage | undefined, prefs: Prefs): void {
  try {
    storage?.setItem(MIRROR_KEY, JSON.stringify(prefs));
  } catch {
    // Blocked storage: the choice still applies, and the server keeps it for the next device.
  }
}

/**
 * The personal appearance and language on this device (FRONTEND-AND-UX §3): data-scheme,
 * data-contrast and data-text on the root element, lang through the translation service. "Device"
 * follows prefers-color-scheme (and prefers-contrast: more) live. Before sign-in the choice is local
 * (the language switch of the login page); signed in it is the person's, as WhoAmI and the live
 * changes (AppearanceChanged) report it, so it follows her to every device.
 */
@Injectable({ providedIn: 'root' })
export class Appearance {
  private readonly document = inject(DOCUMENT);
  private readonly i18n = inject(I18n);
  private readonly storage = storageOf(this.document);
  private readonly state = signal<Prefs>({
    scheme: 'device',
    contrast: 'normal',
    text: '100',
    ...readMirror(this.storage),
    locale: this.i18n.locale(),
  });
  private readonly systemDark = signal(false);
  private readonly systemMore = signal(false);
  /** The version of the person's stored choice that this device holds (WhoAmI, AppearanceChanged). */
  private version = -1n;

  /** The choices as the person made them. */
  readonly prefs = this.state.asReadonly();
  /** What the root element shows: device resolved to light or dark. */
  readonly resolved = computed(() => {
    const p = this.state();
    const device = p.scheme === 'device';
    return {
      scheme: device ? (this.systemDark() ? 'dark' : 'light') : p.scheme,
      contrast: p.contrast === 'high' || (device && this.systemMore()) ? 'high' : 'normal',
      text: p.text,
    } as const;
  });

  constructor() {
    const view = this.document.defaultView;
    this.follow(view, '(prefers-color-scheme: dark)', this.systemDark);
    this.follow(view, '(prefers-contrast: more)', this.systemMore);
    this.paint();
  }

  /** Writes what applies onto the root element (no effect: it runs at once, also before a render). */
  private paint(): void {
    const r = this.resolved();
    const root = this.document.documentElement;
    root.setAttribute('data-scheme', r.scheme);
    root.setAttribute('data-contrast', r.contrast);
    root.setAttribute('data-text', r.text);
  }

  /** Changes the choice on this device at once; the language loads first, then everything switches. */
  async choose(change: Partial<Prefs>): Promise<void> {
    const next = { ...this.state(), ...change };
    if (next.locale !== this.i18n.locale()) await this.i18n.use(next.locale);
    this.state.set(next);
    this.paint();
    writeMirror(this.storage, next);
  }

  /**
   * Takes the person's stored choice (WhoAmI, a live change, the answer of a save). A version that is
   * not newer than the one held is dropped, so an old event never undoes a newer choice.
   */
  async adopt(prefs: Prefs, version: bigint): Promise<void> {
    if (version <= this.version) return;
    this.version = version;
    await this.choose(prefs);
  }

  /** Marks a version as held without applying it: the answer to this device's own save. */
  hold(version: bigint): void {
    if (version > this.version) this.version = version;
  }

  /** Forgets the person's version (signed out); the choices stay on the device. */
  release(): void {
    this.version = -1n;
  }

  private follow(view: Window | null, query: string, into: ReturnType<typeof signal<boolean>>): void {
    const list = view?.matchMedia?.(query);
    if (!list) return;
    into.set(list.matches);
    list.addEventListener('change', (event) => {
      into.set(event.matches);
      this.paint();
    });
  }
}

function storageOf(document: Document): Storage | undefined {
  try {
    return document.defaultView?.localStorage;
  } catch {
    return undefined;
  }
}
