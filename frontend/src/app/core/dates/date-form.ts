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
import { GrpcError } from 'nggorpc';
import type { ListSchoolDatesResponse, SchoolDate, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { I18n, I18nKey } from '../i18n/i18n';
import { checked, numericDate, parseDate, value } from '../people/labels';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { DatesApi } from './dates.api';
import { PlacePicker, spread } from './place-picker';
import { order } from './words';

/** A date as it is typed: the days as text, the places null for the whole school. */
export interface DateDraft {
  readonly kindId: string;
  readonly title: string;
  readonly from: string;
  readonly to: string;
  readonly startsAt: string;
  readonly endsAt: string;
  readonly place: string;
  readonly note: string;
  readonly places: readonly SchoolPlace[] | null;
  readonly teamOnly: boolean;
  readonly draft: boolean;
}

type Part = 'kindId' | 'title' | 'from' | 'to' | 'startsAt' | 'endsAt' | 'places';

/** What is wrong with a typed date, by field. */
export function wrongIn(d: DateDraft, dayOff: boolean): Partial<Record<Part, I18nKey>> {
  const [first, last] = [parseDate(d.from), parseDate(d.to)];
  const wrong: Partial<Record<Part, I18nKey>> = {};
  if (!d.kindId) wrong.kindId = 'dates.error.kind';
  if (!d.title.trim()) wrong.title = 'dates.error.title';
  if (!first) wrong.from = 'dates.error.day';
  if (d.to.trim() && !last) wrong.to = 'dates.error.day';
  else if (first && last && order(last) < order(first)) wrong.to = 'dates.error.order';
  if (dayOff) return wrong;
  if (d.endsAt && !d.startsAt) wrong.startsAt = 'dates.error.start';
  else if (d.endsAt && d.endsAt <= d.startsAt && (!last || order(last) === order(first)))
    wrong.endsAt = 'dates.error.end';
  if (d.places?.length === 0) wrong.places = 'dates.error.places';
  return wrong;
}

/** The answer of the server about a field of the form. */
const REFUSED: Readonly<Record<string, readonly [Part, I18nKey]>> = {
  first_day: ['from', 'dates.error.inYear'],
  last_day: ['to', 'dates.error.inYear'],
  kind_id: ['kindId', 'dates.error.kind'],
};

/** The form of a date (board DateForm; UJ-17.S142, S145, S146): a holiday has a name, its days and a remark, any other date also a time, a place, *Wo* and *Für wen*. */
@Component({
  selector: 'sk-date-form',
  imports: [Button, DateDots, Field, Input, PlacePicker, SaveNote],
  templateUrl: './date-form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DateForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DatesApi);
  protected readonly value = value;
  protected readonly checked = checked;

  readonly date = input.required<SchoolDate>();
  readonly state = input.required<ListSchoolDatesResponse>();
  readonly saved = output<{ title: string; told: number }>();
  readonly cancelled = output<void>();
  readonly again = output<void>();

  protected readonly draft = signal<DateDraft | null>(null);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  private readonly refused = signal<Partial<Record<Part, I18nKey>>>({});
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  /** A stored date keeps its sort: a holiday stands in the school's calendar, the others do not. */
  protected readonly kinds = computed(() => {
    const d = this.date();
    return this.state().kinds.filter((k) => (k.id === d.kindId || !k.retired) && (!d.id || k.dayOff === d.dayOff));
  });
  protected readonly kind = computed(() => this.state().kinds.find((k) => k.id === this.draft()?.kindId));
  protected readonly dayOff = computed(() => this.kind()?.dayOff ?? this.date().dayOff);
  /** A released date that is stored: whoever it concerns is told when it moves. */
  protected readonly tells = computed(() => this.date().id !== '' && !this.date().draft);
  protected readonly errors = computed(() => {
    const d = this.draft();
    return d && this.tried() ? { ...this.refused(), ...wrongIn(d, this.dayOff()) } : {};
  });

  protected readonly texts = computed<Partial<Record<Part, string>>>(() =>
    Object.fromEntries(Object.entries(this.errors()).map(([part, key]) => [part, this.i18n.t(key)])),
  );

  constructor() {
    effect(() => {
      const d = this.date();
      untracked(() => this.start(d));
    });
  }

  private start(d: SchoolDate): void {
    const { sites } = this.state();
    const several = d.lastDay && order(d.lastDay) !== order(d.firstDay);
    this.draft.set({
      kindId: d.kindId,
      title: d.title,
      from: numericDate(d.firstDay),
      to: several ? numericDate(d.lastDay) : '',
      startsAt: d.startsAt,
      endsAt: d.endsAt,
      place: d.place,
      note: d.note,
      places: d.places.length === 0 ? null : spread(d.places, sites),
      teamOnly: d.teamOnly,
      draft: d.draft,
    });
    this.tried.set(false);
    this.refused.set({});
    this.problem.set('');
    this.stale.clear();
  }

  protected set(change: Partial<DateDraft>): void {
    this.refused.set({});
    this.draft.update((d) => d && { ...d, ...change });
  }

  /** The name of the kind is the title until she types one of her own. */
  protected pickKind(id: string): void {
    const name = (kindId: string) => this.state().kinds.find((k) => k.id === kindId)?.name ?? '';
    const d = this.draft()!;
    this.set({ kindId: id, ...(!d.title.trim() || d.title === name(d.kindId) ? { title: name(id) } : {}) });
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    this.tried.set(true);
    if (!d || this.busy() || Object.keys(wrongIn(d, this.dayOff())).length > 0) return;
    this.busy.set(true);
    this.problem.set('');
    try {
      const { id, rowVersion } = this.date();
      const answer = await this.api.save(this.state().yearId, {
        id,
        rowVersion,
        kindId: d.kindId,
        title: d.title.trim(),
        firstDay: parseDate(d.from),
        lastDay: parseDate(d.to) ?? parseDate(d.from),
        startsAt: this.dayOff() ? '' : d.startsAt,
        endsAt: this.dayOff() ? '' : d.endsAt,
        place: this.dayOff() ? '' : d.place.trim(),
        note: d.note.trim(),
        places: this.dayOff() ? [] : [...(d.places ?? [])],
        teamOnly: !this.dayOff() && d.teamOnly,
        draft: !this.dayOff() && d.draft,
        dayOff: false,
        children: [],
      });
      this.saved.emit({ title: d.title.trim(), told: answer.told });
    } catch (error) {
      console.warn('the date was not saved', error);
      if (this.stale.refused(error)) return;
      const why = error instanceof GrpcError ? error.message : '';
      const field = REFUSED[why];
      if (field) this.refused.set({ [field[0]]: field[1] });
      else this.problem.set(this.i18n.t(why === 'too_many' ? 'dates.error.many' : 'dates.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected async reload(): Promise<void> {
    this.again.emit();
  }
}
