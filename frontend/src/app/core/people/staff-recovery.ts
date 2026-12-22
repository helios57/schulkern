import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { StaffRecoveryState } from '../../../gen/schulkern/core/v1/staff';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { EffectLine } from '../../ui/effect-line';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUpCancelled } from '../auth/step-up';
import { I18n, I18nKey } from '../i18n/i18n';
import { zurichDateTime } from './labels';
import { StaffApi } from './staff.api';

/** The longest reason, in characters (staff.MaxReason on the server). */
const REASON_MAX = 500;

/** The refusals the server names, each with the way forward. */
const REFUSALS: Readonly<Record<string, I18nKey>> = {
  not_active: 'people.recovery.error.notActive',
  sole_admin: 'people.recovery.error.soleAdmin',
  no_approver: 'people.recovery.error.noApprover',
  demo: 'people.recovery.error.demo',
  not_open: 'people.recovery.error.notOpen',
  opener: 'people.recovery.self.title',
  self: 'people.recovery.error.self',
};

/**
 * The four-eyes recovery on a staff member's page (board PersonDetail, *vorgang*; slice 5C.2; UJ-11.S3, S40, E2, E41):
 * the form that opens it after a check in person, the open one while it waits, the decision of a school admin who did
 * not open it, and what became of it.
 */
@Component({
  selector: 'sk-staff-recovery',
  imports: [Button, Chip, EffectLine, Field, Icon, Input],
  templateUrl: './staff-recovery.html',
  host: { class: 'sk-staff-flow' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffRecoveryPanel {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(StaffApi);

  readonly userId = input.required<string>();
  readonly name = input.required<string>();
  readonly email = input.required<string>();
  /** Whether the reader is in the view of the school admin, who decides. */
  readonly admin = input(false);
  /** Whether the page is the reader's own: she decides nothing about herself. */
  readonly own = input(false);

  protected readonly states = StaffRecoveryState;
  protected readonly max = REASON_MAX;
  protected readonly checked = signal(false);
  protected readonly reason = signal('');
  protected readonly declineReason = signal('');
  protected readonly missing = signal<'checked' | 'reason' | 'decline' | null>(null);
  protected readonly problem = signal<I18nKey | null>(null);
  protected readonly busy = signal(false);

  protected readonly opened = computed(() => zurichDateTime(this.api.recovery()?.openedAt));
  protected readonly decided = computed(() => zurichDateTime(this.api.recovery()?.decidedAt));
  /** A school admin who did not open it and is not the person decides it. */
  protected readonly decides = computed(() => this.admin() && !this.own() && !this.api.recovery()?.openedByMe);

  private readonly heading = viewChild<ElementRef<HTMLElement>>('heading');

  constructor() {
    const injector = inject(Injector);
    // The button stands at the end of the page, the form at its top: the page goes there, and so does the focus.
    effect(() => {
      if (this.api.form() !== 'recovery') return;
      afterNextRender(
        () => {
          const heading = this.heading()?.nativeElement;
          heading?.scrollIntoView({ block: 'center' });
          heading?.focus({ preventScroll: true });
        },
        { injector },
      );
    });
  }

  protected typed(event: Event): string {
    return (event.target as HTMLInputElement).value;
  }

  protected close(): void {
    this.api.form.set(null);
    this.checked.set(false);
    this.reason.set('');
    this.missing.set(null);
    this.problem.set(null);
  }

  protected async open(event: Event): Promise<void> {
    event.preventDefault();
    if (!this.checked()) return this.missing.set('checked');
    if (this.reason().trim() === '' || [...this.reason().trim()].length > REASON_MAX) return this.missing.set('reason');
    await this.act(async () => {
      await this.api.openRecovery(this.userId(), true, this.reason().trim());
      this.close();
    });
  }

  protected approve(id: string): Promise<void> {
    return this.act(() => this.api.approve(id));
  }

  protected withdraw(id: string): Promise<void> {
    return this.act(() => this.api.withdraw(id));
  }

  protected async decline(id: string): Promise<void> {
    const reason = this.declineReason().trim();
    if (reason === '' || [...reason].length > REASON_MAX) return this.missing.set('decline');
    await this.act(async () => {
      await this.api.decline(id, reason);
      this.declineReason.set('');
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.missing.set(null);
    this.problem.set(null);
    try {
      await run();
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      const known =
        error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION
          ? REFUSALS[error.message]
          : undefined;
      if (!known) console.warn('the recovery command failed', error);
      this.problem.set(known ?? 'people.person.actionFailed');
      // Somebody else decided it or opened it again: the page shows where it stands now.
      if (error instanceof GrpcError && error.message === 'not_open') void this.api.load(this.userId());
    } finally {
      this.busy.set(false);
    }
  }
}
