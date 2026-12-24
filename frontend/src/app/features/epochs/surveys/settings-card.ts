import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { SurveySettings, SurveyText } from '../../../../gen/schulkern/epochs/v1/surveys';
import { I18n } from '../../../core/i18n/i18n';
import { checked, value } from '../../../core/people/labels';
import { SaveNote } from '../../../core/settings/save-note';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import {
  LANGUAGE_KEY,
  MAX_STATEMENTS,
  NO_TEXT,
  STATEMENT,
  TEXTS,
  TextField,
  draftOf,
  missingLanguages,
  textProblem,
} from './settings-draft';
import { LANGUAGES, Language, textIn } from './surveys';
import { SurveysApi } from './surveys.api';

/**
 * *Fragen und Einstellungen* of the surveys (board SurveyAdmin; REQ-CUST-ACAD-068; UJ-19.S40, E40): the questions and the words of the scale in
 * four languages, who answers, the proposed period and the automatic reminder. They hold for the surveys that open afterwards. When somebody
 * else saved meanwhile, nothing is saved, what is typed stays, and *Neuen Stand laden* opens the form again.
 */
@Component({
  selector: 'sk-survey-settings-card',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './settings-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SurveySettingsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SurveysApi);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly texts = TEXTS;
  protected readonly languages = LANGUAGES;
  protected readonly most = MAX_STATEMENTS;
  protected readonly languageKey = LANGUAGE_KEY;
  protected readonly weeks = [1, 2, 3, 4, 5, 6, 7, 8] as const;
  protected readonly reminders = Array.from({ length: 15 }, (_, n) => n);

  protected readonly saved = signal<SurveySettings | undefined>(undefined);
  private readonly defaults = signal<SurveySettings | undefined>(undefined);
  private version = 0n;
  protected readonly failed = signal(false);
  protected readonly editing = signal(false);
  protected readonly draft = signal<SurveySettings>(draftOf(undefined));
  /** The version the form was opened with. */
  private opened = 0n;
  protected readonly language = signal<Language>('de');
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly ok = signal(false);
  protected readonly problem = signal<'' | 'save' | 'stale'>('');

  protected readonly missing = computed(() =>
    missingLanguages(this.draft().questions)
      .map((l) => this.i18n.t(LANGUAGE_KEY[l]))
      .join(', '),
  );
  protected readonly statements = computed(() => this.draft().questions?.statements ?? []);
  protected readonly noAudience = computed(() => !this.draft().students && !this.draft().guardians);
  private readonly wrong = computed(
    () =>
      this.noAudience() ||
      this.statements().length === 0 ||
      TEXTS.some((f) => textProblem(f, this.draft().questions?.[f.name])) ||
      this.statements().some((t) => textProblem(STATEMENT, t)),
  );
  protected readonly refused = computed(() => this.editing() && this.tried() && this.wrong());
  protected readonly unsaved = computed(() => {
    if (!this.editing()) return '';
    if (this.refused()) return this.i18n.t('survey.e.entry');
    const p = this.problem();
    return p === '' ? '' : this.i18n.t(p === 'stale' ? 'survey.e.stale' : 'survey.e.save');
  });

  constructor() {
    this.language.set(this.i18n.locale().slice(0, 2) as Language);
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const r = await this.api.settings();
      this.saved.set(r.settings);
      this.defaults.set(r.defaults);
      this.version = r.rowVersion;
      this.failed.set(false);
    } catch (error) {
      console.warn('the settings of the surveys did not load', error);
      this.failed.set(true);
    }
  }

  protected shown(field: TextField): string {
    return textIn(this.saved()?.questions?.[field.name], this.i18n.locale()) || this.i18n.t('survey.text.none');
  }

  protected audience(s: SurveySettings): string {
    return [
      ...(s.students ? [this.i18n.t('survey.set.students')] : []),
      ...(s.guardians ? [this.i18n.t(s.students ? 'survey.set.guardians' : 'survey.set.guardians.all')] : []),
    ].join(' · ');
  }

  protected weeksText(n: number): string {
    return n === 1 ? this.i18n.t('survey.set.weeks.one') : this.i18n.t('survey.set.weeks.value', { n });
  }

  protected reminderText(n: number): string {
    if (n === 0) return this.i18n.t('survey.set.reminder.none');
    return n === 1 ? this.i18n.t('survey.set.reminder.one') : this.i18n.t('survey.set.reminder.many', { n });
  }

  protected open(): void {
    this.draft.set(draftOf(this.saved()));
    this.opened = this.version;
    this.tried.set(false);
    this.ok.set(false);
    this.problem.set('');
    this.editing.set(true);
  }

  /** *Neuen Stand laden*: what is typed goes, the form starts with what holds now. */
  protected async reload(): Promise<void> {
    await this.load();
    this.open();
  }

  /** *Vorgabe wiederherstellen*: the built-in settings in the form; they hold once they are saved. */
  protected restore(): void {
    this.draft.set(draftOf(this.defaults()));
  }

  protected change(change: Partial<SurveySettings>): void {
    this.draft.update((d) => ({ ...d, ...change }));
  }

  protected text(field: TextField): string {
    return this.draft().questions?.[field.name]?.[this.language()] ?? '';
  }

  protected write(field: TextField, text: string): void {
    const q = this.draft().questions;
    const was = q?.[field.name] ?? NO_TEXT;
    this.change({
      questions: { ...draftOf(this.draft()).questions!, [field.name]: { ...was, [this.language()]: text } },
    });
  }

  protected error(field: TextField): string | undefined {
    return this.tried() ? this.errorText(field, this.draft().questions?.[field.name]) : undefined;
  }

  private errorText(field: Pick<TextField, 'longest' | 'missing'>, text: SurveyText | undefined): string | undefined {
    const e = textProblem(field, text);
    if (!e) return undefined;
    return e.kind === 'long'
      ? this.i18n.t('survey.set.e.long', { n: field.longest, language: this.i18n.t(LANGUAGE_KEY[e.language!]) })
      : this.i18n.t(field.missing!);
  }

  private statementsTo(statements: SurveyText[]): void {
    this.change({ questions: { ...draftOf(this.draft()).questions!, statements } });
  }

  protected writeStatement(i: number, text: string): void {
    this.statementsTo(this.statements().map((t, n) => (n === i ? { ...t, [this.language()]: text } : t)));
  }

  protected addStatement(): void {
    if (this.statements().length < MAX_STATEMENTS) this.statementsTo([...this.statements(), { ...NO_TEXT }]);
  }

  protected removeStatement(i: number): void {
    this.statementsTo(this.statements().filter((_, n) => n !== i));
  }

  protected statementError(i: number): string | undefined {
    return this.tried() ? this.errorText(STATEMENT, this.statements()[i]) : undefined;
  }

  protected shownStatements(s: SurveySettings): string[] {
    return (s.questions?.statements ?? []).map((t) => textIn(t, this.i18n.locale()));
  }

  protected number(event: Event): number {
    return Number(value(event));
  }

  protected async save(): Promise<void> {
    this.tried.set(true);
    if (this.saving() || this.wrong()) return;
    this.saving.set(true);
    this.problem.set('');
    try {
      const r = await this.api.saveSettings(crypto.randomUUID(), this.draft(), this.opened);
      this.saved.set(r.settings);
      this.version = r.rowVersion;
      this.editing.set(false);
      this.ok.set(true);
    } catch (error) {
      console.warn('the settings of the surveys were not saved', error);
      this.problem.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED ? 'stale' : 'save');
    } finally {
      this.saving.set(false);
    }
  }
}
