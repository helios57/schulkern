import { GrpcError, GrpcStatus } from 'nggorpc';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { I18n } from '../../core/i18n/i18n';
import { conferenceRefusal, dayAndTime } from './conference-labels';
import { tabsOf } from './view';

const i18n = { t: (key: string) => key } as unknown as I18n;

describe('the texts of the conferences', () => {
  it('reads a day and why the server refused', () => {
    expect(dayAndTime({ day: { year: 2026, month: 10, day: 7 }, startsAt: '16:00' }, 'de-CH')).toBe(
      'Mittwoch, 07.10.2026, 16:00',
    );
    expect(conferenceRefusal(i18n, new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'begun'))).toBe(
      'comm.conferences.error.begun',
    );
    expect(conferenceRefusal(i18n, new GrpcError(GrpcStatus.INTERNAL, 'internal'))).toBe('comm.error.other');
    expect(conferenceRefusal(i18n, new Error('x'))).toBe('comm.error.other');
  });

  it('has the tabs of the view', () => {
    const paths = (role: Role) => tabsOf(role).map((t) => t.path);
    expect(paths(Role.ROLE_GUARDIAN)).toEqual(['announcements', 'calendar', 'messages', 'conferences', 'phones']);
    expect(paths(Role.ROLE_SECRETARY)).toEqual(['announcements', 'messages', 'conferences', 'consents', 'phones']);
    expect(paths(Role.ROLE_TEACHER)).toEqual(['announcements', 'messages', 'conferences', 'phones']);
    expect(paths(Role.ROLE_STUDENT_OS)).toEqual(['announcements', 'calendar', 'messages']);
    expect(paths(Role.ROLE_FINANCE_ADMIN)).toEqual(['messages']);
  });
});
