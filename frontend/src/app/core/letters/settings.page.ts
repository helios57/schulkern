import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetLetterSettingsResponse, LetterTemplate } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { LETTER_LANGUAGES, LettersApi, refused } from './letters.api';
import { SignatureCard } from './signature-card';

/** A template while it is changed: a text for each language, empty where there is none. */
interface Draft {
  readonly id: string;
  readonly version: bigint;
  readonly name: string;
  readonly texts: Readonly<Record<string, { readonly title: string; readonly body: string }>>;
  readonly locale: string;
  readonly key: string;
  readonly touched: boolean;
}

interface Rules {
  readonly signers: Readonly<Record<string, string>>;
  readonly months: string;
  readonly years: string;
  readonly left: boolean;
}

const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  name: 'letters.problem.name',
  in_use: 'letters.template.inUse',
  title: 'letters.problem.title',
  body: 'letters.problem.body',
  locale: 'letters.problem.german',
  trial_months: 'letters.problem.months',
  letter_years: 'letters.problem.years',
};

/**
 * *Briefe und Bestätigungen* in the settings (boards LetterSettings, LetterSettingsPhone; slice 9B.49; REQ-CUST-COMM-031, -033; UJ-19.S50): the templates in the languages of
 * the school, who signs for which site, where the window of the envelopes is, how long trial children and letters stay, and the own signature.
 */
