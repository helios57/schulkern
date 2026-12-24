import { OverrideRequest, OverrideStatus, OwnerRole } from '../../../gen/schulkern/core/v1/override';
import type { I18n } from '../i18n/i18n';
import {
  absentText,
  daysText,
  effectText,
  factsText,
  freeText,
  grouped,
  isOpen,
  kindText,
  ownerText,
  sameDays,
  siblings,
  silent,
  warningText,
  whatText,
} from './request';

const i18n = {
  t: (key: string, params?: object) => (params ? `${key}${JSON.stringify(params)}` : key),
  locale: () => 'de-CH',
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

  it('names the days of an absence and what its owner has to know', () => {
    const past = request({
      kind: 'absences.past',
      subject: '2026-11-16|2026-11-16|PM',
      facts: ['ILLNESS', '', 'Fieber'],
    });
    expect(whatText(i18n, past)).toContain('"module":"Mo, 16.11.2026, requests.part.PM"');
    expect(factsText(i18n, past)).toBe('requests.reason.ILLNESS · «Fieber»');
    expect(silent(past)).toBe(false);
    expect(daysText(i18n, '2026-11-15|2026-11-20|DAY')).toContain('{"first":"So, 15.11.2026","last":"Fr, 20.11.2026"}');
    const banned = request({
      kind: 'absences.restricted',
      subject: '2026-11-17|2026-11-17|AM',
      facts: ['', 'Zahnarzt', ''],
    });
    expect(whatText(i18n, banned)).toContain('requests.what.restricted');
    expect(kindText(i18n, banned)).toBe('requests.kind.restricted');
    expect(kindText(i18n, past)).toBe('requests.kind.absence');
    expect(factsText(i18n, banned)).toBe('Zahnarzt');
    expect(silent(banned)).toBe(true);
    expect(factsText(i18n, request())).toBe('');
    expect(ownerText(i18n, OwnerRole.OWNER_ROLE_OFFICE, ['Andrea Brunner'])).toBe(
      'requests.owner.office{"name":"Andrea Brunner"}',
    );
  });

  it('puts the reports of one child side by side and names those about the same days', () => {
    const report = (id: string, studentId: string, subject: string, change: Partial<OverrideRequest> = {}) =>
      request({ id, studentId, subject, kind: 'absences.past', facts: ['', '', '', ''], ...change });
    const reto = report('reto', 'mael', '2026-11-12|2026-11-16|DAY');
    const leo = report('leo', 'leo', '2026-11-16|2026-11-16|DAY');
    const other = request({ id: 'other', studentId: 'mael' });
    const am = report('am', 'mael', '2026-11-13|2026-11-13|AM', { facts: ['', '', '', '2026-11-13|2026-11-13|AM'] });
    const pm = report('pm', 'mael', '2026-11-13|2026-11-13|PM', { kind: 'absences.restricted' });
    const list = [reto, leo, other, am, pm];
    expect(grouped(list).map((r) => r.id)).toEqual(['reto', 'am', 'pm', 'leo', 'other']);
    expect(sameDays(list, reto).map((r) => r.id)).toEqual(['am', 'pm']);
    expect(sameDays(list, am).map((r) => r.id)).toEqual(['reto']);
    expect(siblings(list, am).map((r) => r.id)).toEqual(['reto', 'pm']);
    expect(siblings(list, other)).toEqual([]);
    expect(absentText(i18n, am)).toBe('Fr, 13.11.2026, requests.part.AM');
    expect(absentText(i18n, reto)).toBe('');
    const free = report('free', 'mael', '2026-11-12|2026-11-13|DAY', {
      facts: ['', '', '', '', '2026-11-12|2026-11-12|DAY'],
    });
    expect(freeText(i18n, free)).toBe('Do, 12.11.2026, requests.part.DAY');
    expect(freeText(i18n, am)).toBe('');
    const done = { ...am, status: OverrideStatus.OVERRIDE_STATUS_APPROVED };
    expect(absentText(i18n, done)).toBe('');
    expect(sameDays([reto, done], done)).toEqual([]);
    expect(sameDays([reto, done], reto)).toEqual([]);
    expect(grouped([done, reto])).toEqual([done, reto]);
  });
});
