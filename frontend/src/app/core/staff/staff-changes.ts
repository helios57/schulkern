import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  DayPart,
  SaveStaffDayRequest,
  StaffAbsence,
  StaffPlaces,
  StaffWeek,
} from '../../../gen/schulkern/core/v1/staff_plan';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';
import { Leave } from '../leave';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { EditState } from '../settings/edit-state';
import { StaffApi } from './staff.api';
import { PART_KEYS, absenceText, addDays, before, mondayOf, onDay, partsOf, placeText } from './week';

const NO_PLACES: StaffPlaces = { sites: [], levels: [], hasMidday: false };
const WHOLE_DAY = [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON];

interface AwayDraft {
  /** Empty for a new absence. */
  id: string;
  version: bigint;
  first: string;
  last: string;
  /** 0 for the whole day, else the one part. */
  part: number;
  /** The parts of an absence that is neither a whole day nor one part; kept while nobody picks another length. */
  parts: readonly DayPart[];
}

interface DayDraft {
  day: string;
  part: DayPart;
  /** A site, '-' for not there, '=' as planned, '' for the school without sites. */
  site: string;
  level: string;
}

/**
 * The days of one person (board StaffPlan; UJ-09.S81): her week with the parts and places, the days on which she is away and those that differ
 * from her week, and the two forms for them. Without a personId it is the reader's own week. No form has a field for a reason.
 */