@Component({
  selector: 'sk-letter-settings-page',
  imports: [BackLink, Button, Chip, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote, SignatureCard],
  providers: [Leave],
  templateUrl: './settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LetterSettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly leave = inject(Leave);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly languages = LETTER_LANGUAGES;

  protected readonly data = signal<GetLetterSettingsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);

  private readonly typedRules = signal<{ readonly of: GetLetterSettingsResponse; readonly rules: Rules } | undefined>(
    undefined,
  );
  protected readonly rules = computed((): Rules => this.typedRules()?.rules ?? rulesOf(this.data()));
  /** Every site, and first the one answer for all of them. */
  protected readonly places = computed(() => [
    { id: '', name: this.i18n.t('letters.signers.all') },
    ...(this.data()?.sites ?? []),
  ]);
  /** What a shorter period would delete in the next night, once the server has said so. */
  protected readonly deletes = signal({ children: 0, letters: 0 });
  protected readonly asks = computed(() => this.deletes().children + this.deletes().letters > 0);
  protected readonly rulesSaved = signal('');
  protected readonly rulesProblem = signal('');
  protected readonly rulesStale = signal(false);
  private rulesKey = crypto.randomUUID();
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({
      dirty: () => !!this.draft()?.touched || !!this.typedRules(),
      discard: () => {
        this.draft.set(undefined);
        this.typedRules.set(undefined);
      },
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.settings();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the settings of the letters did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
    this.removing.set('');
  }

  protected edit(t?: LetterTemplate): void {
    this.clear();
    const texts = Object.fromEntries(
      LETTER_LANGUAGES.map(({ locale }) => {
        const text = t?.texts.find((x) => x.locale === locale);
        return [locale, { title: text?.title ?? '', body: text?.body ?? '' }];
      }),
    );
    this.draft.set({
      id: t?.id ?? '',
      version: t?.version ?? 0n,
      name: t?.name ?? '',
      texts,
      locale: 'de-CH',
      key: crypto.randomUUID(),
      touched: false,
    });
    focusAfterRender(this.injector, this.host, '[data-e2e="letters.template.name"]');
  }

  protected type(change: Partial<Draft>): void {
    this.draft.update((d) => (d ? { ...d, ...change, key: crypto.randomUUID(), touched: true } : d));
    this.problem.set('');
  }

  protected typeText(change: Partial<{ title: string; body: string }>): void {
    const d = this.draft();
    if (d) this.type({ texts: { ...d.texts, [d.locale]: { ...d.texts[d.locale]!, ...change } } });
  }

  protected speak(locale: string): void {
    this.draft.update((d) => (d ? { ...d, locale } : d));
  }

  protected has(d: Draft, locale: string): boolean {
    return !!(d.texts[locale]!.title.trim() || d.texts[locale]!.body.trim());
  }

  /** Puts a placeholder where the cursor stands in the text. */
  protected insert(word: string): void {
    const field = this.host.querySelector<HTMLTextAreaElement>('[data-e2e="letters.template.body"]');
    if (!field) return;
    field.setRangeText(`{${word}}`, field.selectionStart, field.selectionEnd, 'end');
    field.focus();
    this.typeText({ body: field.value });
  }

  protected close(): void {
    this.clear();
    this.draft.set(undefined);
  }

  protected async reload(): Promise<void> {
    const id = this.draft()?.id;
    this.close();
    await this.load();
    const now = this.data()?.templates.find((t) => t.id === id);
    if (now) this.edit(now);
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.clear();
    this.busy.set(true);
    try {
      const texts = Object.entries(d.texts)
        .filter(([locale]) => this.has(d, locale))
        .map(([locale, text]) => ({ locale, ...text }));
      await this.api.saveTemplate(d.key, { id: d.id, name: d.name, texts, version: d.version });
      await this.load();
      if (this.draft() === d) this.draft.set(undefined);
      this.saved.set(this.i18n.t('letters.saved'));
    } catch (error) {
      console.warn('the template was not saved', error);
      this.stale.set(refused(error, GrpcStatus.ABORTED));
      this.problem.set(this.why(error));
    } finally {
      this.busy.set(false);
    }
  }

  private why(error: unknown): string {
    if (refused(error, GrpcStatus.ABORTED)) return this.i18n.t('letters.stale');
    if (refused(error, GrpcStatus.ALREADY_EXISTS)) return this.i18n.t('letters.problem.nameTaken');
    if (refused(error, GrpcStatus.NOT_FOUND)) return this.i18n.t('letters.template.gone');
    if (!(error instanceof GrpcError)) return this.i18n.t('letters.failed');
    if (error.message.startsWith('placeholder:')) {
      const word = `{${error.message.slice('placeholder:'.length)}}`;
      if (error.code === GrpcStatus.FAILED_PRECONDITION) return this.i18n.t('letters.template.communeWord', { word });
      const all = (this.data()?.placeholders ?? []).map((w) => `{${w}}`).join(', ');
      return this.i18n.t('letters.problem.placeholderList', { word, all });
    }
    return this.i18n.t(PROBLEMS[error.message] ?? 'letters.failed');
  }

  protected async remove(t: LetterTemplate): Promise<void> {
    if (this.busy()) return;
    this.clear();
    this.busy.set(true);
    try {
      await this.api.removeTemplate(crypto.randomUUID(), t);
      await this.load();
      this.saved.set(this.i18n.t('letters.template.removed'));
    } catch (error) {
      console.warn('the template was not removed', error);
      if (refused(error, GrpcStatus.ABORTED)) await this.load();
      this.problem.set(this.why(error));
    } finally {
      this.busy.set(false);
    }
  }

  protected rule(change: Partial<Omit<Rules, 'signers'>> & { signer?: { site: string; user: string } }): void {
    const of = this.typedRules()?.of ?? this.data();
    if (!of) return;
    const was = this.rules();
    const { signer, ...rest } = change;
    const signers = signer ? { ...was.signers, [signer.site]: signer.user } : was.signers;
    this.typedRules.set({ of, rules: { ...was, ...rest, signers } });
    this.rulesKey = crypto.randomUUID();
    this.deletes.set({ children: 0, letters: 0 });
    this.rulesSaved.set('');
    this.rulesProblem.set('');
  }

  protected async reloadRules(): Promise<void> {
    this.typedRules.set(undefined);
    this.rulesProblem.set('');
    this.rulesStale.set(false);
    this.deletes.set({ children: 0, letters: 0 });
    await this.load();
  }

  protected async saveRules(): Promise<void> {
    const typed = this.typedRules();
    const of = typed?.of ?? this.data();
    if (!of || this.busy()) return;
    this.busy.set(true);
    this.rulesSaved.set('');
    this.rulesProblem.set('');
    this.rulesStale.set(false);
    try {
      const { signers, months, years, left } = this.rules();
      const would = await this.api.saveRules({
        idempotencyKey: this.rulesKey,
        signers: Object.entries(signers)
          .filter(([, userId]) => userId)
          .map(([siteId, userId]) => ({ siteId, userId })),
        trialMonths: /^\d{1,3}$/.test(months.trim()) ? Number(months) : 0,
        version: of.version,
        letterYears: /^\d{1,2}$/.test(years.trim()) ? Number(years) : -1,
        windowLeft: left,
        confirmedDeletions: this.deletes().children,
        confirmedLetters: this.deletes().letters,
      });
      this.deletes.set({ children: would.deletes, letters: would.deletesLetters });
      this.rulesKey = crypto.randomUUID();
      if (this.asks()) return;
      await this.load();
      if (this.typedRules() === typed) this.typedRules.set(undefined);
      this.rulesSaved.set(this.i18n.t('letters.saved'));
    } catch (error) {
      console.warn('the rules of the letters were not saved', error);
      this.rulesStale.set(refused(error, GrpcStatus.ABORTED));
      this.rulesProblem.set(this.why(error));
    } finally {
      this.busy.set(false);
    }
  }
}

function rulesOf(data: GetLetterSettingsResponse | undefined): Rules {
  return {
    signers: Object.fromEntries((data?.signers ?? []).map((s) => [s.siteId, s.userId])),
    months: String(data?.trialMonths ?? ''),
    years: String(data?.letterYears ?? ''),
    left: data?.windowLeft ?? false,
  };
}
