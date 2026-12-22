import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyGoal } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { Autosave } from '../../../core/drafts/autosave';
import { PlanNotesApi } from './plan-notes.api';

/** The longest goal. */
export const MAX_GOAL = 200;

/**
 * The field *Mein Ziel* of *Meine Woche* (board MyWeek, slice 2F.4; REQ-CUST-ACAD-037; UJ-15.S35, E19): the student, or a guardian of a
 * child without a login, writes one goal for the epoch, saved as it is typed; more than 200 characters shows *Höchstens 200 Zeichen.*
 * and the earlier goal stays. Coach, guardians, teachers and the school admin read it. The week plan PDF does not print it. Nothing is
 * shown to a guardian who may not read it. Live.
 */
@Component({
  selector: 'sk-my-goal',
  imports: [Field, Icon, Input],
  providers: [PlanNotesApi],
  templateUrl: './my-goal.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyGoalField {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanNotesApi);

  /** The student ("" for the caller's own record) and the epoch. */
  readonly studentId = input('');
  readonly epochId = input.required<string>();
  /** The first name of the child a guardian looks at, for the heading of a read-only goal. */
  readonly name = input('');

  protected readonly data = signal<MyGoal | undefined>(undefined);
  protected readonly hidden = signal(false);
  protected readonly text = signal('');
  protected readonly canEdit = computed(() => !!this.data()?.canEdit);
  protected readonly tooLong = computed(() => [...this.text()].length > MAX_GOAL);
  protected readonly error = computed(() => (this.tooLong() ? this.i18n.t('plan.goal.error') : undefined));
  private readonly save = new Autosave(
    async () => {
      this.data.set(await this.api.saveGoal(this.studentId(), this.epochId(), this.text()));
    },
    ['epoch_over'],
    () => this.load(),
    () => this.reloadIfIdle(),
  );
  /** A load was dropped or not filled in: it may hold another person's change, so it runs again once nothing is pending. */
  private reloadWanted = false;
  protected readonly status = computed(() => {
    if (!this.canEdit()) return this.i18n.t(this.data()?.over ? 'plan.goal.status.over' : 'plan.goal.status.read');
    return this.i18n.t(`plan.goal.status.${this.save.state()}`);
  });
  protected readonly heading = computed(() =>
    this.canEdit() || !this.name()
      ? this.i18n.t('plan.goal.label')
      : this.i18n.t('plan.goal.label.other', { first: this.name() }),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      this.studentId();
      this.epochId();
      untracked(() => void this.load());
    });
  }

  protected value(event: Event): string {
    return (event.target as HTMLTextAreaElement).value;
  }

  protected type(text: string): void {
    this.text.set(text);
    // A goal that is too long is not sent: the earlier goal stays and the error shows.
    if (!this.tooLong()) this.save.touch();
  }

  private wantReload(): void {
    this.reloadWanted = true;
    this.reloadIfIdle();
  }

  private reloadIfIdle(): void {
    if (!this.reloadWanted || this.save.pending) return;
    this.reloadWanted = false;
    void this.load();
  }

  private async load(): Promise<void> {
    if (!this.epochId()) return;
    try {
      const seen = this.save.version;
      const g = await this.api.goal(this.studentId(), this.epochId());
      // A change or a save finished meanwhile: this answer is older than the screen.
      if (seen !== this.save.version) {
        this.wantReload();
        return;
      }
      this.hidden.set(false);
      this.data.set(g);
      // What is typed or in flight is not overwritten by the server's older state.
      if (!this.save.pending && !this.tooLong()) this.text.set(g.goal);
      else {
        // Not filled in: it may hold another person's change, so it is read again once nothing is pending.
        if (!this.tooLong()) this.wantReload();
        if (!this.save.running && !this.tooLong()) void this.save.flush();
      }
    } catch (e) {
      console.warn('the goal did not load', e);
      this.hidden.set(e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED);
    }
  }
}
