import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { DateDots } from '../../ui/date-input';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { MyChild } from '../../../gen/schulkern/core/v1/family';
import {
  GetScheduleResponse,
  SchedulePreview,
  ScheduleProblem,
  ScheduleRequest,
  ScheduleRequestState,
} from '../../../gen/schulkern/schedules/v1/schedules';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { zurichTime } from '../../core/format/zurich-time';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, value, zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon, IconName } from '../../ui/icon';
import { HalfPick } from './half-pick';
import { HalfWeek } from './half-week';
import {
  HALF_DAYS,
  NONE,
  addedMiddays,
  changeText,
  count,
  countText,
  dayOf,
  isoDay,
  laterText,
  lostMiddays,
  nextMonday,
  onlyMidday,
  switchedTo,
  UNTOUCHED,
  warningText,
  weekOn,
  weekText,
  withSwitches,
} from './half-days';
import { SchedulesApi } from './schedules.api';

/** The longest reason of a request. */
const MAX_REASON = 500;

const EFFECT_ICONS: Readonly<Record<string, IconName>> = { modules: 'overview', meals: 'meal' };

/**
 * *Stundenplan* of a child in half-days (boards Schedule, SchedulePhone; slice 5B.1; UJ-02.S1, S30, S36, S37, E1, E30): the week of
 * today, *Halbtage ändern* with the ten switches, the first day and the reason, *Was sich dadurch ändert* before it is sent, the
 * rules of the school as warnings that stop nothing, and the state of the request. Live.
 */
