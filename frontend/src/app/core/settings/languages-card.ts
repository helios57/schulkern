import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SaveSchoolSettingsResponse, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey, LOCALES, Locale } from '../i18n/i18n';
import { value } from '../people/labels';
import { LanguageDraft, draftOfLanguages, sameLanguages, switchedOff, toggled, withDefault } from './languages';
import { SettingsApi } from './settings.api';

/** Each language as it calls itself; the same in every dictionary. */
const NAMES: Readonly<Record<Locale, I18nKey>> = {
  'de-CH': 'shell.lang.name.de-CH',
  'fr-CH': 'shell.lang.name.fr-CH',
  'it-CH': 'shell.lang.name.it-CH',
  en: 'shell.lang.name.en',
};

/**
 * *Sprachen* (slice 5A.3; REQ-CUST-GOV-024; UJ-17.S21, E9, E22), a card of the school settings (board SettingsSchool): the
 * languages the school offers and the default for new accounts and the login page. The default language is always offered.
 * Before saving, the form says how many people use a language that goes, which one they get and that they are told.
 */
@Component({
  selector: 'sk-languages-card',
  imports: [Button, Chip, EffectLine, Field, Icon, Input],
  templateUrl: './languages-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LanguagesCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  protected readonly locales = LOCALES;
  protected readonly names = NAMES;

  protected readonly shown = computed(() => draftOfLanguages(this.api.settings()?.languages));
  /** The choice of the open form; null while the card is read. */
  protected readonly draft = signal<LanguageDraft | null>(null);
  protected readonly refused = signal<I18nKey | null>(null);
  protected readonly problem = signal<I18nKey | null>(null);
  /** Somebody else saved meanwhile: the choice stays, and it cannot be saved before *Neuen Stand laden*. */
  protected readonly stale = signal(false);
  protected readonly saving = signal(false);
  protected readonly savedAt = signal('');
  private key = '';
  private opened: SchoolSettings | null = null;

  /** "3 Personen nutzen Italiano. Danach gilt Français. Sie werden informiert."; empty when nobody uses what goes. */
  protected readonly effect = computed(() => {
    const draft = this.draft();
    if (!draft) return '';
    const { languages, people } = switchedOff(this.shown(), draft, this.api.settings()?.reach);
    if (people === 0) return '';
    return this.i18n.t(people === 1 ? 'settings.languages.effect.one' : 'settings.languages.effect.many', {
      n: people,
      languages: languages.map((l) => this.i18n.t(NAMES[l])).join(', '),
      next: this.i18n.t(NAMES[draft.def]),
    });
  });

  protected open(): void {
    this.key = crypto.randomUUID();
    this.opened = this.api.settings();
    this.draft.set(this.shown());
    this.refused.set(null);
    this.problem.set(null);
    this.stale.set(false);
    this.savedAt.set('');
  }

  protected close(): void {
    this.draft.set(null);
    this.stale.set(false);
    this.problem.set(null);
  }

  protected toggle(locale: Locale, event: Event): void {
    const box = event.target as HTMLInputElement;
    const next = toggled(this.draft()!, locale, box.checked);
    if (typeof next === 'string') {
      // The box stays ticked.
      box.checked = true;
      this.refused.set(next === 'last' ? 'settings.languages.last' : 'settings.languages.defaultStays');
      return;
    }
    this.refused.set(null);
    this.draft.set(next);
  }

  protected setDefault(event: Event): void {
    const def = LOCALES.find((l) => l === value(event));
    if (!def) return;
    this.refused.set(null);
    this.draft.update((d) => (d ? withDefault(d, def) : d));
  }

  protected async save(): Promise<void> {
    const draft = this.draft();
    if (!draft || this.saving()) return;
    this.saving.set(true);
    this.problem.set(null);
    this.refused.set(null);
    try {
      const answer = await this.send(draft);
      this.draft.set(null);
      this.savedAt.set(answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '');
    } catch (error) {
      console.warn('saving the languages failed', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        // Somebody else changed the languages since the form opened: the choice stays as ticked until *Neuen Stand laden*.
        this.stale.set(true);
      } else {
        this.problem.set('settings.error.save');
      }
    } finally {
      this.saving.set(false);
    }
  }

  /**
   * Sends the choice with the version the form started from. All cards of the settings share one version, so the server also
   * refuses it when only another card was saved meanwhile; while the languages are as they were, it is sent once more.
   */
  private async send(draft: LanguageDraft): Promise<SaveSchoolSettingsResponse> {
    const save = (expectedVersion: bigint) =>
      this.api.save({
        idempotencyKey: this.key,
        expectedVersion,
        section: { $case: 'languages', languages: { offered: [...draft.offered], defaultLanguage: draft.def } },
      });
    const version = this.opened?.version ?? 0n;
    try {
      return await save(version);
    } catch (error) {
      if (!(error instanceof GrpcError) || error.code !== GrpcStatus.ABORTED) throw error;
      await this.api.load().catch(() => undefined);
      const now = this.api.settings();
      if (!now || now.version === version || !sameLanguages(this.opened?.languages, now.languages)) throw error;
      return save(now.version);
    }
  }
}
