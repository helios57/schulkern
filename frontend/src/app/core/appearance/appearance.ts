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

/** Saves the person's choice on the server and answers the version it was stored with. */
export type SaveAppearance = (prefs: Prefs) => Promise<bigint>;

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
  /** Choices of this device that no save has confirmed yet: they win over any stored choice. */
  private pending: Partial<Prefs> = {};
  private saving = false;
  private queue: Promise<void> = Promise.resolve();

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
  choose(change: Partial<Prefs>): Promise<void> {
    return this.apply(() => ({ ...this.state(), ...change }));
  }

  /**
   * Applies one change after the ones before it, so a slow language load never overwrites a later
   * choice. The next state is computed when its turn comes; commit runs only once the language has
   * loaded, right before the state changes.
   */
  private apply(next: () => Prefs, commit?: () => void): Promise<void> {
    const run = this.queue.then(async () => {
      const prefs = next();
      if (prefs.locale !== this.i18n.locale()) await this.i18n.use(prefs.locale);
      commit?.();
      this.state.set(prefs);
      this.paint();
      writeMirror(this.storage, prefs);
    });
    this.queue = run.catch(() => undefined);
    return run;
  }

  /**
   * Takes the person's stored choice (WhoAmI, a live change). A version that is not newer than the
   * one held is dropped, so an old event never undoes a newer choice; choices of this device that
   * are not saved yet stay on top of it and are saved next.
   */
  async adopt(prefs: Prefs, version: bigint): Promise<void> {
    if (version <= this.version) return;
    this.version = version;
    await this.apply(() => ({ ...prefs, ...this.pending }));
  }

  /**
   * A choice of the person on the Appearance page: it applies at once and is then saved with her
   * (send). A choice made while a save runs is sent when that save is done; the last one wins.
   * Resolves 'queued' when a running save takes it over, 'failed' when the language did not load
   * (nothing changed, nothing is saved) or the save failed.
   */
  async want(change: Partial<Prefs>, send: SaveAppearance): Promise<'saved' | 'failed' | 'queued'> {
    try {
      // Pending only once it applies: a language that never loaded is never saved.
      await this.apply(
        () => ({ ...this.state(), ...change }),
        () => (this.pending = { ...this.pending, ...change }),
      );
    } catch (error) {
      console.warn('The appearance could not be applied', error);
      return 'failed';
    }
    if (this.saving) return 'queued';
    this.saving = true;
    try {
      while (Object.keys(this.pending).length > 0) {
        const sent = { ...this.state(), ...this.pending };
        const version = await send(sent);
        // Only what was sent is saved; a newer choice made meanwhile stays pending.
        for (const key of Object.keys(this.pending) as (keyof Prefs)[]) {
          if (this.pending[key] === sent[key]) delete this.pending[key];
        }
        // The server stored all of sent at this version: show it (with the choices still unsaved on
        // top), also over a change of another device that came in before the answer. A newer change
        // already held stays.
        if (version > this.version) {
          this.version = version;
          await this.apply(() => ({ ...sent, ...this.pending }));
        }
      }
      return 'saved';
    } catch (error) {
      console.warn('The appearance was not saved', error);
      // The choice stays on this device; the person's stored choice applies again with its next change.
      this.pending = {};
      return 'failed';
    } finally {
      this.saving = false;
    }
  }

  /** Forgets the person's version and unsaved choices (signed out); the choices stay on the device. */
  release(): void {
    this.version = -1n;
    this.pending = {};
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
