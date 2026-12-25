import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { DayPart, ListStaffPlansResponse } from '../../../gen/schulkern/core/v1/staff_plan';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { EditState } from '../settings/edit-state';
import { StaffApi } from './staff.api';
import { StaffChanges } from './staff-changes';
import {
  PART_KEYS,
  WeekDraft,
  before,
  draftOf,
  mondayOf,
  partsOf,
  placeId,
  placeText,
  planOn,
  replaced,
  slotId,
  slotsOf,
} from './week';

/** The form: the week and its first day as typed. */
interface PlanDraft extends WeekDraft {
  from: string;
  /** Another site or level can be chosen at each part. */
  detailed: boolean;
}

/**
 * The plan of one person for the office (board StaffPlan; UJ-09.S80, E89): from a day on, a site and a level for the week, a tap per part, the
 * week of a colleague taken over; below it her days that differ and her absences. A save from an older form is refused and keeps what was typed.
 */
@Component({
  selector: 'sk-staff-person-page',
  imports: [Button, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink, StaffChanges],
  providers: [Leave],
  templateUrl: './staff-person.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffPersonPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StaffApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly leave = inject(Leave);
  private readonly params = toSignal(inject(ActivatedRoute).paramMap);
  protected readonly value = value;
  protected readonly days = WEEKDAYS;
  protected readonly PART_KEYS = PART_KEYS;
  protected readonly slotId = slotId;

  protected readonly id = computed(() => this.params()?.get('id') ?? '');
  protected readonly today = computed(() => this.session.me()?.today);
  protected readonly answer = signal<ListStaffPlansResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<PlanDraft>();
  /** What the form was opened with. */
  private version = 0n;

  protected readonly places = computed(() => this.answer()?.places ?? { sites: [], levels: [], hasMidday: false });
  protected readonly parts = computed(() => partsOf(this.places()));
  protected readonly week = computed(() => this.answer()?.weeks.find((w) => w.person?.id === this.id()));
  protected readonly person = computed(
    () =>
      this.week()?.person ??
      [...(this.answer()?.withoutPlan ?? []), ...(this.answer()?.ended ?? [])].find((p) => p.id === this.id()),
  );
  protected readonly name = computed(() => {
    const p = this.person();
    return p ? `${p.firstName} ${p.lastName}` : '';
  });
  protected readonly colleagues = computed(() =>
    (this.answer()?.weeks ?? [])
      .filter((w) => w.person!.id !== this.id() && w.plans.some((p) => p.slots.length))
      .map((w) => ({ id: w.person!.id, name: `${w.person!.firstName} ${w.person!.lastName}` })),
  );
  /** Every place somebody can be, for a part that differs from the week. */
  protected readonly choices = computed(() => {
    const places = this.places();
    const sites = places.sites.length ? places.sites.map((s) => s.id) : [''];
    return sites.flatMap((site) =>
      ['', ...places.levels.map((l) => l.id)].map((level) => ({
        id: placeId(site, level),
        text: placeText(this.i18n, places, site, level),
      })),
    );
  });
  protected readonly wrongFrom = computed(() => {
    const [d, today] = [this.form.draft(), this.today()];
    if (!d || !today || !this.form.tried()) return '';
    const from = parseDate(d.from);
    const end = this.person()?.lastDay;
    if (!from || before(from, today)) return this.i18n.t('staff.error.from');
    return end && before(end, from) ? this.i18n.t('staff.error.lastDay', { date: numericDate(end) }) : '';
  });
  /** The plans that begin later and go with this save. */
  protected readonly gone = computed(() => {
    const from = parseDate(this.form.draft()?.from ?? '');
    return from ? replaced(this.week(), from).join(', ') : '';
  });
  protected readonly note = computed(() => {
    if (this.form.stale.is()) return this.i18n.t('staff.stale');
    return this.form.refusal() ? this.i18n.t('staff.error.save') : '';
  });

  /** Asks before something typed is lost. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.form));
    effect(() => {
      this.api.changes();
      const [id, today] = [this.id(), this.today()];
      if (id && today) void untracked(() => this.load(today));
    });
  }

  private latest = 0;
  private async load(today: LocalDate): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.plans(mondayOf(today));
      if (call !== this.latest) return;
      this.answer.set(answer);
      this.failed.set(false);
      if (!this.form.draft()) this.open();
    } catch (error) {
      console.warn('the plan did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  /** Puts what applies into the form. */
  private open(): void {
    const [person, today] = [this.person(), this.today()];
    if (!person || !today) return;
    this.version = person.version;
    const plan = planOn(this.week(), today) ?? this.week()?.plans[0];
    const from = plan?.from && before(today, plan.from) ? plan.from : today;
    this.form.open(this.draft(numericDate(from), draftOf(plan, person.siteId || (this.places().sites[0]?.id ?? ''))));
  }

  private draft(from: string, week: WeekDraft): PlanDraft {
    return { ...week, from, detailed: Object.keys(week.other).length > 0 };
  }

  /** Takes over the week of a colleague as a start: a copy, which later changes of hers do not touch. */
  protected copy(id: string): void {
    const [d, from] = [this.form.draft(), this.answer()?.weeks.find((w) => w.person?.id === id)];
    if (!d || !from) return;
    const day = parseDate(d.from) ?? this.today()!;
    this.form.set(this.draft(d.from, draftOf(planOn(from, day) ?? from.plans[0], d.siteId)));
  }

  protected toggle(slot: string): void {
    const d = this.form.draft();
    if (!d) return;
    if (!d.on.includes(slot)) this.form.set({ on: [...d.on, slot] });
    else {
      const other = { ...d.other };
      delete other[slot];
      this.form.set({ on: d.on.filter((s) => s !== slot), other });
    }
  }

  protected place(d: PlanDraft, slot: string): string {
    return d.other[slot] ?? placeId(d.siteId, d.levelId);
  }

  protected setPlace(slot: string, place: string): void {
    const d = this.form.draft();
    if (d) this.form.set({ other: { ...d.other, [slot]: place } });
  }

  protected weekday(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  protected slotLabel(day: number, part: DayPart): string {
    return `${this.weekday(day)} ${this.i18n.t(PART_KEYS[part]!)}`;
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    if (this.wrongFrom()) return;
    const done = await this.form.run((d, keyOf) => {
      const plan = {
        personId: this.id(),
        expectedVersion: this.version,
        from: parseDate(d.from)!,
        slots: slotsOf(d),
      };
      return this.api.savePlan({ idempotencyKey: keyOf(plan), ...plan });
    });
    if (!done) return;
    this.form.close();
    // The guard asks for an absence or a day that is typed below; whoever stays has the saved plan in the form again.
    if (!(await this.router.navigateByUrl('/people/staff-plan'))) await this.load(this.today()!);
  }

  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => {
      this.answer.set(await this.api.plans(mondayOf(this.today()!)));
      this.open();
    });
  }
}