@Component({
  selector: 'sk-staff-changes',
  imports: [Button, DateDots, Field, Icon, Input],
  templateUrl: './staff-changes.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffChanges {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StaffApi);
  private readonly session = inject(SessionStore);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly days = WEEKDAYS;
  protected readonly numericDate = numericDate;
  protected readonly PART_KEYS = PART_KEYS;

  /** The person, empty for the reader. */
  readonly personId = input('');
  readonly name = input('');

  /** The week that was chosen; the page shows it when its answer is there. */
  private readonly asked = signal<LocalDate | undefined>(undefined);
  /** An answer with the person and the Monday it is about, so nobody reads as free in a week that is still on its way. */
  private readonly answer = signal<
    { id: string; monday: LocalDate; week: StaffWeek | undefined; places: StaffPlaces } | undefined
  >(undefined);
  protected readonly shown = computed(() => (this.answer()?.id === this.personId() ? this.answer() : undefined));
  protected readonly monday = computed(() => this.shown()?.monday ?? this.asked());
  protected readonly week = computed(() => this.shown()?.week);
  protected readonly places = computed(() => this.shown()?.places ?? NO_PLACES);
  protected readonly failed = signal(false);
  protected readonly parts = computed(() => partsOf(this.places()));
  protected readonly away = new EditState<AwayDraft>();
  protected readonly day = new EditState<DayDraft>();
  protected readonly removing = signal('');
  protected readonly removeFailed = signal(false);
  private readonly today = computed(() => this.session.me()?.today);

  protected readonly rows = computed(() => {
    const shown = this.shown();
    if (!shown) return [];
    const { monday, week, places } = shown;
    return this.days.map((d) => {
      const all = onDay(week, monday, d - 1);
      const lines = new Map<string, string[]>();
      for (const p of all) {
        const where = p.away
          ? this.i18n.t('staff.away')
          : p.there
            ? placeText(this.i18n, places, p.siteId, p.levelId)
            : this.i18n.t('staff.notThere');
        lines.set(where, [...(lines.get(where) ?? []), this.i18n.t(PART_KEYS[p.part]!)]);
      }
      return {
        day: d,
        differs: all.some((p) => p.differs),
        lines: [...lines].map(([where, parts]) => ({ where, parts: parts.join(', ') })),
      };
    });
  });
  protected readonly absences = computed(() => {
    const today = this.today();
    return (this.week()?.absences ?? [])
      .filter((a) => today && !before(a.lastDay!, today))
      .map((a) => ({ a, text: absenceText(this.i18n, a, this.places()) }));
  });

  protected readonly awayError = computed(() => {
    const [d, today] = [this.away.draft(), this.today()];
    if (!d || !today || !this.away.tried()) return '';
    const [first, last] = [parseDate(d.first), parseDate(d.last)];
    if (!first || !last) return this.i18n.t('staff.error.date');
    return before(last, first) || before(last, today) ? this.i18n.t('staff.error.days') : '';
  });
  protected readonly dayError = computed(() => {
    const [d, today] = [this.day.draft(), this.today()];
    if (!d || !today || !this.day.tried()) return '';
    const day = parseDate(d.day);
    if (!day) return this.i18n.t('staff.error.date');
    const weekday = new Date(Date.UTC(day.year, day.month - 1, day.day)).getUTCDay();
    return before(day, today) || weekday === 0 || weekday === 6 ? this.i18n.t('staff.error.day') : '';
  });
  protected readonly awayNote = computed(() => {
    if (this.away.stale.is()) return this.i18n.t('staff.stale.absence');
    return this.away.refusal() ? this.i18n.t('staff.error.save') : '';
  });

  constructor() {
    const ends = inject(DestroyRef);
    for (const form of [this.away, this.day]) ends.onDestroy(this.leave.watch(form));
    effect(() => {
      const today = this.today();
      if (today && !untracked(this.asked)) this.asked.set(mondayOf(today));
    });
    effect(() => {
      this.api.changes();
      const [monday, id] = [this.asked(), this.personId()];
      if (monday) void untracked(() => this.load(monday, id));
    });
  }

  private latest = 0;
  private async load(monday: LocalDate, id: string): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = id ? await this.api.plans(monday) : await this.api.mine(monday);
      if (call !== this.latest) return;
      const week = 'weeks' in answer ? answer.weeks.find((w) => w.person?.id === id) : answer.week;
      this.answer.set({ id, monday, week, places: answer.places ?? NO_PLACES });
      this.failed.set(false);
    } catch (error) {
      console.warn('the week did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected step(weeks: number): void {
    const monday = this.asked();
    if (monday) this.asked.set(addDays(monday, 7 * weeks));
  }

  protected weekday(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  /** The day the forms begin with: today, or the Monday of a later week on the page. */
  private start(): string {
    const [monday, today] = [this.monday()!, this.today()!];
    return numericDate(before(today, monday) ? monday : today);
  }

  /** *Ändern* at an absence takes the place of an open form; what is typed there is asked for first, the week of the page is not touched. */
  protected async change(a: StaffAbsence): Promise<void> {
    if (!(await this.leave.mayLeave([this.away, this.day]))) return;
    const now = this.week()?.absences.find((x) => x.id === a.id);
    if (now) this.openAway(now);
  }

  protected openAway(a?: StaffAbsence): void {
    this.day.close();
    const whole = !a || this.parts().every((p) => a.parts.includes(p));
    this.away.open({
      id: a?.id ?? '',
      version: a?.version ?? 0n,
      first: a ? numericDate(a.firstDay) : this.start(),
      last: a ? numericDate(a.lastDay) : this.start(),
      part: whole ? 0 : a.parts.length === 1 ? a.parts[0]! : -1,
      parts: whole ? WHOLE_DAY : a.parts,
    });
  }

  protected openDay(): void {
    this.away.close();
    this.day.open({
      day: this.start(),
      part: DayPart.DAY_PART_MORNING,
      site: this.places().sites[0]?.id ?? '',
      level: '',
    });
  }

  protected length(part: number): void {
    this.away.set({ part, parts: part === 0 ? WHOLE_DAY : [part] });
  }

  protected async saveAway(): Promise<void> {
    this.away.tried.set(true);
    if (this.awayError()) return;
    const done = await this.away.run((d, keyOf) => {
      const absence = {
        absenceId: d.id,
        expectedVersion: d.version,
        personId: this.personId(),
        firstDay: parseDate(d.first)!,
        lastDay: parseDate(d.last)!,
        parts: [...d.parts],
      };
      return this.api.saveAbsence({ idempotencyKey: keyOf(absence), ...absence });
    });
    if (done) this.away.close();
  }

  /** What applies to the absence now, or nothing when somebody else removed it. */
  protected reloadAway(): Promise<void> {
    const id = this.away.draft()?.id;
    return this.away.stale.reload(async () => {
      await this.load(this.asked()!, this.personId());
      const a = this.week()?.absences.find((x) => x.id === id);
      if (a) this.openAway(a);
      else this.away.close();
    });
  }

  protected async saveDay(): Promise<void> {
    this.day.tried.set(true);
    if (this.dayError()) return;
    const done = await this.day.run((d, keyOf) => {
      const what: SaveStaffDayRequest['what'] =
        d.site === '='
          ? { $case: 'asPlanned', asPlanned: true }
          : d.site === '-'
            ? { $case: 'nowhere', nowhere: true }
            : { $case: 'place', place: { siteId: d.site, levelId: d.level } };
      const day = { personId: this.personId(), day: parseDate(d.day), part: d.part, what };
      return this.api.saveDay({ idempotencyKey: keyOf(day), ...day });
    });
    if (done) this.day.close();
  }

  protected async remove(id: string, version: bigint): Promise<void> {
    if (this.removing()) return;
    this.removing.set(id);
    this.removeFailed.set(false);
    try {
      await this.api.removeAbsence(crypto.randomUUID(), id, version);
      if (this.away.draft()?.id === id) this.away.close();
    } catch (error) {
      console.warn('the absence was not removed', error);
      this.removeFailed.set(true);
    } finally {
      this.removing.set('');
    }
  }
}
