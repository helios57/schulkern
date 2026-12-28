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
import {
  ListSpecialDaysResponse,
  SpecialDay,
  SpecialDayOption,
  SpecialDayTime,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n } from '../../../core/i18n/i18n';
import { checked, value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { DateDots } from '../../../ui/date-input';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { DayDraft, WEEKDAY_KEYS, DayError, checkDay, dayDraft, errorText, gridTimes } from './special';
import { SpecialDaysApi } from './special-days.api';

/** The form of a special day (issue 562; REQ-CUST-ACAD-110; board SpecialDays): name, days, for whom, times, enrolment window and the year report. */
@Component({
  selector: 'sk-special-day-form',
  imports: [Button, DateDots, Field, Icon, Input],
  templateUrl: './special-day.form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialDayForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SpecialDaysApi);
  /** The special day as it was opened; undefined for a new one. A live change of somebody else does not touch what is typed: saving says so. */
  readonly day = input<SpecialDay>();
  readonly options = input.required<ListSpecialDaysResponse>();
  readonly saved = output<string>();
  readonly closed = output<void>();

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly weekdays = WEEKDAY_KEYS;
  protected readonly draft = signal<DayDraft>(dayDraft());
  private opened: SpecialDay | undefined;
  protected readonly error = signal<DayError | ''>('');
  protected readonly said = signal('');
  protected readonly busy = signal(false);
  protected readonly query = signal('');

  protected readonly children = computed(() => {
    const all = new Map(this.options().students.map((s) => [s.id, s.name]));
    return this.draft().studentIds.map((id) => ({ id, name: all.get(id) ?? '' }));
  });
  /** The children the search finds, at most eight; those already named are left out. */
  protected readonly found = computed((): SpecialDayOption[] => {
    const words = this.query().trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (words.length === 0) return [];
    const named = new Set(this.draft().studentIds);
    return this.options()
      .students.filter((s) => !named.has(s.id) && words.every((w) => s.name.toLocaleLowerCase().includes(w)))
      .slice(0, 8);
  });

  constructor() {
    let first = true;
    effect(() => {
      const day = this.day();
      untracked(() => {
        if (!first) return;
        first = false;
        this.opened = day;
        this.draft.set(dayDraft(day));
      });
    });
  }

  protected set(change: Partial<DayDraft>): void {
    this.draft.update((d) => ({ ...d, ...change }));
    this.error.set('');
    this.said.set('');
  }

  protected place(i: number, change: { siteId?: string; levelId?: string }): void {
    this.set({ places: this.draft().places.map((p, n) => (n === i ? { ...p, ...change } : p)) });
  }

  protected addPlace(): void {
    this.set({ places: [...this.draft().places, { siteId: '', levelId: '' }] });
  }

  protected toggleClass(id: string, on: boolean): void {
    this.set({ classIds: [...this.draft().classIds.filter((c) => c !== id), ...(on ? [id] : [])] });
  }

  protected addChild(id: string): void {
    this.query.set('');
    this.set({ studentIds: [...this.draft().studentIds, id] });
  }

  protected without<T>(list: readonly T[], i: number): T[] {
    return list.filter((_, n) => n !== i);
  }

  protected time(i: number, change: Partial<SpecialDayTime>): void {
    this.set({ times: this.draft().times.map((t, n) => (n === i ? { ...t, ...change } : t)) });
  }

  protected addTime(): void {
    this.set({ times: [...this.draft().times, { weekday: 0, startsAt: '13:30', endsAt: '15:30', number: 0 }] });
  }

  /** Takes over the times of a time grid; they are the special day's own from then on. */
  protected takeOver(gridId: string): void {
    const grid = this.options().grids.find((g) => g.id === gridId);
    if (grid) this.set({ times: gridTimes(grid.times) });
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    const { fields, error } = checkDay(this.draft(), this.options().epochs);
    if (!fields) return this.error.set(error ?? '');
    this.busy.set(true);
    this.said.set('');
    try {
      const day = await this.api.save(this.opened, fields);
      this.saved.emit(day?.id ?? '');
    } catch (e) {
      this.said.set(errorText(this.i18n, e));
    } finally {
      this.busy.set(false);
    }
  }
}
