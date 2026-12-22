import { Injectable, computed, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  CompleteStaffHandoverRequest,
  PlanStaffExitRequest,
  PlanStaffExitResponse,
  PreviewStaffExitResponse,
  StaffExit,
  StaffExitState,
  StaffRecovery,
  StaffRecoveryState,
  StaffServiceDefinition,
} from '../../../gen/schulkern/core/v1/staff';
import { StepUp } from '../auth/step-up';

/**
 * What is under way for the staff member on the person page (StaffService, milestone 5C): her recovery after she lost
 * every second factor (UJ-11.S3, S40, E2, E41), and her exit (UJ-11.S4, S41, E40). The page provides it and loads it again when the people change (live).
 */
@Injectable()
export class StaffApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = StaffServiceDefinition;
  private readonly stepUp = inject(StepUp);
  private latest = 0;
  private shown = '';

  readonly recovery = signal<StaffRecovery | null>(null);
  readonly exit = signal<StaffExit | null>(null);
  /** The form that is open above the page's cards. */
  readonly form = signal<'recovery' | 'exit' | null>(null);
  readonly recoveryOpen = computed(() => this.recovery()?.state === StaffRecoveryState.STAFF_RECOVERY_STATE_OPEN);

  readonly exitPlanned = computed(() => this.exit()?.state === StaffExitState.STAFF_EXIT_STATE_PLANNED);

  /** Reads what is under way; the answer of an older call never replaces a newer one's. */
  async load(userId: string): Promise<void> {
    if (userId !== this.shown) this.clear();
    this.shown = userId;
    const call = ++this.latest;
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getStaffStanding, { userId }),
    );
    if (call !== this.latest) return;
    this.recovery.set(answer.recovery ?? null);
    this.exit.set(answer.exit ?? null);
  }

  /** Another person is shown: nothing of the one before stays. */
  clear(): void {
    this.latest++;
    this.shown = '';
    this.recovery.set(null);
    this.exit.set(null);
    this.form.set(null);
  }

  /** Eröffnen: a sensitive action, with the step-up. */
  async openRecovery(userId: string, checkedInPerson: boolean, reason: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), userId, checkedInPerson, reason };
    const answer = await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.openStaffRecovery, request)),
      'shell.stepUp.action.recoveryOpen',
    );
    this.recovery.set(answer.recovery ?? null);
    this.form.set(null);
  }

  /** Zurückziehen: the opener takes her own back. */
  async withdraw(recoveryId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), recoveryId };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.withdrawStaffRecovery, request));
    this.recovery.set(null);
  }

  /** Bewilligen: a sensitive action, with the step-up. */
  async approve(recoveryId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), recoveryId };
    const answer = await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.approveStaffRecovery, request)),
      'shell.stepUp.action.recovery',
    );
    this.recovery.set(answer.recovery ?? null);
  }

  async decline(recoveryId: string, reason: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), recoveryId, reason };
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.declineStaffRecovery, request),
    );
    this.recovery.set(answer.recovery ?? null);
  }

  /** What an exit on the day would do; nothing is stored. */
  previewExit(userId: string, lastDay: LocalDate): Promise<PreviewStaffExitResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.previewStaffExit, { userId, lastDay }),
    );
  }

  /** Plans or changes the exit, with the step-up; an answer with warnings has stored nothing. */
  async planExit(plan: Omit<PlanStaffExitRequest, 'idempotencyKey'>): Promise<PlanStaffExitResponse> {
    const request = { ...plan, idempotencyKey: crypto.randomUUID() };
    const answer = await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.planStaffExit, request)),
      'shell.stepUp.action.exit',
    );
    if (answer.warnings.length === 0) {
      this.exit.set(answer.exit ?? null);
      this.form.set(null);
    }
    return answer;
  }

  /**
   * Übergeben, with the step-up: what is still open goes to the one named; what she cannot take stays open. An answer with warnings
   * has handed over nothing.
   */
  async completeHandover(handover: Omit<CompleteStaffHandoverRequest, 'idempotencyKey'>): Promise<string[]> {
    const request = { ...handover, idempotencyKey: crypto.randomUUID() };
    const answer = await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.completeStaffHandover, request)),
      'shell.stepUp.action.handover',
    );
    if (answer.warnings.length === 0) this.exit.set(answer.exit ?? null);
    return answer.warnings;
  }

  /** Austritt aufheben, with the step-up. */
  async liftExit(userId: string, version: bigint): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), userId, version };
    await this.stepUp.run(
      () => firstValueFrom(this.transport.request(this.service, this.service.methods.liftStaffExit, request)),
      'shell.stepUp.action.exitLift',
    );
    this.exit.set(null);
  }
}
