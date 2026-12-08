import { zurichTime } from './zurich-time';

describe('zurichTime', () => {
  it('shows the time of day in Zurich, whatever zone the instant is written in', () => {
    // winter time: UTC+1
    expect(zurichTime('2027-01-11T08:00:00+01:00')).toBe('08:00');
    expect(zurichTime('2027-01-11T13:03:27Z')).toBe('14:03');
    // summer time: UTC+2
    expect(zurichTime('2026-08-17T06:05:00Z')).toBe('08:05');
    // 24 hours, also just after midnight and in the evening
    expect(zurichTime('2027-01-11T23:30:00Z')).toBe('00:30');
    expect(zurichTime('2027-01-11T21:59:59+01:00')).toBe('21:59');
  });
});
