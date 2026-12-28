import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  SpecialBusy,
  SpecialDay,
  SpecialDayOption,
  SpecialOffering,
  SpecialOfferingFields,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n } from '../../../core/i18n/i18n';
import { checked, value } from '../../../core/people/labels';
import { SessionStore } from '../../../core/rpc/session.store';
import { Button } from '../../../ui/button';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { blockHours, daysOf, errorText, iso, shortDay, weekday } from './special';
import { SpecialDaysApi } from './special-days.api';

/** The form of an offering of a special day (REQ-CUST-ACAD-111): title, text, days, time, room, places and teachers. */
@Component({
  selector: 'sk-special-offering-form',
  imports: [Button, Field, Icon, Input],
  templateUrl: './special-offering.form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialOfferingForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  private readonly session = inject(SessionStore);
  readonly day = input.required<SpecialDay>();
  /** The offering as it was opened; undefined for a new one. */
  readonly offering = input<SpecialOffering>();
  readonly rooms = input.required<readonly SpecialDayOption[]>();
  readonly teachers = input.required<readonly SpecialDayOption[]>();
  /** Saved; what its room and teachers have besides at that time, to say so. */
  readonly saved = output<readonly SpecialBusy[]>();
  readonly closed = output<void>();

  protected readonly value = value;
  protected readonly blockHours = blockHours;
  protected readonly checked = checked;
  protected readonly draft = signal<SpecialOfferingFields>({
    title: '',
    description: '',
    days: [],
    startsAt: '',
    endsAt: '',
    roomId: '',
    maxParticipants: 0,
    teacherIds: [],
  });
  private opened: SpecialOffering | undefined;
  protected readonly error = signal<'title' | 'days' | 'times' | ''>('');
  protected readonly said = signal('');
  protected readonly busy = signal(false);

  /** The days to choose from: the weekdays of the special day, and a weekend only where it has nothing else. */
  protected readonly days = computed(() => {
    const all = daysOf(this.day().fields?.firstDay, this.day().fields?.lastDay);
    const week = all.filter((d) => weekday(d) < 6);
    return (week.length > 0 ? week : all).map((d) => ({ d, key: iso(d), name: shortDay(d, this.i18n.locale()) }));
  });
  /** The times of the special day, each once: a tap fills the two fields. */
  protected readonly times = computed(() => [
    ...new Map((this.day().fields?.times ?? []).map((t) => [`${t.startsAt}–${t.endsAt}`, t])).values(),
  ]);

  constructor() {
    let first = true;
    effect(() => {
      const [offering, days, times] = [this.offering(), this.days(), this.times()];
      untracked(() => {
        if (!first) return;
        first = false;
        this.opened = offering;
        const me = this.session.me()?.userId ?? '';
        this.draft.update((d) => ({
          ...d,
          ...(offering?.fields ?? {
            days: days.map((x) => x.d),
            startsAt: times[0]?.startsAt ?? '',
            endsAt: times[0]?.endsAt ?? '',
            teacherIds: this.teachers().some((t) => t.id === me) ? [me] : [],
          }),
        }));
      });
    });
  }

  protected has(day: LocalDate): boolean {
    return this.draft().days.some((d) => iso(d) === iso(day));
  }

  protected set(change: Partial<SpecialOfferingFields>): void {
    this.draft.update((d) => ({ ...d, ...change }));
    this.error.set('');
    this.said.set('');
  }

  protected toggleDay(day: LocalDate, on: boolean): void {
    const others = this.draft().days.filter((d) => iso(d) !== iso(day));
    this.set({ days: (on ? [...others, day] : others).sort((a, b) => iso(a).localeCompare(iso(b))) });
  }

  protected toggleTeacher(id: string, on: boolean): void {
    this.set({ teacherIds: [...this.draft().teacherIds.filter((t) => t !== id), ...(on ? [id] : [])] });
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    const d = this.draft();
    if (!d.title.trim()) return this.error.set('title');
    if (d.days.length === 0) return this.error.set('days');
    if (!d.startsAt || d.endsAt <= d.startsAt) return this.error.set('times');
    this.busy.set(true);
    this.said.set('');
    try {
      const answer = await this.api.saveOffering(this.day().id, this.opened, d);
      this.saved.emit(answer.busy);
    } catch (e) {
      this.said.set(errorText(this.i18n, e));
    } finally {
      this.busy.set(false);
    }
  }
}
