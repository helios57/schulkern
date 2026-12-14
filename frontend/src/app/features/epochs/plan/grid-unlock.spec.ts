import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { unlockFailure } from './grid-unlock';

describe('the refusals of an unlock', () => {
  const refused = (message: string) => new GrpcError(GrpcStatus.FAILED_PRECONDITION, message);

  it('names the way forward for each precondition', () => {
    expect(unlockFailure(refused('grid_not_unlockable'))).toBe('plan.unlock.notUnlockable');
    expect(unlockFailure(refused('unlock_same'))).toBe('plan.unlock.same');
    expect(unlockFailure(refused('year_over'))).toBe('plan.unlock.yearOver');
  });

  it('says that it did not work for anything else', () => {
    expect(unlockFailure(refused('plan_confirmed'))).toBe('plan.unlock.failed');
    expect(unlockFailure(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'))).toBe('plan.unlock.failed');
    expect(unlockFailure(new Error('network'))).toBe('plan.unlock.failed');
  });
});
