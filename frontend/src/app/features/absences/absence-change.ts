import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  OnInit,
  afterNextRender,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { Absence, AbsenceCategory, AbsenceDays } from '../../../gen/schulkern/absences/v1/absences';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { Leave } from '../../core/leave';
import { checked, parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { EditState } from '../../core/settings/edit-state';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { categoryText, dayNumber, daysText, shortDay } from './absence-text';
import { AbsencesApi } from './absences.api';
import { ChangeDraft, ChangeKind, backDay, canShorten, changeDraft, severalDays } from './report-form';

/**
 * *Zurückziehen oder kürzen* (boards AbsenceReport, Absences; slices 6C.1, 6C.2; UJ-03.S73, E15): the child is back from a half-day on, the
 * absence never was, or its reason and note were wrong. Days that are over change only for the office, which gives a reason.
 */
@Component({
  selector: 'sk-absence-change',
  imports: [Button, DateDots, Field, Icon, Input, SaveNote],
  templateUrl: './absence-change.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AbsenceChange implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AbsencesApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly checked = checked;

  /** The absence as it is; the form keeps the version it was opened with. */
  readonly absence = input.required<Absence>();
  /** The reasons to choose from; empty where the reason is not the reader's to change. */
  readonly categories = input<readonly AbsenceCategory[]>([]);
  /** The office changes days that are over too, with a reason. */
  readonly office = input(false);
  /** Reads the absence again as it is now, for *Neuen Stand laden*; undefined when it is gone. A failed call throws. */
  readonly fresh = input.required<(id: string) => Promise<Absence | undefined>>();
  /** Somebody else withdrew the absence while the form was open. */
  readonly gone = input(false);
  readonly closed = output<void>();
  /** Saved: what the page says about it. */
  readonly done = output<string>();

  protected readonly form = new EditState<ChangeDraft>();
  private readonly opened = signal<Absence | undefined>(undefined);
  private readonly warned = signal(false);
  private readonly ends = inject(DestroyRef);

  protected readonly today = computed(() => this.session.me()?.today ?? { year: 1970, month: 1, day: 1 });
  /** The days that are over stay: only the office takes them back too. */
  private readonly fromToday = computed(
    () => !this.office() && dayNumber(this.opened()!.firstDay!) < dayNumber(this.today()),
  );
  protected readonly several = computed(() => severalDays(this.opened()!));
  protected readonly kinds = computed(() => {
    const a = this.opened()!;
    const all: ({ id: ChangeKind; title: I18nKey; text: I18nKey } | false)[] = [
      canShorten(a) &&
        (this.several()
          ? { id: 'back', title: 'absences.back', text: 'absences.back.text' }
          : { id: 'back', title: 'absences.back.am', text: 'absences.back.am.text' }),
      this.fromToday()
        ? { id: 'withdraw', title: 'absences.withdraw.today', text: 'absences.withdraw.today.text' }
        : { id: 'withdraw', title: 'absences.withdraw', text: 'absences.withdraw.text' },
      this.categories().length > 0 &&
        a.category !== undefined && { id: 'why', title: 'absences.why', text: 'absences.why.text' },
    ];
    return all.filter((k) => k !== false);
  });
  private readonly back = computed(() => backDay(this.opened()!, this.form.draft()!));
  protected readonly kindError = computed(() =>
    this.form.tried() && !this.form.draft()?.kind ? this.i18n.t('absences.error.kind') : '',
  );
  protected readonly dayError = computed(() => {
    const error = this.form.draft()?.kind === 'back' && this.form.tried() ? this.back().error : undefined;
    return error ? this.i18n.t(error) : '';
  });
  /** The office touches a day that is over. */
  protected readonly past = computed(() => {
    const d = this.form.draft();
    if (!this.office() || !d || !d.kind || d.kind === 'why') return false;
    const from = d.kind === 'withdraw' || !this.several() ? this.opened()!.firstDay : parseDate(d.day);
    return this.warned() || (!!from && dayNumber(from) < dayNumber(this.today()));
  });
  protected readonly reasonError = computed(() =>
    this.past() && this.form.tried() && !this.form.draft()?.reason.trim() ? this.i18n.t('absences.error.reason') : '',
  );
  protected readonly note = computed(() => {
    if (this.gone()) return this.i18n.t('absences.error.gone');
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.kindError() || this.dayError() || this.reasonError()) return this.i18n.t('absences.error.entry');
    switch (this.form.refusal()) {
      case '':
        return '';
      case 'day_past':
        return this.i18n.t('absences.error.past');
      case 'student':
      case 'absence':
        return this.i18n.t('absences.error.gone');
      default:
        return this.i18n.t('absences.error.save');
    }
  });

  constructor() {
    this.ends.onDestroy(inject(Leave).watch(this.form));
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    afterNextRender(() => host.querySelector<HTMLElement>('button')?.focus());
  }

  ngOnInit(): void {
    this.open(this.absence());
  }

  private open(a: Absence): void {
    this.opened.set(a);
    this.warned.set(false);
    this.form.open(changeDraft(a));
  }

  protected set(patch: Partial<ChangeDraft>): void {
    this.form.set(patch);
  }

  protected category(c: AbsenceCategory): string {
    return categoryText(this.i18n, c);
  }

  protected day(): string {
    return shortDay(this.opened()!.firstDay, this.i18n.locale());
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const a = this.opened()!;
    const draft = this.form.draft();
    if (!draft?.kind || (draft.kind === 'back' && this.back().error) || this.reasonError()) return;
    let warnings: string[] = [];
    let freed: AbsenceDays[] = [];
    let still: AbsenceDays[] = [];
    const done = await this.form.run(async (d, keyOf) => {
      const common = { absenceId: a.id, version: a.version };
      const overrideReason = this.past() ? d.reason.trim() : '';
      if (d.kind === 'withdraw') {
        const request = { ...common, overrideReason };
        const answer = await this.api.cancel({ ...request, idempotencyKey: keyOf(request) });
        ({ freed, stillAbsent: still } = answer);
        return;
      }
      const request =
        d.kind === 'back'
          ? {
              ...common,
              backDay: this.back().day,
              backAfternoon: this.back().afternoon,
              categoryId: '',
              note: undefined,
              overrideReason,
            }
          : {
              ...common,
              backDay: undefined,
              backAfternoon: false,
              categoryId: d.categoryId,
              note: d.note.trim(),
              overrideReason: '',
            };
      const answer = await this.api.change({ ...request, idempotencyKey: keyOf(request) });
      ({ warnings, freed, stillAbsent: still } = answer);
    });
    if (!done || this.ends.destroyed) return; // another day was chosen meanwhile
    if (warnings.length > 0) {
      this.warned.set(true);
      return;
    }
    this.done.emit(draft.kind === 'why' ? this.i18n.t('absences.whyChanged') : this.said(a.studentName, freed, still));
  }

  /** What the change did for the child, as the server counted it: another report may cover the same days. */
  private said(name: string, freed: readonly AbsenceDays[], still: readonly AbsenceDays[]): string {
    const parts: string[] = [];
    if (freed.length > 0) parts.push(this.i18n.t('absences.freed', { name, days: daysText(this.i18n, freed) }));
    if (still.length > 0) parts.push(this.i18n.t('absences.still', { name, days: daysText(this.i18n, still) }));
    return parts.join(' ') || this.i18n.t('absences.freed.none');
  }

  /** *Neuen Stand laden*: what was chosen goes, once the absence as it is now is there. */
  protected reload(): Promise<void> {
    return this.form.stale.reload(async () => {
      const a = await this.fresh()(this.opened()!.id);
      if (a) this.open(a);
    });
  }
}
