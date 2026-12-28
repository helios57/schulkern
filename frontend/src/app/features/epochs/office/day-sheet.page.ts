import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { DateDots } from '../../../ui/date-input';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { DaySheetAbsent, GetDaySheetResponse, NotThereMark } from '../../../../gen/schulkern/epochs/v1/daysheet';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { checked, numericDate, value, zurichDateTime } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { DailyTabs } from '../../../core/shell/daily-tabs';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { SheetSwitch } from './sheet-switch';
import { DaySheetApi, SheetQuery } from './day-sheet.api';
import { ModuleChecks } from './module-checks';
import {
  cellTexts,
  classesOf,
  inClass,
  isoOf,
  localDateOf,
  markKey,
  refusalKey,
  weekdayOfIso,
  windowLabel,
} from './day-sheet';

/** How the day sheet was sorted last on this device. */
const SORT = 'sk.daysheet.sort';
function keptSort(): string {
  try {
    return localStorage.getItem(SORT) ?? '';
  } catch {
    return '';
  }
}

const WEEKDAYS: readonly { n: number; key: I18nKey }[] = [
  { n: 1, key: 'epochs.ds.day.1' },
  { n: 2, key: 'epochs.ds.day.2' },
  { n: 3, key: 'epochs.ds.day.3' },
  { n: 4, key: 'epochs.ds.day.4' },
  { n: 5, key: 'epochs.ds.day.5' },
];

/**
 * *Tagblatt* of the office and the teachers (board DaySheet; slice 2E.6, UJ-17.S64, S65, E32, E33): the epoch and the day,
 * per time window the students with the switch *nicht da*, the marks of the day with who set them and when, and the day sheet as an
 * A4 PDF. A teacher reads everything and marks the children of the own site and level, the participants of the own offerings and the coachees; a mark tells nobody.
 */
