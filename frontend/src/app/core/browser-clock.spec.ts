import { deviceNow } from './browser-clock';

describe('deviceNow', () => {
  it('reads the clock of the device', () => {
    vi.useFakeTimers({ now: new Date('2027-01-11T07:00:00Z') });
    try {
      expect(deviceNow().toISOString()).toBe('2027-01-11T07:00:00.000Z');
      vi.advanceTimersByTime(90_000);
      expect(deviceNow().toISOString()).toBe('2027-01-11T07:01:30.000Z');
    } finally {
      vi.useRealTimers();
    }
  });
});
