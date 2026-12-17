import { GrpcError, GrpcStatus } from 'nggorpc';
import { isDemoRefusal } from './notification-choice';

describe('the notification choice of a demo session', () => {
  it('knows the demo refusal from every other failure', () => {
    expect(isDemoRefusal(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'demo'))).toBe(true);
    expect(isDemoRefusal(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'plan_confirmed'))).toBe(false);
    expect(isDemoRefusal(new GrpcError(GrpcStatus.INTERNAL, 'demo'))).toBe(false);
    expect(isDemoRefusal(new Error('demo'))).toBe(false);
  });
});
