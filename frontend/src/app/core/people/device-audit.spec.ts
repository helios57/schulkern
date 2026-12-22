import { deviceChange } from './device-audit';

describe('deviceChange', () => {
  const i18n = {
    t: (key: string, params?: object) => key.replace('people.trail.change.', '') + JSON.stringify(params),
  };
  const of = (action: string, before: string, after: string, field = '') =>
    deviceChange(i18n, { action, field, before, after });

  it('names the device and the days, and leaves every other entry alone', () => {
    expect(of('DEVICE_PAIRED', '', 'Küche; gross; kitchen')).toBe('devicePaired{"name":"Küche; gross"}');
    expect(of('DEVICE_REVOKED', 'Küchentablet; kitchen', '')).toBe('deviceRevoked{"name":"Küchentablet"}');
    expect(of('DEVICE_DAYS_CHANGED', '90', '30')).toBe('deviceDays{"before":"90","after":"30"}');
    expect(of('DEVICE_DAYS_CHANGED', '15', '20', 'device_person_minutes')).toBe(
      'deviceMinutes{"before":"15","after":"20"}',
    );
    expect(of('DEVICE_EXPIRED', 'Küchentablet; kitchen', '')).toBe('deviceExpired{"name":"Küchentablet"}');
    expect(of('ROLES_CHANGED', '', '')).toBeUndefined();
  });
});
