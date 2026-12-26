import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Absence, ListAbsencesResponse } from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { longDate } from '../../core/format/local-date';
import { Leave, LeaveQuestion } from '../../core/leave';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, parseDate, value, zurichDateTime } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { injectLive } from '../../core/rpc/connects';
import { SessionStore } from '../../core/rpc/session.store';
import { SaveNote } from '../../core/settings/save-note';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AbsenceChange } from './absence-change';
import { categoryText, dayNumber, dayOfIso, first, halfText, isoOfDay, nextSchoolday, spanText } from './absence-text';
import { AbsencesApi } from './absences.api';

/**
 * The absences of a day (board Absences; slice 6C.2, UJ-03.E15, UJ-17.E35): every teacher reads who is reported absent, why and with which
 * note; the office also changes and withdraws. It follows live, and reading tells nobody.
 */
@Component({
  selector: 'sk-absence-day',
  imports: [
    AbsenceChange,
    Button,
    Chip,
    DailyTabs,
    DateDots,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    PeopleSearch,
    RouterLink,
    SaveNote,
  ],
  providers: [Leave],
  templateUrl: './day.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AbsenceDayPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AbsencesApi);
  private readonly session = inject(SessionStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly today = computed(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });
  protected readonly office = computed(() => officeView(this.session.view()));
  private readonly router = inject(Router);
  private readonly address = toSignal(inject(ActivatedRoute).queryParamMap, { requireSync: true });
  /** The day shown, the one of the address (`?day=2026-11-02`), which follows it; undefined for today, also when midnight passes. */
  private readonly picked = linkedSignal(() => dayOfIso(this.address().get('day') ?? ''));
  protected readonly day = computed(() => this.picked() ?? this.today());
  private readonly dayId = computed(() => dayNumber(this.day()));
  /** The day as typed, until another one is shown. */
  protected readonly typed = linkedSignal<number, string | null>({ source: this.dayId, computation: () => null });
  protected readonly wrongDay = computed(() => this.typed() !== null && !parseDate(this.typed()!));
  protected readonly classId = signal('');
  /** The last answer, and which day and class it is about. */
  private readonly answer = signal<{ of: string; list: ListAbsencesResponse } | undefined>(undefined);
  private readonly shown = computed(() => `${this.dayId()} ${this.classId()}`);
  /** The absences of the day and class shown; undefined while they load, so no child stands under a day that is not hers. */
  protected readonly list = computed(() => (this.answer()?.of === this.shown() ? this.answer()!.list : undefined));
  protected readonly classes = computed(() => this.answer()?.list.classes ?? []);
  private readonly found = computed(() =>
    this.search.find(this.list()?.absences ?? [], (a) => [a.studentName, a.className]),
  );
  /** Who is absent, each child once, also with two reports of the day; with a search whom it finds. */
  protected readonly children = computed(() => new Set(this.found().map((a) => a.studentId)).size);
  protected readonly of = computed(() => new Set(this.list()?.absences.map((a) => a.studentId)).size);
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);
  /** The absence whose change is open, and its place in the list: it stays there also when the family withdraws it meanwhile. */
  protected readonly changing = linkedSignal<number, { absence: Absence; at: number } | undefined>({
    source: this.dayId,
    computation: () => undefined,
  });
  protected readonly saved = signal('');

  protected readonly dayText = computed(() => longDate(this.day(), this.i18n.locale()));
  protected readonly dayField = computed(() => this.typed() ?? numericDate(this.day()));
  protected readonly isToday = computed(() => dayNumber(this.day()) === dayNumber(this.today()));

  protected readonly rows = computed(() => {
    const list = this.found();
    const open = this.changing();
    if (!open || list.some((a) => a.id === open.absence.id)) return list;
    return [...list.slice(0, open.at), open.absence, ...list.slice(open.at)];
  });
  protected readonly gone = computed(() => {
    const open = this.changing();
    const list = this.list();
    return !!open && !!list && !list.absences.some((a) => a.id === open.absence.id);
  });
  private latest = 0;

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    effect(() => {
      this.api.changes();
      this.shown();
      untracked(() => void this.load());
    });
  }

  /** Reads the day; a failed call throws. An answer that a later call has overtaken shows nothing. */
  private async read(): Promise<ListAbsencesResponse> {
    const call = ++this.latest;
    const of = this.shown();
    const list = await this.api.list(this.day(), this.classId());
    if (call === this.latest) {
      this.answer.set({ of, list });
      this.failed.set(false);
      // A class of another school year is none to choose here.
      if (!list.classes.some((c) => c.id === this.classId())) this.classId.set('');
    }
    return list;
  }

  protected async load(): Promise<void> {
    const call = this.latest + 1;
    try {
      await this.read();
    } catch (error) {
      console.warn('the absences did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** For *Neuen Stand laden* in an open change. */
  protected readonly fresh = async (id: string): Promise<Absence | undefined> => {
    return (await this.read()).absences.find((a) => a.id === id);
  };

  /** Goes on once nothing typed in an open change is lost by it. */
  private async leaving(go: () => void): Promise<boolean> {
    const free = await this.leave.mayLeave();
    if (free) go();
    return free;
  }

  protected show(day: LocalDate | undefined): Promise<boolean> {
    return this.leaving(() => this.open(day));
  }

  private open(day: LocalDate | undefined): void {
    const other = day && dayNumber(day) !== dayNumber(this.today()) ? day : undefined;
    this.saved.set('');
    this.picked.set(other);
    void this.router.navigate([], { queryParams: other ? { day: isoOfDay(other) } : {}, replaceUrl: true });
  }

  /** Another class: an open change stays while its child is among those shown. */
  protected async pickClass(field: HTMLSelectElement): Promise<void> {
    const id = field.value;
    const pick = () => {
      this.saved.set('');
      this.classId.set(id);
    };
    const open = this.changing()?.absence;
    const name = this.classes().find((c) => c.id === id)?.name;
    if (!open || id === '' || open.className === name) return pick();
    const left = await this.leaving(() => {
      this.changing.set(undefined);
      pick();
    });
    if (!left) field.value = this.classId();
  }

  protected async type(text: string): Promise<void> {
    const day = parseDate(text);
    this.typed.set(text);
    // Another day takes what was typed off the field: it comes back as typed, but for a day that was not opened.
    if (day && dayNumber(day) !== this.dayId()) this.typed.set((await this.show(day)) ? text : null);
  }

  protected step(by: -1 | 1): void {
    void this.show(nextSchoolday(this.day(), by));
  }

  protected when(a: Absence): string {
    const half = halfText(this.i18n, a.half);
    return dayNumber(a.firstDay!) === dayNumber(a.lastDay!) ? half : `${half} · ${spanText(this.i18n, a)}`;
  }

  protected why(a: Absence): string {
    return this.i18n.t('absences.away', { why: categoryText(this.i18n, a.category) });
  }

  protected by(a: Absence): string {
    return this.i18n.t('absences.reportedBy', { name: a.reportedBy, when: zurichDateTime(a.reportedAt) });
  }

  protected change(a: Absence, at: number): void {
    this.saved.set('');
    this.changing.set({ absence: a, at });
  }

  protected close(): void {
    const id = this.changing()?.absence.id;
    this.changing.set(undefined);
    afterNextRender(() => first(this.host, [`[data-change="${id}"]`, 'h1'])?.focus(), {
      injector: this.injector,
    });
  }

  protected done(said: string): void {
    this.close();
    this.saved.set(said);
    void this.load();
  }
}
