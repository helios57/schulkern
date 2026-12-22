import { GrpcError, GrpcStatus } from 'nggorpc';
import { AuthError } from './auth.service';
import { STEP_UP_REQUIRED, StepUp, StepUpCancelled, needsStepUp } from './step-up';

describe('StepUp', () => {
  const required = () => new GrpcError(GrpcStatus.FAILED_PRECONDITION, STEP_UP_REQUIRED);
  /** Lets the pending promise callbacks run (no timers). */
  const settle = async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  };

  it('knows the answer of a stale second factor from other refusals', () => {
    expect(needsStepUp(required())).toBe(true);
    expect(needsStepUp(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'last_admin'))).toBe(false);
    expect(needsStepUp(new GrpcError(GrpcStatus.PERMISSION_DENIED, STEP_UP_REQUIRED))).toBe(false);
    expect(needsStepUp(new Error(STEP_UP_REQUIRED))).toBe(false);
    // The requests under /auth/ (passkeys, the authenticator app beside one) ask the same way.
    expect(needsStepUp(new AuthError('STEP_UP_REQUIRED', 'again'))).toBe(true);
    expect(needsStepUp(new AuthError('UNAVAILABLE', 'down'))).toBe(false);
  });

  it('runs a command that needs no step-up once, without a prompt', async () => {
    const stepUp = new StepUp();
    const calls: string[] = [];
    await expect(stepUp.run(async () => calls.push('sent'), 'shell.stepUp.action.roles')).resolves.toBe(1);
    expect(calls).toEqual(['sent']);
    expect(stepUp.prompt()).toBeNull();
  });

  it('asks for the second factor and sends the very same request again (UJ-11.S2)', async () => {
    const stepUp = new StepUp();
    const request = { idempotencyKey: 'k-1' };
    const sent: object[] = [];
    const result = stepUp.run(async () => {
      sent.push(request);
      if (sent.length === 1) throw required();
      return 'saved';
    }, 'shell.stepUp.action.roles');
    await settle();
    expect(stepUp.prompt()?.action).toBe('shell.stepUp.action.roles');
    stepUp.prompt()!.confirmed();
    await expect(result).resolves.toBe('saved');
    expect(sent).toEqual([request, request]);
    expect(sent[0]).toBe(sent[1]);
    expect(stepUp.prompt()).toBeNull();
  });

  it('Abbrechen rejects with StepUpCancelled and sends nothing more (UJ-11.E12)', async () => {
    const stepUp = new StepUp();
    let sent = 0;
    const result = stepUp.run(async () => {
      sent++;
      throw required();
    }, 'shell.stepUp.action.signOutAll');
    await settle();
    expect(stepUp.prompt()).not.toBeNull();
    stepUp.prompt()!.cancelled();
    await expect(result).rejects.toBeInstanceOf(StepUpCancelled);
    expect(sent).toBe(1);
  });

  it('passes every other failure on', async () => {
    const stepUp = new StepUp();
    const refused = new GrpcError(GrpcStatus.PERMISSION_DENIED, 'not_admin');
    await expect(
      stepUp.run(async () => {
        throw refused;
      }, 'shell.stepUp.action.roles'),
    ).rejects.toBe(refused);
    expect(stepUp.prompt()).toBeNull();
  });
});
