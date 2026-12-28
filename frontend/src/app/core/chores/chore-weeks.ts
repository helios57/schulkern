import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  ChoreAssignment,
  ChoreChecking,
  ChoreStudent,
  GetClassChoresResponse,
} from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { numericDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { EditState } from '../settings/edit-state';
import { SaveNote } from '../settings/save-note';
import { mondayOf } from '../staff/week';
import type { Act } from './chore-plan';
import { ChoresApi } from './chores.api';
import { both, dayNumber, refusalKey, sameDay, weekNumber, whenText } from './words';

interface GiveDraft {
  studentId: string;
  choreId: string;
  /** The weeks by their place in the school year. */
  first: number;
  last: number;
  reason: string;
}

/**
 * A list by school weeks (UJ-19.S1, S2, E2, E23, E28): who has which chore from which week to which, the check of the chosen week, and how often a chore was
 * not done. A week of holidays is no chore week and stands nowhere. Weeks that overlap an assignment of the same chore ask for a reason.
 */
@Component({
  selector: 'sk-chore-weeks',
  imports: [Button, Field, Icon, Input, PeopleSearch, SaveNote],
  templateUrl: './chore-weeks.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChoreWeeks {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;

  readonly answer = input.required<GetClassChoresResponse>();
  readonly act = input.required<Act>();
  readonly saved = output<void>();

  readonly form = new EditState<GiveDraft>();
  protected readonly overlap = signal(false);
  protected readonly said = signal('');
  protected readonly search = new ListSearch();
  private readonly picked = signal<number | undefined>(undefined);

  protected readonly weeks = computed(() =>
    this.answer().weeks.map((week, at) => ({
      at,
      week,
      text: `${this.i18n.t('chores.week', { n: weekNumber(week) })}, ${numericDate(week)}`,
    })),
  );
  private readonly monday = computed(() => {
    const today = this.session.me()?.today;
    return today ? mondayOf(today) : undefined;
  });
  /** The chosen week, else the one of today or the next with school. */
  protected readonly at = computed(() => {
    const picked = this.picked();
    if (picked !== undefined && picked < this.weeks().length) return picked;
    const now = this.weeks().findIndex((w) => dayNumber(w.week) >= dayNumber(this.monday()));
    return now < 0 ? Math.max(0, this.weeks().length - 1) : now;
  });
  protected readonly week = computed<LocalDate | undefined>(() => this.weeks()[this.at()]?.week);
  protected readonly checks = computed(() => this.answer().rules?.checking === ChoreChecking.CHORE_CHECKING_WEEKLY);
  /** It can be checked once it has begun. */
  protected readonly begun = computed(() => dayNumber(this.week()) <= dayNumber(this.monday()));
  protected readonly found = computed(() => this.search.find(this.answer().students, (s) => [s.firstName, s.lastName]));
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    if (this.form.tried() && this.incomplete()) return this.i18n.t('settings.error.entry');
    if (this.overlap()) return this.i18n.t('chores.overlap');
    const why = this.form.refusal();
    return why ? this.i18n.t(refusalKey(why)) : '';
  });
  protected readonly incomplete = computed(() => {
    const d = this.form.draft();
    return !d || !d.studentId || !d.choreId || d.last < d.first;
  });

  /** Whether the guardians of the chosen child are told: her level says so, not the class. */
  protected readonly tellsParents = computed(() => {
    const child = this.answer().students.find((s) => s.studentId === this.form.draft()?.studentId);
    return child ? child.parents : this.answer().rules?.parents === true;
  });

  protected readonly both = both;
  protected nameOf(s: ChoreStudent): string {
    return `${s.firstName} ${s.lastName}`;
  }

  protected pick(at: number): void {
    this.picked.set(at);
  }

  /** The chores of the week, and below them the others. */
  protected here(s: ChoreStudent): ChoreAssignment[] {
    const week = dayNumber(this.week());
    return s.assignments.filter((a) => dayNumber(a.firstWeek) <= week && week <= dayNumber(a.lastWeek));
  }

  protected others(s: ChoreStudent): string {
    const here = this.here(s);
    return s.assignments
      .filter((a) => !here.includes(a))
      .map((a) => `${a.choreName} (${this.when(a)})`)
      .join(', ');
  }

  protected when(a: ChoreAssignment): string {
    return whenText(this.i18n, a);
  }

  protected checked(a: ChoreAssignment): boolean | undefined {
    return a.checks.find((c) => sameDay(c.weekStart, this.week()))?.done;
  }

  protected check(a: ChoreAssignment, done: boolean): void {
    const week = this.week();
    if (week && this.checked(a) !== done)
      void this.act()(`check ${a.id} ${numericDate(week)}`, (api) => api.check(a.id, week, done));
  }

  protected remove(a: ChoreAssignment): void {
    void this.act()(`remove ${a.id}`, (api) => api.unassign(a.id));
  }

  protected edit(): void {
    this.said.set('');
    this.overlap.set(false);
    this.form.open({ studentId: '', choreId: '', first: this.at(), last: this.at(), reason: '' });
  }

  protected set(patch: Partial<GiveDraft>): void {
    this.form.set(patch);
    if (!('reason' in patch)) this.overlap.set(false);
  }

  protected setFirst(first: number): void {
    this.set({ first, last: Math.max(first, this.form.draft()?.last ?? first) });
  }

  protected close(): void {
    this.overlap.set(false);
    this.form.close();
  }

  protected async save(): Promise<void> {
    this.form.tried.set(true);
    const draft = this.form.draft();
    if (!draft || this.incomplete() || (this.overlap() && !draft.reason.trim())) return;
    let overlaps = false;
    const done = await this.form.run(async (d) => {
      const answer = await this.api.assign({
        studentId: d.studentId,
        choreId: d.choreId,
        firstWeek: this.weeks()[d.first]?.week,
        lastWeek: this.weeks()[d.last]?.week,
        overrideReason: this.overlap() ? d.reason.trim() : '',
      });
      overlaps = answer.overlap;
    });
    if (!done) return;
    if (overlaps) {
      this.overlap.set(true);
      return;
    }
    this.close();
    this.said.set(this.i18n.t('chores.given'));
    this.saved.emit();
  }
}
