import { describe, expect, it } from 'vitest';
import { coachMessage } from './coach-message';

// REQ-CUST-ACAD-085 (UJ-02.S103): the way to the coach is there only where the school has messages and the student a coach.
describe('the message to the coach', () => {
  const with_ = (...features: string[]) => ({ features: () => features }) as Parameters<typeof coachMessage>[0];

  it('names the child and the coach, and for a student herself only the coach', () => {
    expect(coachMessage(with_('epochs', 'comm'), 'leo', 'lukas')).toEqual({
      link: '/post/messages/new',
      params: { student: 'leo', to: 'lukas' },
    });
    expect(coachMessage(with_('comm'), '', 'lukas')!.params).toEqual({ to: 'lukas' });
  });

  it('is not there without the messages or without a coach', () => {
    expect(coachMessage(with_('epochs'), 'leo', 'lukas')).toBeUndefined();
    expect(coachMessage(with_('comm'), 'leo', '')).toBeUndefined();
  });
});
