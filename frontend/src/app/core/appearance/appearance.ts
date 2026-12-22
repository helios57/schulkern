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
  /**
   * The newest stored choice of the person this device knows, with its version: from WhoAmI, the
   * live changes and the answers to its own saves. Null before sign-in.
   */
  private stored: { prefs: Prefs; version: bigint } | null = null;
  /** Choices of this device that no save has confirmed yet and whose language has loaded. */
  private pending: Partial<Prefs> = {};
  private saving = false;
  /** Every change of stored, pending and the screen runs here, one after the other. */
  private queue: Promise<unknown> = Promise.resolve();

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

  /** Runs a task after the ones before it, so no two changes interleave. */
  private serial<T>(task: () => Promise<T>): Promise<T> {
    const run = this.queue.then(task);
    this.queue = run.catch(() => undefined);
    return run;
  }

  /** What the screen must show: the stored choice with the unsaved ones on top. */
  private target(stored = this.stored, pending = this.pending): Prefs {
    return { ...(stored?.prefs ?? this.state()), ...pending };
  }

  /** Shows prefs: the language loads first (it may fail; then nothing changes), then all switches. */
  private async show(prefs: Prefs): Promise<void> {
    if (prefs.locale !== this.i18n.locale()) await this.i18n.use(prefs.locale);
    if (this.i18n.locale() !== prefs.locale) throw new Error('language switch superseded');
    this.state.set(prefs);
    this.paint();
    writeMirror(this.storage, prefs);
  }

  /**
   * Changes the choice on this device at once, before sign-in (the login page's language switch):
   * the language loads first, then everything switches.
   */
  choose(change: Partial<Prefs>): Promise<void> {
    return this.serial(() => this.show({ ...this.state(), ...change }));
  }

  /**
   * The language the pages start in (slice 5A.3; UJ-17.S21): what this device chose, while the school still offers it, else
   * the school's default language. Nothing is remembered of it, so a visitor follows the default when it changes; whoever is
   * signed in gets her own language with WhoAmI. Never rejects: without the texts the page stays as it is.
   */
  begin(offered: readonly Locale[], fallback: Locale): Promise<void> {
    const chosen = readMirror(this.storage).locale;
    const locale = chosen && offered.includes(chosen) ? chosen : fallback;
    return this.serial(async () => {
      try {
        if (locale !== this.i18n.locale()) await this.i18n.use(locale);
        this.state.update((prefs) => ({ ...prefs, locale }));
      } catch (error) {
        console.warn('The start language could not be loaded', error);
      }
    });
  }

  /**
   * Takes the person's stored choice (WhoAmI, a live change). A version that is not newer than the
   * one held is dropped, so an old event never undoes a newer choice. The version counts as held
   * only once its language has loaded, so the same version is taken again later (a WhoAmI after a
   * reconnect). Never rejects: a failed language load leaves the device as it was.
   */
  adopt(prefs: Prefs, version: bigint): Promise<void> {
    return this.serial(async () => {
      if (this.stored && version <= this.stored.version) return;
      const stored = { prefs, version };
      try {
        await this.show(this.target(stored));
        this.stored = stored;
      } catch (error) {
        console.warn('The stored appearance could not be applied', error);
      }
    });
  }

  /**
   * A choice of the person on the Appearance page: it applies at once and is then saved with her
   * (send). A choice made while a save runs is sent when that save is done; the last one wins. The
   * screen is always the stored choice with the unsaved ones on top. Resolves 'queued' when a running
   * save takes it over, 'failed' when the language did not load (nothing changed, nothing is saved)
   * or the save failed (the screen returns to the stored choice).
   */
  async want(change: Partial<Prefs>, send: SaveAppearance): Promise<'saved' | 'failed' | 'queued'> {
    const applied = await this.serial(async () => {
      const pending = { ...this.pending, ...change };
      try {
        await this.show(this.target(this.stored, pending));
      } catch (error) {
        console.warn('The appearance could not be applied', error);
        return false;
      }
      this.pending = pending;
      return true;
    });
    if (!applied) return 'failed';
    if (this.saving) return 'queued';
    this.saving = true;
    try {
      while (Object.keys(this.pending).length > 0) {
        const sent = await this.serial(() => Promise.resolve(this.target()));
        const version = await send(sent);
        await this.serial(async () => {
          // The server stored all of sent at this version, unless a newer version is held already.
          if (!this.stored || version > this.stored.version) this.stored = { prefs: sent, version };
          // Only what was sent is saved; a newer choice made meanwhile stays pending.
          for (const key of Object.keys(this.pending) as (keyof Prefs)[]) {
            if (this.pending[key] === sent[key]) delete this.pending[key];
          }
          await this.rerender();
        });
      }
      return 'saved';
    } catch (error) {
      console.warn('The appearance was not saved', error);
      await this.serial(async () => {
        this.pending = {};
        await this.rerender();
      });
      return 'failed';
    } finally {
      this.saving = false;
    }
  }

  /** Shows the stored choice with the unsaved ones on top; their languages loaded before. */
  private async rerender(): Promise<void> {
    try {
      await this.show(this.target());
    } catch (error) {
      console.warn('The appearance could not be applied', error);
    }
  }

  /** Forgets the person's stored choice and unsaved choices (signed out); the screen stays. */
  release(): void {
    this.stored = null;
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
