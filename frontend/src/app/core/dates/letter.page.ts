import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import type { GetDateLetterResponse, SchoolDate } from '../../../gen/schulkern/core/v1/dates';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { DatesApi } from './dates.api';
import { daysText, movedDays, timeText } from './words';

/** What a letter is of: a year, and who gets it (a guardian; the child of a letter without a recipient) or a site and a level. */
interface Of {
  readonly yearId: string;
  readonly guardianId: string;
  readonly studentId: string;
  readonly siteId: string;
  readonly levelId: string;
}

/**
 * *Brief ansehen* (board DateLetter; REQ-CUST-COMM-024; UJ-17.S154, S155): the letter with the dates as a family gets it, or for a site and a level, with
 * the text that the school admin writes once for a school year. The PDF says the same.
 */
@Component({
  selector: 'sk-date-letter-page',
  imports: [BackLink, Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './letter.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DateLetterPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  private readonly leave = inject(Leave);
  private readonly asked = inject(ActivatedRoute).snapshot.queryParamMap;
  protected readonly value = value;

  protected readonly state = signal<GetDateLetterResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly printing = signal(false);
  protected readonly busy = signal(false);
  /** The text in the form with the one it was opened with and its version. */
  protected readonly typed = signal<{ text: string; from: string; version: bigint } | undefined>(undefined);
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });
  /** What the address asks for, `?year=&to=&child=`, and what is chosen since. */
  protected readonly of = signal<Of>({
    yearId: this.asked.get('year') ?? '',
    guardianId: this.asked.get('to') ?? '',
    studentId: this.asked.get('child') ?? '',
    siteId: '',
    levelId: '',
  });

  private readonly year = computed(() => this.state()?.years.find((y) => y.id === this.state()?.yearId));
  protected readonly yearName = computed(() => this.year()?.name ?? '');
  protected readonly editable = computed(
    () => this.session.view() === Role.ROLE_SCHOOL_ADMIN && this.year()?.over === false,
  );
  /** The letter of a family; else the one of a site and a level. */
  protected readonly family = computed(() => !!(this.of().guardianId || this.of().studentId));
  /** Whom the letter is for, as the paper says it. */
  protected readonly whom = computed(() => {
    const s = this.state()!;
    if (s.children.length > 0)
      return this.i18n.t('dates.letter.family', {
        names: s.children.map((c) => `${c.name} (${c.className})`).join(', '),
      });
    const { siteId, levelId } = this.of();
    return [s.sites.find((x) => x.id === siteId)?.name, s.levels.find((x) => x.id === levelId)?.name]
      .filter(Boolean)
      .join(' · ');
  });

  constructor() {
    this.leave.watch({
      dirty: () => this.typed() !== undefined && this.typed()!.text !== this.typed()!.from,
      discard: () => this.typed.set(undefined),
    });
    effect(() => {
      this.api.changes();
      this.of();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  protected show(change: Partial<Of>): void {
    this.of.update((of) => ({ ...of, ...change }));
  }

  /** The text belongs to the year, so a typed one is asked about before another year is shown. */
  protected async pickYear(event: Event): Promise<void> {
    const id = value(event);
    if (await this.leave.mayLeave()) {
      this.typed.set(undefined);
      this.show({ yearId: id });
    } else (event.target as HTMLSelectElement).value = this.state()!.yearId;
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const answer = await this.api.letter(this.of());
    if (call !== this.latest) return;
    this.state.set(answer);
    this.failed.set(false);
  }

  protected days(d: SchoolDate): string {
    return daysText(this.i18n, d);
  }

  protected when(d: SchoolDate): string {
    const moved = movedDays(d);
    return [timeText(this.i18n, d), d.place, moved && this.i18n.t('dates.moved', { days: moved })]
      .filter(Boolean)
      .join(' · ');
  }

  protected edit(): void {
    const { text, textVersion } = this.state()!;
    this.problem.set('');
    this.stale.clear();
    this.typed.set({ text, from: text, version: textVersion });
  }

  protected type(text: string): void {
    this.typed.update((t) => t && { ...t, text });
  }

  protected async save(): Promise<void> {
    const t = this.typed();
    if (!t || this.busy()) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      await this.api.saveLetterText(this.state()!.yearId, t.text, t.version);
      await this.load();
      // What she typed while it was being saved stays in the form.
      const more = this.typed();
      if (more && more.text !== t.text) this.typed.set({ text: more.text, from: t.text, version: t.version + 1n });
      else this.typed.set(undefined);
    } catch (error) {
      console.warn('the text of the letter was not saved', error);
      if (!this.stale.refused(error)) this.problem.set(this.i18n.t('dates.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load());
    if (!this.stale.is()) this.edit();
  }

  protected async pdf(): Promise<void> {
    if (this.printing()) return;
    this.printing.set(true);
    this.failed.set(false);
    try {
      saveFile(this.document, await this.api.letterPdf({ ...this.of(), yearId: this.state()!.yearId }));
    } catch (error) {
      console.warn('the letter was not printed', error);
      this.failed.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