@Component({
  selector: 'sk-schedule-page',
  imports: [DateDots, Button, Chip, Field, HalfPick, HalfWeek, Icon, Input, RouterLink, BackLink],
  templateUrl: './schedule.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchedulePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchedulesApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly dateTime = zurichDateTime;
  protected readonly state = ScheduleRequestState;
  protected readonly maxReason = MAX_REASON;

  protected readonly children = signal<readonly MyChild[]>([]);
  /** The child on the page; a student has only herself (""). */
  protected readonly studentId = signal(inject(ActivatedRoute).snapshot.queryParamMap.get('student') ?? '');
  protected readonly data = signal<GetScheduleResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** The guardian has no child whose timetable she may read. */
  protected readonly none = signal(false);
  /** The children of whom the school tells by phone when and where they are (REQ-CUST-SAFE-012). */
  protected readonly byPhone = signal<readonly MyChild[]>([]);
  /** Her rights changed while the form was open: it is gone, and nothing was saved (UJ-10.S3). */
  protected readonly gone = signal(false);

  /** The form: open, the wished week, the first day as its field holds it, the reason. */
  protected readonly editing = signal(false);
  /** The week without the change on the first day, and what she switched on it: a day she only passes while she types changes nothing. */
  private readonly base = signal(NONE);
  private readonly switched = signal(UNTOUCHED);
  protected readonly week = computed(() => withSwitches(this.base(), this.switched()));
  protected readonly from = signal('');
  protected readonly reason = signal('');
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  /**
   * The preview of what is chosen is on its way: *Gesuch einreichen* waits for it. So nobody sends what she has not seen, and the lines that come do
   * not push the button away under a click.
   */
  protected readonly waiting = signal(false);
  protected readonly sendFailed = signal(false);
  protected readonly preview = signal<SchedulePreview | undefined>(undefined);
  private key = '';
  /** The request that was approved before the withdrawal arrived: the page says who and when. */
  protected readonly late = signal('');
  protected readonly withdrawFailed = signal(false);

  protected readonly meta = computed(() => {
    const d = this.data();
    if (!d) return '';
    const parts = [d.name, d.className].filter(Boolean).join(', ');
    return d.yearName ? `${parts} · ${this.i18n.t('schedules.year', { year: d.yearName })}` : parts;
  });
  protected readonly currentCount = computed(() => countText(this.i18n, count(this.data()?.current?.halfDays ?? '')));
  protected readonly weekText = weekText;
  protected readonly hasMidday = computed(() => !!this.data()?.hasMidday);
  /** The weekdays whose added midday goes with the last half-day of the day. */
  protected readonly lost = computed(() =>
    this.hasMidday()
      ? lostMiddays(this.base(), this.week())
          .map((day) => this.i18n.t(day))
          .join(', ')
      : '',
  );
  /** Since when the week holds, or until when, with the approved one after it. */
  protected readonly since = computed(() => {
    const d = this.data();
    const now = d?.current;
    if (!d || !now) return '';
    if (d.upcoming.length > 0) return this.i18n.t('schedules.until', { date: numericDate(now.through) });
    if (now.unset) return this.i18n.t('schedules.unset', { name: d.firstName });
    return this.i18n.t('schedules.since', { date: numericDate(now.from) });
  });
  /** The open requests of both guardians, else the one decided last. */
  protected readonly requests = computed(() => {
    const all = this.data()?.requests ?? [];
    const open = all.filter((r) => r.state === ScheduleRequestState.SCHEDULE_REQUEST_STATE_SUBMITTED);
    return open.length > 0 ? open : all.slice(0, 1);
  });
  protected readonly askLabel = computed(() =>
    this.i18n.t(this.data()?.requests.length ? 'schedules.askAgain' : 'schedules.ask'),
  );

  protected readonly pickCount = computed(() => this.i18n.t('schedules.of', { n: count(this.week()) }));
  protected readonly warnings = computed(() => this.preview()?.warnings.map((w) => warningText(this.i18n, w)) ?? []);
  protected readonly changed = computed(() => {
    const p = this.preview();
    return !p?.before || p.before !== p.after || p.beforeMiddays !== p.afterMiddays;
  });
  /** What the change does, first the half-days, then a line of each feature that is on. */
  protected readonly lines = computed(() => {
    const p = this.preview();
    if (!p?.before) return [];
    return [
      {
        kind: 'halfDays',
        icon: 'calendar' as IconName,
        title: this.i18n.t('schedules.preview.halfDays', { before: count(p.before), after: count(p.after) }),
        text: laterText(
          this.i18n,
          changeText(
            this.i18n,
            weekText(p.before, p.beforeMiddays),
            weekText(p.after, p.afterMiddays),
            this.hasMidday(),
          ),
          dayOf(this.from()),
          p.changesFrom,
        ),
      },
      ...p.effects.map((e) => ({ kind: e.kind, icon: EFFECT_ICONS[e.kind] ?? 'info', title: e.title, text: e.text })),
    ];
  });
  /** The day does not work at all: after or before the enrollment, or in the past. */
  protected readonly dateError = computed(() => {
    const p = this.preview();
    const name = this.data()?.firstName ?? '';
    const day = dayOf(this.from());
    if (!day) return this.tried() ? this.i18n.t('schedules.date.missing') : undefined;
    if (p?.problem === ScheduleProblem.SCHEDULE_PROBLEM_PAST) return this.i18n.t('schedules.date.past');
    if (p?.problem !== ScheduleProblem.SCHEDULE_PROBLEM_NOT_ENROLLED) return undefined;
    return isoDay(day) < isoDay(p.enrolledFrom)
      ? this.i18n.t('schedules.date.before', { name, date: numericDate(p.enrolledFrom) })
      : this.i18n.t('schedules.date.after', { name, date: numericDate(p.enrolledThrough) });
  });
  protected readonly afterEnd = computed(() => {
    const p = this.preview();
    return p?.problem === ScheduleProblem.SCHEDULE_PROBLEM_NOT_ENROLLED && this.from() > isoDay(p.enrolledThrough);
  });
  protected readonly dateHelp = computed(() => {
    if (this.dateError()) return this.afterEnd() ? this.i18n.t('schedules.date.office') : undefined;
    const end = this.data()?.enrolledThrough;
    return end ? this.i18n.t('schedules.date.help', { date: numericDate(end) }) : undefined;
  });
  protected readonly reasonError = computed(() =>
    this.tried() && !this.reason().trim() ? this.i18n.t('schedules.reason.missing') : undefined,
  );
  protected readonly pickError = computed(() => {
    if (!this.tried()) return '';
    if (count(this.week()) === 0) return this.i18n.t('schedules.pick.none');
    return this.changed() ? '' : this.i18n.t('schedules.pick.same');
  });

  constructor() {
    // A guardian starts with her first child; a student has her own timetable.
    let round = 0;
    effect(() => {
      this.api.changes();
      if (this.session.view() !== Role.ROLE_GUARDIAN) return;
      const call = ++round;
      untracked(() => this.api.children()).then(
        (list) => {
          if (call !== round) return;
          this.byPhone.set(list.filter((c) => c.askSchool));
          const rights = list.find((c) => c.studentId === this.studentId())?.rights;
          if (this.editing() && !(rights?.custody && !rights.infoOnly)) {
            this.editing.set(false);
            this.gone.set(true);
          }
          // A link for bills or pickup alone shows no timetable (PROFILES §3).
          const mine = list.filter((c) => c.seesTimetable);
          this.children.set(mine);
          this.none.set(mine.length === 0);
          if (mine.some((c) => c.studentId === this.studentId())) return;
          // The address named a child that is not hers to see, or no longer is: what its timetable answered is no message of this page.
          this.studentId.set(mine[0]?.studentId ?? '');
          this.data.set(undefined);
          this.failed.set(false);
        },
        (error: unknown) => {
          console.warn('the children did not load', error);
          if (call === round) this.failed.set(true);
        },
      );
    });
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.studentId();
      const call = ++latest;
      if (!id && this.session.view() === Role.ROLE_GUARDIAN) return;
      untracked(() =>
        this.api.schedule(id).then(
          (d) => {
            if (call !== latest || id !== this.studentId()) return;
            this.data.set(d);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the timetable did not load', error);
            if (call !== latest || id !== this.studentId()) return;
            this.data.set(undefined);
            this.failed.set(true);
          },
        ),
      );
    });
    // The switches show the week that holds on the first day, with what she changed: another day, or a timetable approved meanwhile
    // (live), may have another week.
    effect(() => {
      const [open, d, day] = [this.editing(), this.data(), this.from()];
      const next = open && d ? weekOn(d, day) : undefined;
      if (next) this.base.set(next);
    });
    // The preview follows the form, and a change of the rules or of the timetable (live).
    let asked = 0;
    effect(() => {
      this.api.changes();
      const [open, id, week, from] = [this.editing(), this.studentId(), this.week(), dayOf(this.from())];
      const call = ++asked;
      const asks = open && !!from && count(week) > 0;
      this.waiting.set(asks);
      if (!asks) return;
      untracked(() =>
        this.api.preview(id, this.wished(week), from).then(
          (p) => {
            if (call !== asked) return;
            this.preview.set(p);
            this.waiting.set(false);
          },
          (error: unknown) => {
            console.warn('the preview did not load', error);
            if (call !== asked) return;
            // The request can be sent without it: what the preview of another choice said does not hold for this one.
            this.preview.set(undefined);
            this.waiting.set(false);
          },
        ),
      );
    });
  }

  protected choose(id: string): void {
    this.late.set('');
    // The child on the page stays: nothing would load again.
    if (id === this.studentId()) return;
    this.studentId.set(id);
    this.editing.set(false);
    this.data.set(undefined);
    void this.router.navigate([], { queryParams: { student: id }, replaceUrl: true });
  }

  /** Takes back the own open request. One that is decided already stays: the page loads again and says so (UJ-02.E14). */
  protected async withdraw(r: ScheduleRequest): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.withdrawFailed.set(false);
    try {
      await this.api.withdraw(crypto.randomUUID(), r.id);
    } catch (error) {
      console.warn('the request was not withdrawn', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) this.late.set(r.id);
      else this.withdrawFailed.set(true);
    }
    try {
      this.data.set(await this.api.schedule(this.studentId()));
    } catch (error) {
      console.warn('the timetable did not load', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
  protected lateText(r: ScheduleRequest): string {
    return this.i18n.t('schedules.late', {
      name: r.decidedByName,
      time: r.decidedAt ? zurichTime(r.decidedAt.toISOString()) : '',
    });
  }

  /** A week as the server takes it; a school without a midday says nothing about it, so what is stored stays. */
  private wished(week: string): { halfDays: string; addedMiddays?: string } {
    const halfDays = week.slice(0, HALF_DAYS);
    return this.hasMidday() ? { halfDays, addedMiddays: addedMiddays(week) } : { halfDays };
  }

  protected switchTo(week: string): void {
    this.switched.update((s) => switchedTo(this.base(), s, week));
  }

  protected ask(): void {
    this.gone.set(false);
    this.late.set('');
    const today = this.session.me()?.today;
    const [d, first] = [this.data(), today ? isoDay(nextMonday(today)) : ''];
    const now = d?.current;
    this.base.set((d && weekOn(d, first)) ?? (now ? weekText(now.halfDays, now.addedMiddays) : NONE));
    this.switched.set(UNTOUCHED);
    this.from.set(first);
    this.reason.set('');
    this.preview.set(undefined);
    this.tried.set(false);
    this.sendFailed.set(false);
    this.key = crypto.randomUUID();
    this.editing.set(true);
  }

  protected async send(): Promise<void> {
    this.tried.set(true);
    if (this.busy() || this.waiting() || this.pickError() || this.dateError() || this.reasonError()) return;
    this.busy.set(true);
    this.sendFailed.set(false);
    try {
      await this.api.request({
        idempotencyKey: this.key,
        studentId: this.studentId(),
        ...this.wished(this.week()),
        effectiveFrom: dayOf(this.from()),
        reason: this.reason().trim(),
      });
      this.editing.set(false);
      this.data.set(await this.api.schedule(this.studentId()));
    } catch (error) {
      console.warn('the request was not sent', error);
      // Another own request came first (a second window): the page shows it.
      if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) this.editing.set(false);
      else if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) {
        this.editing.set(false);
        this.gone.set(true);
      } else this.sendFailed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected chip(r: ScheduleRequest): { tone: 'primary' | 'ok' | 'danger' | 'neutral'; icon: IconName; key: I18nKey } {
    return requestChip(r.state);
  }
  protected change(r: ScheduleRequest): string {
    if (!this.hasMidday() && onlyMidday(r)) return this.i18n.t('schedules.midday.off');
    return changeText(
      this.i18n,
      weekText(r.before, r.beforeMiddays),
      weekText(r.after, r.afterMiddays),
      this.hasMidday(),
    );
  }
  protected countLine(r: ScheduleRequest): string {
    return `${count(r.before)} → ${count(r.after)}`;
  }
  protected quoted(text: string): string {
    return `«${text}»`;
  }
  protected signed(name: string, at: Date | undefined): string {
    return [name, zurichDateTime(at)].filter(Boolean).join(' · ');
  }
}

/** The state of a request as a chip: icon and word, never colour alone. */
export function requestChip(state: ScheduleRequestState): {
  tone: 'primary' | 'ok' | 'danger' | 'neutral';
  icon: IconName;
  key: I18nKey;
} {
  switch (state) {
    case ScheduleRequestState.SCHEDULE_REQUEST_STATE_APPROVED:
      return { tone: 'ok', icon: 'check', key: 'schedules.request.APPROVED' };
    case ScheduleRequestState.SCHEDULE_REQUEST_STATE_REJECTED:
      return { tone: 'danger', icon: 'close', key: 'schedules.request.REJECTED' };
    case ScheduleRequestState.SCHEDULE_REQUEST_STATE_WITHDRAWN:
      return { tone: 'neutral', icon: 'back', key: 'schedules.request.WITHDRAWN' };
    default:
      return { tone: 'primary', icon: 'clock', key: 'schedules.request.SUBMITTED' };
  }
}
