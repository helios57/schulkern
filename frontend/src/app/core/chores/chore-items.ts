import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { Chore, ChoreClass, ChorePeriod } from '../../../gen/schulkern/core/v1/chores';
import type { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { focusAfterRender } from '../focus';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';
import { EditState } from '../settings/edit-state';
import { SaveNote } from '../settings/save-note';
import { ChoresApi } from './chores.api';
import { PARTS, WEEKDAYS, choreLine, refusalKey, weekdayName } from './words';

/** What a chore is beside the others: one of them, whoever stands in, or what a skipped chore brings. */
type Kind = 'plain' | 'standsIn' | 'extra';

export interface ChoreDraft {
  id: string;
  version: bigint;
  name: string;
  note: string;
  weekdays: readonly number[];
  parts: readonly DayPart[];
  /** As typed; empty for no number. */
  seats: string;
  kind: Kind;
}

export function choreDraft(c: Chore | undefined): ChoreDraft {
  return {
    id: c?.id ?? '',
    version: c?.version ?? 0n,
    name: c?.name ?? '',
    note: c?.note ?? '',
    weekdays: c?.weekdays ?? WEEKDAYS,
    parts: c?.parts ?? [],
    seats: c?.seats ? `${c.seats}` : '',
    kind: c?.standsIn ? 'standsIn' : c?.extra ? 'extra' : 'plain',
  };
}

const LONGEST = 60;

/** What is wrong with the form, by field. */
export function choreErrors(d: ChoreDraft): Partial<Record<'name' | 'weekdays' | 'seats', I18nKey>> {
  const length = [...d.name.trim()].length;
  return {
    ...(length === 0 ? { name: 'chores.error.name' as const } : {}),
    ...(length > LONGEST ? { name: 'chores.error.nameLong' as const } : {}),
    ...(d.weekdays.length === 0 ? { weekdays: 'chores.error.weekdays' as const } : {}),
    ...(/^$|^([1-9]|[12]\d|30)$/.test(d.seats.trim()) ? {} : { seats: 'chores.error.seats' as const }),
  };
}

export const choreOf = (d: ChoreDraft): Chore =>
  Chore.fromPartial({
    id: d.id,
    version: d.version,
    name: d.name.trim(),
    note: d.note.trim(),
    weekdays: [...d.weekdays].sort((a, b) => a - b),
    parts: [...d.parts].sort((a, b) => a - b),
    seats: Number(d.seats.trim() || 0),
    standsIn: d.kind === 'standsIn',
    extra: d.kind === 'extra',
  });

const toggled = <T>(all: readonly T[], one: T) => (all.includes(one) ? all.filter((x) => x !== one) : [...all, one]);

/** The chores of a list, which stay from one epoch to the next, and the form that adds, changes or removes one (UJ-19.S1, S60). */
@Component({
  selector: 'sk-chore-items',
  imports: [Button, Field, Icon, Input, SaveNote],
  templateUrl: './chore-items.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChoreItems {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;
  protected readonly PARTS = PARTS;
  protected readonly weekdays = computed(() => WEEKDAYS.map((id) => ({ id, name: weekdayName(this.i18n, id) })));

  readonly list = input.required<ChoreClass>();
  readonly chores = input.required<readonly Chore[]>();
  readonly saved = output<void>();

  readonly form = new EditState<ChoreDraft>();
  protected readonly removing = signal(false);
  protected readonly said = signal('');
  protected readonly rows = computed(() => this.chores().map((c) => ({ c, line: choreLine(this.i18n, c) })));
  protected readonly kinds = computed<readonly Kind[]>(() => {
    const rules = this.list().rules;
    if (rules?.period === ChorePeriod.CHORE_PERIOD_EPOCH) return ['plain', 'standsIn'];
    return rules?.again ? ['plain', 'extra'] : [];
  });
  private readonly errors = computed(() => {
    const d = this.form.draft();
    return d && this.form.tried() ? choreErrors(d) : {};
  });
  protected readonly wrong = computed(() => {
    const e = this.errors();
    const text = (key: I18nKey | undefined) => (key ? this.i18n.t(key) : '');
    return { name: text(e.name), weekdays: text(e.weekdays), seats: text(e.seats) };
  });
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (Object.keys(this.errors()).length > 0) return this.i18n.t('settings.error.entry');
    const why = this.form.refusal();
    return why ? this.i18n.t(refusalKey(why)) : '';
  });

  protected edit(c?: Chore): void {
    this.said.set('');
    this.removing.set(false);
    this.form.open(choreDraft(c));
    focusAfterRender(this.injector, this.host, '[data-e2e="chores.name"]');
  }

  protected close(): void {
    this.removing.set(false);
    this.form.close();
  }

  protected toggleDay(day: number): void {
    this.form.set({ weekdays: toggled(this.form.draft()?.weekdays ?? [], day) });
  }

  protected togglePart(part: DayPart): void {
    this.form.set({ parts: toggled(this.form.draft()?.parts ?? [], part) });
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    if (!draft || Object.keys(choreErrors(draft)).length > 0) return;
    const [list, chore] = [this.list(), choreOf(draft)];
    if (await this.form.run((_, keyOf) => this.api.saveChore(keyOf(chore), list, chore))) this.finish('chores.saved');
  }

  protected async remove(): Promise<void> {
    const id = this.form.draft()?.id;
    if (!id) return;
    if (await this.form.run((_, keyOf) => this.api.removeChore(keyOf({ remove: id }), id)))
      this.finish('chores.removed.done');
  }

  private finish(key: I18nKey): void {
    this.close();
    this.said.set(this.i18n.t(key));
    this.saved.emit();
  }

  /** What applies to the chore now, or nothing when somebody else removed it. */
  protected reload(): Promise<void> {
    const id = this.form.draft()?.id;
    return this.form.stale.reload(async () => {
      const byWeeks = this.list().rules?.period === ChorePeriod.CHORE_PERIOD_WEEKS;
      const { chores } = byWeeks ? await this.api.weeks(this.list()) : await this.api.plan(this.list(), undefined, '');
      const now = chores.find((c) => c.id === id);
      if (now) this.edit(now);
      else this.close();
      this.saved.emit();
    });
  }
}
