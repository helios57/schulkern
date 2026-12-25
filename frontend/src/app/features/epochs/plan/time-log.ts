import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { DateDots } from '../../../ui/date-input';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../../../core/rpc/single-flight';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { TimeEntry, TimeLog } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { PlanNotesApi } from './plan-notes.api';
import { duration, parseDay, weekKey } from './plan-notes';
import { tenths } from './plan';

/** The field errors of an entry, by the server's message. */
const ERRORS: Readonly<Record<string, I18nKey>> = {
  minutes: 'plan.tl.error.minutes',
  date_future: 'plan.tl.error.future',
  date_outside_epoch: 'plan.tl.error.outside',
  note: 'plan.tl.error.note',
  worked_on: 'plan.tl.error.date',
};

/**
 * The time log of an approved self module (boards SelfModule and SelfModuleReview, slice 2F.4; REQ-CUST-ACAD-025; UJ-15.S33, E18): the
 * student, or a guardian of a child without a login, logs a day, minutes and a note; entries are listed newest first with *Diese Woche*,
 * *insgesamt* and the planned WS, and can be changed and deleted until the completion is recorded. The coach, guardians, teachers and
 * the school admin read it. A field error saves nothing and keeps the rest of the input. No minimum is checked; nobody is told. Live.
 */
@Component({
  selector: 'sk-time-log',
  imports: [DateDots, Button, Field, Icon, Input],
  providers: [PlanNotesApi],
  templateUrl: './time-log.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TimeLogCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanNotesApi);
  private readonly session = inject(SessionStore);

  readonly selfModuleId = input.required<string>();

  protected readonly data = signal<TimeLog | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly editing = signal('');
  protected readonly day = signal('');
  protected readonly minutes = signal('');
  protected readonly note = signal('');
  /** The field errors of the last attempt, by field. */
  protected readonly errors = signal<Readonly<Record<string, string>>>({});

  protected readonly dayError = computed(() => this.errors()['day']);
  protected readonly minutesError = computed(() => this.errors()['minutes']);
  protected readonly noteError = computed(() => this.errors()['note']);
  protected readonly formError = computed(() => this.errors()['form']);
  protected readonly canEdit = computed(() => !!this.data()?.canEdit);
  protected readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));
  protected readonly summary = computed(() => {
    const d = this.data();
    if (!d) return '';
    return this.i18n.t('plan.tl.summary', {
      week: duration(d.weekMinutes),
      total: duration(d.totalMinutes),
      ws: tenths(d.plannedTenths, this.decimal()),
    });
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.selfModuleId();
      untracked(() => void this.load());
    });
  }

  protected value(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }

  protected when(e: TimeEntry): string {
    return date(e.workedOn, true);
  }

  protected length(e: TimeEntry): string {
    return duration(e.minutes);
  }

  /** Puts an entry into the form to change it; the form of a new entry is empty. */
  protected edit(e: TimeEntry): void {
    this.editing.set(e.id);
    this.day.set(e.workedOn ? weekKey(e.workedOn) : '');
    this.minutes.set(String(e.minutes));
    this.note.set(e.note);
    this.errors.set({});
  }

  protected cancel(): void {
    this.editing.set('');
    this.fresh();
  }

  protected async submit(): Promise<void> {
    const d = this.data();
    const when = parseDay(this.day());
    if (!d || this.busy()) return;
    if (!when) {
      this.errors.set({ day: this.i18n.t('plan.tl.error.date') });
      return;
    }
    this.busy.set(true);
    try {
      this.data.set(
        await this.api.saveEntry(d.selfModuleId, this.editing(), when, Number(this.minutes()), this.note()),
      );
      this.errors.set({});
      this.editing.set('');
      this.fresh();
    } catch (e) {
      this.fail(e);
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(e: TimeEntry): Promise<void> {
    const d = this.data();
    if (!d || this.busy()) return;
    this.busy.set(true);
    try {
      this.data.set(await this.api.deleteEntry(d.selfModuleId, e.id));
      if (this.editing() === e.id) this.cancel();
    } catch (err) {
      this.fail(err);
    } finally {
      this.busy.set(false);
    }
  }

  /** A field error saves nothing and keeps what is typed; the completion recorded meanwhile reloads the log. */
  private fail(e: unknown): void {
    console.warn('the time entry did not save', e);
    if (e instanceof GrpcError && e.code === GrpcStatus.INVALID_ARGUMENT && ERRORS[e.message]) {
      const field = e.message === 'minutes' ? 'minutes' : e.message === 'note' ? 'note' : 'day';
      this.errors.set({ [field]: this.i18n.t(ERRORS[e.message]) });
      return;
    }
    if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION && e.message === 'time_log_locked') {
      void this.load();
      return;
    }
    this.errors.set({ form: this.i18n.t('plan.tl.error.save') });
  }

  /** The form of a new entry: today, no minutes, no note. */
  private fresh(): void {
    const today: LocalDate | undefined = this.session.me()?.today;
    this.day.set(today ? weekKey(today) : '');
    this.minutes.set('');
    this.note.set('');
    this.errors.set({});
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      const first = !this.data();
      this.data.set(await this.api.timeLog(this.selfModuleId()));
      if (first) this.fresh();
      this.failed.set(false);
    } catch (e) {
      console.warn('the time log did not load', e);
      this.failed.set(true);
    }
  }
}
