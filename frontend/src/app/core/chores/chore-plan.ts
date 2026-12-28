import { ChangeDetectionStrategy, Component, computed, inject, input, model, output } from '@angular/core';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  Chore,
  ChoreChecking,
  ChoreDay,
  ChoreDoer,
  ChoreDuty,
  ChorePeriod,
  ChorePresence,
  ChorePupil,
  ChoreState,
  GetChorePlanResponse,
} from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import { longDate } from '../format/local-date';
import { I18n } from '../i18n/i18n';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { numericDate, parseDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import type { ChoresApi } from './chores.api';
import { both, choreLine, dayNumber, nextWeekday, remark, sameDay } from './words';

/** Runs a change of the page and shows what holds then; control names what was chosen, so its last choice counts. */
export type Act = (control: string, change: (api: ChoresApi) => Promise<unknown>) => Promise<boolean>;

/**
 * A list by the epoch or by the day, as it stands on a day (UJ-19.S61 to S64): each chore with who has it, who is not there, and what the program proposes,
 * which holds only once somebody of the team confirms it. By the day it also has the children who are there, whoever had the fewest chores first, and the
 * whole week. What is counted and skipped stands on no other page and on no paper.
 */
@Component({
  selector: 'sk-chore-plan',
  imports: [Button, Chip, DateDots, Field, Icon, Input, PeopleSearch, SavedChoice],
  templateUrl: './chore-plan.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChorePlan {
  protected readonly i18n = inject(I18n);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly DONE = ChoreState.CHORE_STATE_DONE;
  protected readonly SKIPPED = ChoreState.CHORE_STATE_SKIPPED;

  readonly plan = input.required<GetChorePlanResponse>();
  /** The whole week instead of one day. */
  readonly week = input(false);
  readonly act = input.required<Act>();
  /** The chore the page is narrowed to; empty for all. */
  readonly choreId = model('');
  readonly day = output<LocalDate | undefined>();
  readonly open = output<LocalDate>();
  readonly term = output<string>();

  protected readonly search = new ListSearch();
  protected readonly daily = computed(() => this.plan().rules?.checking === ChoreChecking.CHORE_CHECKING_DAILY);
  protected readonly byDay = computed(() => this.plan().rules?.period === ChorePeriod.CHORE_PERIOD_DAY);
  protected readonly date = computed(() => numericDate(this.plan().day));
  protected readonly title = computed(() => longDate(this.plan().day!, this.i18n.locale()));
  private readonly today = computed(() => this.session.me()?.today);
  /** The day has begun, so it can be said what was done. */
  protected readonly begun = computed(() => dayNumber(this.plan().day) <= dayNumber(this.today()));
  private readonly pupils = computed(() => new Map(this.plan().pupils.map((p) => [p.studentId, p])));

  private readonly shownDay = computed(() => this.plan().days.find((d) => sameDay(d.day, this.plan().day)));
  protected readonly school = computed(() => this.shownDay()?.school ?? false);
  protected readonly duties = computed(() => this.dutiesOf(this.shownDay()));
  protected readonly days = computed(() =>
    this.plan().days.map((d) => ({
      day: d.day!,
      name: longDate(d.day!, this.i18n.locale()),
      school: d.school,
      duties: this.dutiesOf(d),
    })),
  );

  private dutiesOf(d: ChoreDay | undefined): { chore: Chore; line: string; duty: ChoreDuty }[] {
    const chores = new Map(this.plan().chores.map((c) => [c.id, c]));
    return (d?.duties ?? [])
      .filter((x) => chores.has(x.choreId) && (!this.choreId() || x.choreId === this.choreId()))
      .map((duty) => ({
        chore: chores.get(duty.choreId)!,
        line: choreLine(this.i18n, chores.get(duty.choreId)!),
        duty,
      }));
  }

  /** The children who are there, in the order of the server: by the day whoever had the fewest chores first. */
  protected readonly there = computed(() =>
    this.plan().pupils.filter(
      (p) => p.presence === ChorePresence.CHORE_PRESENCE_HERE || p.presence === ChorePresence.CHORE_PRESENCE_OPEN,
    ),
  );
  protected readonly found = computed(() => this.search.find(this.there(), (p) => [p.firstName, p.lastName]));
  protected readonly away = computed(() =>
    this.plan()
      .pupils.filter((p) => p.presence === ChorePresence.CHORE_PRESENCE_AWAY)
      .map((p) => `${p.firstName} ${p.lastName}`)
      .join(', '),
  );

  protected note(p: ChorePupil): string {
    const today = sameDay(this.plan().day, this.today());
    return remark(this.i18n, p, p.presence === ChorePresence.CHORE_PRESENCE_OPEN, today);
  }

  /** "Küche 3, oben 2" */
  protected counts(p: ChorePupil): string {
    return p.counts.map((c) => `${c.name} ${c.count}`).join(', ');
  }

  /**
   * Who can take a chore of the day: the children who are there and do not have it yet, with the other chores they have on it. By the day the server has put
   * whoever has one behind the others with as many; whoever stands in is looked for the same way.
   */
  protected offered(duty: ChoreDuty): { id: string; text: string }[] {
    const has = new Set(duty.doers.filter((d) => !d.proposed).map((d) => d.studentId));
    const free = (p: ChorePupil) => (this.byDay() || p.today.length === 0 ? 0 : 1);
    return this.there()
      .filter((p) => !has.has(p.studentId) && !p.ownChild)
      .sort((a, b) => free(a) - free(b))
      .map((p) => ({
        id: p.studentId,
        text: [`${p.firstName} ${p.lastName}`, this.daily() ? `(${p.count})` : '', this.note(p)]
          .filter(Boolean)
          .join(' '),
      }));
  }

  /** Somebody of the team who may change the list changes nothing of an own child. */
  protected mine(d: ChoreDoer): boolean {
    return this.plan().editable && !this.pupils().get(d.studentId)?.ownChild;
  }

  protected readonly both = both;

  /** "Finn G., Lara W. (nicht da)" */
  protected inWeek(duty: ChoreDuty): string {
    return duty.doers
      .map((d) => {
        const more = d.away ? this.i18n.t('chores.away') : d.proposed ? this.i18n.t('chores.proposed') : '';
        return more ? `${d.name} (${more})` : d.name;
      })
      .join(', ');
  }

  protected move(step: 1 | -1): void {
    this.day.emit(nextWeekday(this.plan().day!, step));
  }

  protected typed(event: Event): void {
    const day = parseDate(value(event));
    if (day) this.day.emit(day);
  }

  protected give(duty: ChoreDuty, studentId: string): Promise<boolean> {
    const day = this.plan().day;
    return this.act()(`give ${duty.choreId}`, (api) => api.assign({ choreId: duty.choreId, studentId, day }));
  }

  /** Takes over what the program proposes. */
  protected confirm(duty: ChoreDuty, d: ChoreDoer): void {
    const request = { choreId: duty.choreId, studentId: d.studentId, day: this.plan().day };
    const { againOf, extra } = d;
    void this.act()(`confirm ${duty.choreId} ${d.studentId}`, (api) => api.assign({ ...request, againOf, extra }));
  }

  /** Said to be done, or, once the day is over, nothing said: that counts as done. */
  protected isDone(d: ChoreDoer): boolean {
    const silent = d.state !== this.DONE && d.state !== this.SKIPPED;
    return d.state === this.DONE || (silent && dayNumber(this.plan().day) < dayNumber(this.today()));
  }

  protected mark(d: ChoreDoer, state: ChoreState): void {
    if (state === this.DONE ? !this.isDone(d) : d.state !== state)
      void this.act()(`mark ${d.assignmentId}`, (api) => api.mark(d.assignmentId, state));
  }

  protected waive(d: ChoreDoer): void {
    void this.act()(`waive ${d.assignmentId}`, (api) => api.waive(d.assignmentId));
  }

  protected remove(d: ChoreDoer): void {
    void this.act()(`remove ${d.assignmentId}`, (api) => api.unassign(d.assignmentId));
  }
}