@Component({
  selector: 'sk-day-sheet-page',
  imports: [DateDots, DailyTabs, Icon, ModuleChecks, PeopleSearch, PrintButton, RouterLink, SheetSwitch],
  templateUrl: './day-sheet.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DaySheetPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DaySheetApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly days = WEEKDAYS;

  protected readonly data = signal<GetDaySheetResponse | undefined>(undefined);
  /** The date that the sheet, the marks and the absences belong to; while another one loads, none of them stands under it. */
  private readonly dataDate = signal('');
  protected readonly current = computed(() => !!this.data() && this.dataDate() === this.date());
  /** The epochs of the school year and the grids, kept while a date is refused. */
  protected readonly epochs = signal<GetDaySheetResponse['epochs']>([]);
  protected readonly grids = signal<GetDaySheetResponse['grids']>([]);
  protected readonly marks = signal<NotThereMark[]>([]);
  protected readonly loaded = signal(false);
  protected readonly search = new ListSearch();
  protected readonly failed = signal(false);
  protected readonly error = signal('');

  /** The epoch picked; empty until the first answer names the epoch that holds today. */
  protected readonly epochId = signal('');
  /** The date as "2026-11-02"; empty for the sheet of a weekday. */
  protected readonly date = signal('');
  protected readonly weekday = signal(0);
  protected readonly gridId = signal('');
  protected readonly windowId = signal('');
  protected readonly className = signal('');
  protected readonly printDate = signal(true);
  /** The children by name, or the modules of the window below each other; this device keeps the choice. */
  protected readonly byModule = signal(keptSort() === 'module');
  protected readonly theDate = computed(() => localDateOf(this.date()));
  private seeded = false;
  /** The list of the absences exists: the feature that keeps them is on. */
  protected readonly hasAbsences = computed(() => this.session.features().includes('absences'));
  protected readonly absent = computed(() => this.data()?.absent ?? []);

  private readonly query = computed<SheetQuery>(() => ({
    epochId: this.epochId(),
    date: localDateOf(this.date()),
    weekday: this.weekday(),
    gridId: this.gridId(),
  }));
  protected readonly windows = computed(() => this.data()?.windows ?? []);
  protected readonly picked = computed(() => {
    const list = this.windows();
    return list.find((w) => w.id === this.windowId()) ?? list.find((w) => !w.fixed) ?? list[0];
  });
  protected readonly classes = computed(() => classesOf(this.data()?.students ?? []));
  /** A class chosen in another grid is no filter here: the choice does not offer it. */
  protected readonly here = computed(() =>
    inClass(this.data()?.students ?? [], this.classes().includes(this.className()) ? this.className() : ''),
  );
  protected readonly students = computed(() => this.search.find(this.here(), (s) => [s.name, s.className]));
  protected readonly markedKeys = computed(() => new Set(this.marks().map((m) => markKey(m.studentId, m.windowId))));
  protected readonly readonly = computed(() => (this.data()?.students ?? []).some((s) => !s.canMark));
  protected readonly first = computed(() => isoOf(this.data()?.epoch?.dates?.firstDay));
  protected readonly last = computed(() => isoOf(this.data()?.epoch?.dates?.lastDay));
  /** The weekday of the sheet: the date's, else the one picked. */
  protected readonly shownWeekday = computed(() => (this.date() ? weekdayOfIso(this.date()) : this.weekday()));
  /** The request of the PDF: with the date and its marks, or the sheet of the weekday. */
  protected readonly pdfQuery = computed<SheetQuery>(() => {
    const q = this.query();
    return this.printDate() && q.date ? { ...q, weekday: 0 } : { ...q, date: undefined, weekday: this.shownWeekday() };
  });
  protected readonly make = (): Promise<ExportFile> => this.api.pdf(this.pdfQuery());

  constructor() {
    effect(() => {
      const q = this.query();
      this.api.changes();
      untracked(() => void this.load(q));
    });
  }

  /** Counts the loads: only the answer of the last one is shown, so never the sheet or the marks of another day. */
  private loads = 0;

  protected absentLine(a: DaySheetAbsent): string {
    const part = a.morning && a.afternoon ? 'epochs.ds.abs.day' : a.morning ? 'epochs.ds.abs.am' : 'epochs.ds.abs.pm';
    return `${a.className} · ${this.i18n.t(part)}`;
  }

  private async load(q: SheetQuery): Promise<void> {
    const mine = ++this.loads;
    const day = this.date();
    // Another day may be chosen already, although its load has not begun.
    const left = () => mine !== this.loads || day !== this.date();
    try {
      const d = await this.api.sheet(q);
      if (left()) return;
      this.data.set(d);
      this.dataDate.set(isoOf(q.date));
      this.epochs.set(d.epochs);
      this.grids.set(d.grids);
      this.error.set('');
      this.failed.set(false);
      if (!this.windows().some((w) => w.id === this.windowId())) this.windowId.set('');
      if (!q.epochId && d.epoch) this.epochId.set(d.epoch.id);
      if (!q.date && this.weekday() === 0 && d.weekday) this.weekday.set(d.weekday);
      if (!this.seeded && d.epoch) this.seed(d);
      if (day !== this.date()) return;
      // What was answered before the marks are asked for stands in them.
      const answered = [...this.unsaved()].filter(([, s]) => s.answered);
      const marks = q.date ? await this.api.marks(q.date) : [];
      if (left()) return;
      this.marks.set(marks);
      this.marksOf.set(day);
      this.unsaved.update(
        (all) => new Map([...all].filter(([k, s]) => !answered.some(([a, b]) => a === k && b === s))),
      );
    } catch (e) {
      if (left()) return;
      this.data.set(undefined);
      this.marks.set([]);
      if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION)
        this.error.set(this.i18n.t(refusalKey(e.message)));
      else this.failed.set(true);
    } finally {
      this.loaded.set(true);
    }
  }

  /** The first time: today's date when it lies inside the epoch shown and is a school day. */
  private seed(d: GetDaySheetResponse): void {
    this.seeded = true;
    const today = isoOf(this.session.me()?.today);
    if (
      today &&
      today >= isoOf(d.epoch?.dates?.firstDay) &&
      today <= isoOf(d.epoch?.dates?.lastDay) &&
      weekdayOfIso(today) <= 5
    )
      this.date.set(today);
  }

  protected sortBy(module: boolean): void {
    this.byModule.set(module);
    try {
      localStorage.setItem(SORT, module ? 'module' : 'name');
    } catch {
      // A browser that keeps nothing begins by name again.
    }
  }

  protected pickEpoch(id: string): void {
    this.epochId.set(id);
    this.error.set('');
    this.notSaved.set('');
  }

  protected pickDate(iso: string): void {
    this.date.set(iso);
    this.error.set('');
    this.notSaved.set('');
  }

  protected epochName(n: number): string {
    return this.i18n.t('epochs.name', { n });
  }

  protected title(w: { fixed: boolean; label: string; position: number; startsAt: string; endsAt: string }): string {
    return `${windowLabel(w as Parameters<typeof windowLabel>[0])} ${w.startsAt}–${w.endsAt}`;
  }

  protected cells(student: Parameters<typeof cellTexts>[0]): string[] {
    return cellTexts(student, this.picked()?.id ?? '');
  }

  protected colourOf(student: Parameters<typeof cellTexts>[0]): number | null {
    const c = student.cells.find((x) => x.windowId === this.picked()?.id);
    return c && c.colour > 0 ? c.colour : null;
  }

  protected isMarked(studentId: string): boolean {
    const key = markKey(studentId, this.picked()?.id ?? '');
    return this.unsaved().get(`${this.date()} ${key}`)?.on ?? this.markedKeys().has(key);
  }

  /** The switches whose save is not answered, by day, child and window: each window shows its own, also when she goes on before the answer. */
  private readonly unsaved = signal<ReadonlyMap<string, { readonly on: boolean; answered: boolean }>>(new Map());
  /** Why a mark was not saved: it stays through the loads after it, until the next click or another day. */
  protected readonly notSaved = signal('');
  /** The day the marks belong to: those of the day before are never shown for the one that is on its way. */
  private readonly marksOf = signal('');
  protected readonly marksKnown = computed(() => this.marksOf() === this.date());

  protected windowOf(m: NotThereMark): string {
    return `W${m.number}`;
  }

  protected whenOf(m: NotThereMark): string {
    return zurichDateTime(m.markedAt);
  }

  protected dateText(): string {
    const d = localDateOf(this.date());
    return d ? numericDate(d) : '';
  }

  protected count(): string {
    return this.i18n.t('epochs.ds.count', { n: this.marks().length });
  }

  protected markLine(m: NotThereMark): string {
    return this.i18n.t('epochs.ds.mark.line', {
      name: m.studentName,
      window: this.windowOf(m),
      by: m.markedByName,
      when: this.whenOf(m),
    });
  }

  /** The switches are saved one after the other: whoever goes down the list quickly loses none. */
  private turn: Promise<void> = Promise.resolve();

  /** The switch *nicht da* of a student in the window shown. */
  protected toggle(studentId: string, on: boolean): Promise<void> {
    const day = this.date();
    const date = localDateOf(day);
    const window = this.picked();
    if (!date || !window || window.fixed) return Promise.resolve();
    this.notSaved.set('');
    const key = `${this.date()} ${markKey(studentId, window.id)}`;
    const mine = { on, answered: false };
    this.unsaved.update((all) => new Map(all).set(key, mine));
    this.turn = this.turn.then(async () => {
      try {
        await (on ? this.api.mark(studentId, date, window.id) : this.api.unmark(studentId, date, window.id));
      } catch (e) {
        // Another day may be on the page by now: the refusal says which one it is about.
        const why = this.i18n.t(refusalKey(e instanceof GrpcError && e.message ? e.message : 'failed'));
        this.notSaved.set(day === this.date() ? why : `${numericDate(date)}: ${why}`);
        this.unsaved.update((all) => new Map([...all].filter(([, s]) => s !== mine)));
      }
      mine.answered = true;
      await this.load(this.query());
    });
    return this.turn;
  }
}
