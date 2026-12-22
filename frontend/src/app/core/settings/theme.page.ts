import { ChangeDetectionStrategy, Component, DOCUMENT, DestroyRef, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../gen/schulkern/core/v1/settings';
import { SchoolTheme, ThemeState } from '../../../gen/schulkern/core/v1/theme';
import { BackLink } from '../back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';
import { EventStream } from '../rpc/events';
import { THEME_CHANGED } from '../rpc/session.store';
import { School } from '../school';
import { SchoolLogo } from '../school-logo';
import { logoFromFile } from './logo-file';
import {
  ACCENTS,
  CORNERS,
  DEFAULT_SCHEMES,
  FONTS,
  INTENSITIES,
  Opened,
  PRESETS,
  arrived,
  fileSize,
  presetOf,
  primaryContrast,
  sameTheme,
} from './theme';

/** A logo chosen on this page and not saved yet: its PNG, or the wish to have none. */
type LogoDraft = { kind: 'new'; name: string; size: string; png: Blob; url: string } | { kind: 'none' };

const LIGHT: I18nKey = 'settings.theme.read.light';
const DARK: I18nKey = 'settings.theme.read.dark';

/** What went wrong with a chosen file or a save. */
interface Problem {
  title?: I18nKey;
  key: I18nKey;
  params?: Readonly<Record<string, string>>;
}

/**
 * The theme studio (board ThemeStudio, slices 5A.1 and 5A.2; UJ-11.S7, S15, E7, E8): a preset, or hue, intensity and accent
 * one by one, the corners, the font, the scheme of new accounts and the logo. Everything shows at once in the preview, in
 * light and dark, and nowhere else: only *Speichern* changes the school theme, then for everyone and live. *Zurücksetzen*
 * takes back what is not saved.
 */
@Component({
  selector: 'sk-theme-page',
  imports: [Button, Chip, Icon, RouterLink, SchoolLogo, BackLink],
  templateUrl: './theme.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ThemePage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly document = inject(DOCUMENT);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SettingsServiceDefinition;

  protected readonly presets = PRESETS;
  protected readonly intensities = INTENSITIES;
  protected readonly accents = ACCENTS;
  protected readonly corners = CORNERS;
  protected readonly fonts = FONTS;
  protected readonly schemes = DEFAULT_SCHEMES;
  protected readonly value = value;
  /** The colour band above the hue slider. */
  protected readonly ramp = Array.from({ length: 24 }, (_, i) => i * 15 + 7.5);
  protected readonly previews: readonly { scheme: 'light' | 'dark'; label: I18nKey; alt: I18nKey }[] = [
    { scheme: 'light', label: 'settings.theme.preview.light', alt: 'settings.theme.preview.light.alt' },
    { scheme: 'dark', label: 'settings.theme.preview.dark', alt: 'settings.theme.preview.dark.alt' },
  ];

  /** The stored theme this form was opened with, and a newer one; null until the first answer. */
  private readonly held = signal<Opened | null>(null);
  private readonly stored = computed(() => this.held()?.state ?? null);
  /** Somebody else saved meanwhile: the choice stays, and it cannot be saved before *Neuen Stand laden*. */
  protected readonly newer = computed(() => !!this.held()?.newer && !this.saving());
  /** The choice on this page. */
  protected readonly draft = signal<SchoolTheme | null>(null);
  protected readonly logoDraft = signal<LogoDraft | null>(null);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  protected readonly saved = signal(false);
  protected readonly logoProblem = signal<Problem | null>(null);
  protected readonly problem = signal<Problem | null>(null);
  /** One key per state of the form: a repeated click or a retry after a lost answer saves once. */
  private key = crypto.randomUUID();

  protected readonly dirty = computed(() => {
    const s = this.stored()?.theme;
    const d = this.draft();
    return !!s && !!d && (!sameTheme(s, d) || this.logoDraft() !== null);
  });
  protected readonly preset = computed(() => presetOf(this.draft()!)?.id);
  protected readonly radius = computed(() => CORNERS.find((c) => c.value === this.draft()?.corners)?.radius);
  protected readonly fontClass = computed(
    () => `sk-ts-font--${FONTS.find((f) => f.value === this.draft()?.font)?.id ?? 'inter'}`,
  );
  protected readonly contrast = computed(() => {
    const d = this.draft()!;
    const r = primaryContrast(d.hue, d.chroma);
    return [
      { id: 'light', key: LIGHT, text: r.light.toFixed(1), ok: r.light >= 4.5 },
      { id: 'dark', key: DARK, text: r.dark.toFixed(1), ok: r.dark >= 4.5 },
    ];
  });
  /** The logo as the preview shows it: the chosen one, else the stored one; empty for the initials. */
  protected readonly logo = computed(() => {
    const d = this.logoDraft();
    if (d?.kind === 'new') return d.url;
    if (d?.kind === 'none') return '';
    return this.school.logo();
  });
  /** On a demo instance nobody uploads a picture for everyone to see (REQ-TECH-QA-012); the server refuses it too. */
  protected readonly demo = computed(() => this.school.testing()?.demo === true);
  protected readonly newLogo = computed(() => {
    const d = this.logoDraft();
    return d?.kind === 'new' ? d : null;
  });

  constructor() {
    this.load().catch((error: unknown) => {
      console.warn('the theme did not load', error);
      this.failed.set(true);
    });
    const events = inject(EventStream);
    // Another admin saved, or the stream had a gap: the stored theme is read again.
    const reread = () => void this.load().catch(() => undefined);
    const live = events.of(THEME_CHANGED).subscribe((event) => {
      if (event.rowVersion > (this.stored()?.version ?? 0n)) reread();
    });
    const snapshots = events.snapshots.subscribe(reread);
    inject(DestroyRef).onDestroy(() => {
      live.unsubscribe();
      snapshots.unsubscribe();
    });
  }

  private async load(): Promise<void> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.getTheme, {}));
    if (answer.state) this.take(answer.state);
  }

  /** Takes a stored theme; choices that are not saved stay on the page, with the version they were made on. */
  private take(state: ThemeState): void {
    const dirty = this.dirty();
    const held = arrived(this.held(), state, dirty);
    this.held.set(held);
    if (!dirty && held.state.theme) this.draft.set(held.state.theme);
  }

  protected set(patch: Partial<SchoolTheme>): void {
    this.draft.update((d) => (d ? { ...d, ...patch } : d));
    this.touched();
  }

  private touched(): void {
    this.key = crypto.randomUUID();
    this.saved.set(false);
    this.problem.set(null);
  }

  /** The chosen file: turned into a PNG here, or refused with the reason; everything else on the page stays. */
  protected async pick(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // the same file can be chosen again
    if (!file) return;
    this.logoProblem.set(null);
    const logo = await logoFromFile(file, this.document);
    if (logo === 'big') {
      this.logoProblem.set({
        title: 'settings.theme.logo.big.title',
        key: 'settings.theme.logo.big',
        params: { name: file.name, size: fileSize(file.size) },
      });
      return;
    }
    if (logo === 'unreadable') {
      this.logoProblem.set({ key: 'settings.theme.logo.unreadable', params: { name: file.name } });
      return;
    }
    this.logoDraft.set({ kind: 'new', name: file.name, size: fileSize(logo.png.size), ...logo });
    this.touched();
  }

  protected removeLogo(): void {
    this.logoProblem.set(null);
    this.logoDraft.set(this.school.logo() ? { kind: 'none' } : null);
    this.touched();
  }

  /** Drops what is not saved, only at this click: back to the stored theme, or to the newer one that somebody else saved. */
  protected reset(): void {
    const newer = this.held()?.newer;
    if (newer) this.held.set({ state: newer, newer: null });
    this.logoDraft.set(null);
    this.logoProblem.set(null);
    const theme = this.stored()?.theme;
    if (theme) this.draft.set(theme);
    this.touched();
  }

  protected async save(): Promise<void> {
    const theme = this.draft();
    const stored = this.stored();
    if (!theme || !stored || this.saving()) return;
    this.saving.set(true);
    this.problem.set(null);
    const logo = this.logoDraft();
    try {
      const answer = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.setTheme, {
          idempotencyKey: this.key,
          expectedVersion: stored.version,
          theme,
          logoPng: logo?.kind === 'new' ? new Uint8Array(await logo.png.arrayBuffer()) : new Uint8Array(),
          removeLogo: logo?.kind === 'none',
        }),
      );
      const state = answer.state;
      const newer = this.held()?.newer;
      if (state?.theme) {
        this.held.set({ state, newer: null });
        this.draft.set(state.theme);
        // This client restyles with the answer, the others with the live change.
        this.school.applyTheme(Number(state.version), state.hasLogo);
      }
      this.logoDraft.set(null);
      this.logoProblem.set(null);
      this.key = crypto.randomUUID();
      this.saved.set(true);
      if (newer) this.take(newer); // the live change of this save, or one that somebody made right after it
    } catch (error) {
      console.warn('saving the theme failed', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        // Somebody else saved meanwhile and the live change did not come yet: the newer state is asked for, the choice stays.
        await this.load().catch(() => undefined);
        if (!this.held()?.newer) this.problem.set({ key: 'settings.error.save' });
      } else if (error instanceof GrpcError && error.message === 'demo_logo') {
        this.problem.set({ key: 'settings.theme.logo.demo' });
      } else {
        this.problem.set({ key: 'settings.error.save' });
      }
    } finally {
      this.saving.set(false);
    }
  }
}
