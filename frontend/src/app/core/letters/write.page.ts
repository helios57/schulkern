import {
  ChangeDetectionStrategy,
  Component,
  Injector,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetLetterDraftRequest, GetLetterDraftResponse, LetterHousehold } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { injectOwnNavigation } from '../own-navigation';
import { numericDate, parseDate, value } from '../people/labels';
import { School } from '../school';
import { SchoolLogo } from '../school-logo';
import { SaveNote } from '../settings/save-note';
import { whyNot } from './child-letters.page';
import { LETTER_LANGUAGES, LettersApi, refused } from './letters.api';

const PROBLEMS: Readonly<Record<string, I18nKey>> = {
  title: 'letters.problem.title',
  body: 'letters.problem.body',
  address: 'letters.problem.address',
  place: 'letters.problem.place',
  dated_on: 'letters.problem.date',
  values: 'letters.problem.values',
  signer_user_id: 'letters.problem.signer',
};

/** What stops a letter, as the server names it. */
const OPEN: Readonly<Record<string, I18nKey>> = {
  values: 'letters.open.values',
  address: 'letters.open.address',
  place: 'letters.open.place',
  signer: 'letters.open.signer',
};

/**
 * A new letter about a child (boards LetterWrite, LetterWritePhone; slice 9B.49; REQ-CUST-COMM-032; UJ-19.S51, S52): the office chooses the template, whom it goes to, the school year
 * and who signs, fills in what is missing and sees the letter as it will be printed. What is changed here changes no template.
 */
@Component({
  selector: 'sk-write-letter-page',
  imports: [BackLink, Button, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote, SchoolLogo],
  providers: [Leave],
  templateUrl: './write.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WriteLetterPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly api = inject(LettersApi);
  private readonly leave = inject(Leave);
  private readonly lead = injectOwnNavigation();
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly route = inject(ActivatedRoute).snapshot;
  protected readonly trial = this.route.data['trial'] === true;
  protected readonly id = this.route.paramMap.get('id') ?? '';
  protected readonly list = [this.trial ? '/letters/trial' : '/letters/of', this.id];
  protected readonly value = value;
  protected readonly numericDate = numericDate;

  /** What the office chose and typed; everything else is the server's proposal. */
  private readonly asked = signal<GetLetterDraftRequest>(
    GetLetterDraftRequest.fromPartial(this.trial ? { trialChildId: this.id } : { studentId: this.id }),
  );
  protected readonly draft = signal<GetLetterDraftResponse | undefined>(undefined);
  protected readonly failed = signal('');
  protected readonly problem = signal('');
  protected readonly busy = signal(false);
  private readonly touched = signal(false);
  private latest = 0;
  private loading: Promise<boolean> = Promise.resolve(false);
  private key = crypto.randomUUID();

  protected readonly own = computed(() => this.asked().text);
  protected readonly typed = computed(() => new Map(this.asked().values.map((v) => [v.placeholder, v.value])));
  protected readonly signer = computed(() => {
    const d = this.draft();
    return d?.leaders.find((l) => l.userId === d.signerUserId);
  });
  protected readonly languages = computed(() =>
    LETTER_LANGUAGES.filter((l) => this.draft()?.locales.includes(l.locale)),
  );
  /** What has to be there before the letter can be written. */
  protected readonly open = computed(() => (this.draft()?.open ?? []).filter((x) => x !== 'postal'));
  protected readonly openText = computed(() =>
    this.open()
      .map((x) => this.i18n.t(OPEN[x] ?? 'letters.open.values'))
      .join(', '),
  );

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({ dirty: () => this.touched(), discard: () => this.touched.set(false) });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  /** Reads the letter as it would be written now; false when it could not be read. */
  protected load(): Promise<boolean> {
    const mine = ++this.latest;
    const read = async (): Promise<boolean> => {
      try {
        const draft = await this.api.draft(this.asked());
        if (mine !== this.latest) return false;
        this.draft.set(draft);
        this.failed.set('');
        this.problem.set('');
        return true;
      } catch (error) {
        console.warn('the letter was not drafted', error);
        if (mine !== this.latest) return false;
        const why = error instanceof GrpcError ? this.why(error) : '';
        // What was typed is wrong: the page stays and says it. Everything else leaves nothing to write.
        if (why && this.draft()) this.problem.set(why);
        else {
          this.draft.set(undefined);
          this.failed.set(whyNot(this.i18n, error));
        }
        return false;
      }
    };
    return (this.loading = read());
  }

  private why(error: GrpcError): string {
    if (error.code !== GrpcStatus.INVALID_ARGUMENT) return '';
    const word = error.message.startsWith('placeholder:') ? error.message.slice('placeholder:'.length) : '';
    if (word) return this.i18n.t('letters.problem.placeholder', { word: `{${word}}` });
    const key = PROBLEMS[error.message];
    return key ? this.i18n.t(key) : '';
  }

  protected ask(change: Partial<GetLetterDraftRequest>): void {
    this.asked.update((a) => ({ ...a, ...change }));
    this.key = crypto.randomUUID();
    this.touched.set(true);
    void this.load();
  }

  /** The address belongs to a household: another one starts with its own. */
  protected to(home: LetterHousehold): void {
    this.ask({ guardianIds: home.guardianIds, address: undefined, locale: '' });
  }

  /** Whom the letter goes to, by name. */
  protected readonly toNames = computed(() => this.draft()?.households.find((h) => this.isTo(h))?.names ?? '');

  protected isTo(home: LetterHousehold): boolean {
    return home.guardianIds.join() === this.draft()?.guardianIds.join();
  }

  protected fill(placeholder: string, event: Event): void {
    const others = this.asked().values.filter((v) => v.placeholder !== placeholder);
    this.ask({ values: [...others, { placeholder, value: value(event) }] });
  }

  protected date(event: Event): void {
    const datedOn = parseDate(value(event));
    if (datedOn) this.ask({ datedOn });
    else this.problem.set(this.i18n.t('letters.problem.date'));
  }

  protected changeText(): void {
    const text = this.draft()?.text;
    if (!text) return;
    this.ask({ text: { ...text }, locale: text.locale, templateId: this.draft()!.templateId });
    focusAfterRender(this.injector, this.host, '[data-e2e="letters.text.title"]');
  }

  protected async write(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      // What was typed last is on its way: the letter is written as the page shows it afterwards.
      await this.loading;
      const draft = this.draft();
      if (!draft || this.problem()) return;
      if (this.open().length > 0) {
        this.problem.set(this.i18n.t('letters.problem.open', { what: this.openText() }));
        return;
      }
      // The day stands as it was shown, also when midnight passes meanwhile.
      await this.api.write(this.key, { ...this.asked(), datedOn: draft.datedOn }, draft.fingerprint);
      this.touched.set(false);
      await this.lead(() => ({ commands: this.list, extras: { replaceUrl: true } }));
    } catch (error) {
      console.warn('the letter was not written', error);
      if (refused(error, GrpcStatus.ABORTED)) {
        await this.load();
        this.problem.set(this.i18n.t('letters.changed'));
      } else {
        const why = error instanceof GrpcError ? this.why(error) : '';
        this.problem.set(why || whyNot(this.i18n, error, 'letters.failed'));
      }
    } finally {
      this.busy.set(false);
    }
  }
}
