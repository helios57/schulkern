import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ChoreChecking, ChorePeriod, ChoreRules, ListChoreRulesResponse } from '../../../gen/schulkern/core/v1/chores';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { value } from '../people/labels';
import { newestOf } from '../rpc/live-api';
import { EditState } from '../settings/edit-state';
import { SaveNote } from '../settings/save-note';
import { ChoresApi } from './chores.api';
import { refusalKey } from './words';

const { CHORE_PERIOD_WEEKS: WEEKS, CHORE_PERIOD_EPOCH: EPOCH, CHORE_PERIOD_DAY: DAY } = ChorePeriod;
const { CHORE_CHECKING_NONE: NONE, CHORE_CHECKING_WEEKLY: WEEKLY, CHORE_CHECKING_DAILY: DAILY } = ChoreChecking;

/** How a period can be checked. */
export const CHECKS: Readonly<Record<number, readonly ChoreChecking[]>> = {
  [WEEKS]: [NONE, WEEKLY],
  [EPOCH]: [NONE],
  [DAY]: [NONE, DAILY],
};

/** The rules with another period: a check that does not fit it falls away. */
export function withPeriod(r: ChoreRules, period: ChorePeriod): ChoreRules {
  const checking = CHECKS[period]!.includes(r.checking) ? r.checking : CHECKS[period]!.at(-1)!;
  return { ...r, period, checking, again: r.again && checking === DAILY };
}

/** How each level keeps its chores (UJ-19.S60, REQ-CUST-OPS-040), for the school admin; one level is changed at a time. */
@Component({
  selector: 'sk-chore-rules-page',
  imports: [Button, Field, Icon, Input, LeaveQuestion, RouterLink, SaveNote],
  providers: [Leave],
  templateUrl: './chore-rules.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChoreRulesPage {
  private readonly leave = inject(Leave);
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ChoresApi);
  protected readonly value = value;
  protected readonly CHECKS = CHECKS;
  protected readonly DAILY = DAILY;

  protected readonly answer = signal<ListChoreRulesResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly form = new EditState<ChoreRules>();
  protected readonly saved = signal('');
  protected readonly periods = computed(() => (this.answer()?.epochs ? [WEEKS, EPOCH, DAY] : [WEEKS, DAY]));
  protected readonly note = computed(() => {
    const stale = this.form.stale.text();
    if (stale) return this.i18n.t(stale);
    const why = this.form.refusal();
    return why ? this.i18n.t(refusalKey(why)) : '';
  });

  constructor() {
    const stop = this.leave.watch(this.form);
    effect((onCleanup) => onCleanup(stop));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The guard of the route. */
  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private readonly loads = newestOf();
  private async load(): Promise<void> {
    const newest = this.loads();
    try {
      const answer = await this.api.rules();
      if (!newest()) return;
      this.answer.set(answer);
      this.failed.set(false);
    } catch (error) {
      console.warn('the rules of the chores did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  /** "Pro Stufe · Epoche · Keine Kontrolle · Eltern sehen nichts" */
  protected line(r: ChoreRules): string {
    return [
      this.i18n.t(r.byLevel ? 'chores.rules.byLevel' : 'chores.rules.byClass'),
      this.i18n.t(this.periodKey(r.period)),
      this.i18n.t(this.checkingKey(r.checking)),
      this.i18n.t(r.parents ? 'chores.rules.parents.yes' : 'chores.rules.parents.no'),
    ].join(' · ');
  }

  protected periodKey(period: ChorePeriod): I18nKey {
    return `chores.rules.period.${period as 1 | 2 | 3}`;
  }

  protected checkingKey(checking: ChoreChecking): I18nKey {
    return `chores.rules.checking.${checking as 1 | 2 | 3}`;
  }

  protected edit(r: ChoreRules): void {
    this.saved.set('');
    this.form.open(r);
  }

  protected setPeriod(period: number): void {
    this.form.set(withPeriod(this.form.draft()!, period));
  }

  protected setChecking(checking: ChoreChecking): void {
    this.form.set({ checking, again: checking === DAILY && this.form.draft()!.again });
  }

  protected async save(): Promise<void> {
    if (!(await this.form.run((rules, keyOf) => this.api.saveRules(keyOf(rules), rules)))) return;
    this.form.close();
    this.saved.set(this.i18n.t('chores.rules.saved'));
    await this.load();
  }

  protected reload(): Promise<void> {
    const level = this.form.draft()?.levelId;
    return this.form.stale.reload(async () => {
      const answer = await this.api.rules();
      this.answer.set(answer);
      const now = answer.rules.find((r) => r.levelId === level);
      if (now) this.edit(now);
      else this.form.close();
    });
  }
}
