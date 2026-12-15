import { OverrideRequest, OverrideStatus, OwnerRole } from '../../../gen/schulkern/core/v1/override';
import type { I18n } from '../i18n/i18n';
import { effectText, isOpen, kindText, ownerText, warningText, whatText } from './request';

const i18n = {
  t: (key: string, params?: object) => (params ? `${key}${JSON.stringify(params)}` : key),
} as unknown as I18n;

const request = (change: Partial<OverrideRequest> = {}): OverrideRequest =>
  OverrideRequest.fromPartial({
    id: 'r1',
    kind: 'epochs.withdraw',
    status: OverrideStatus.OVERRIDE_STATUS_PENDING,
    requesterName: 'Reto Wyss',
    studentName: 'Mael Wyss',
    subject: 'Werken',
    countBefore: 9,
    countAfter: 8,
    ...change,
  });

describe('the texts of a request', () => {
  it('says what each kind asks for', () => {
    const params = '{"requester":"Reto Wyss","student":"Mael Wyss","module":"Werken"}';
    expect(whatText(i18n, request())).toBe(`requests.what.withdraw${params}`);
    expect(whatText(i18n, request({ kind: 'epochs.enrol_over_maximum' }))).toBe(`requests.what.over${params}`);
    expect(whatText(i18n, request({ kind: 'epochs.cancel_offering' }))).toBe(`requests.what.cancel${params}`);
    expect(whatText(i18n, request({ kind: 'later.kind' }))).toBe(`requests.what.unknown${params}`);
  });

  it('does not name a student twice when she asks for herself', () => {
    expect(whatText(i18n, request({ self: true }))).toContain('requests.what.withdrawSelf');
  });

  it('names the kind, the owner and the warnings', () => {
    expect(kindText(i18n, request())).toBe('requests.kind.withdraw');
    expect(kindText(i18n, request({ kind: 'epochs.enrol_over_maximum' }))).toBe('requests.kind.over');
    expect(kindText(i18n, request({ kind: 'epochs.cancel_offering' }))).toBe('requests.kind.cancel');
    expect(warningText(i18n, 'HAS_ENROLMENTS')).toBe('requests.warn.HAS_ENROLMENTS');
    expect(ownerText(i18n, OwnerRole.OWNER_ROLE_COACH, ['Lukas Meier'])).toBe(
      'requests.owner.coach{"name":"Lukas Meier"}',
    );
    expect(ownerText(i18n, OwnerRole.OWNER_ROLE_TEACHER, ['A', 'B'])).toBe('requests.owner.teacher{"name":"A, B"}');
    expect(ownerText(i18n, OwnerRole.OWNER_ROLE_UNSPECIFIED, [])).toBe('requests.owner.admin');
    expect(warningText(i18n, 'WINDOW_CLOSED')).toBe('requests.warn.WINDOW_CLOSED');
    expect(warningText(i18n, 'CAPACITY')).toBe('requests.warn.CAPACITY');
    expect(warningText(i18n, 'LATER')).toBe('LATER');
  });

  it('shows what an open request changes and nothing for a decided one or a request without a change', () => {
    expect(effectText(i18n, request())).toBe('requests.effect{"module":"Werken","before":9,"after":8}');
    expect(effectText(i18n, request({ countAfter: 9 }))).toBe('');
    expect(effectText(i18n, request({ status: OverrideStatus.OVERRIDE_STATUS_APPROVED }))).toBe('');
    expect(isOpen(request())).toBe(true);
    expect(isOpen(request({ status: OverrideStatus.OVERRIDE_STATUS_DECLINED }))).toBe(false);
  });
});
