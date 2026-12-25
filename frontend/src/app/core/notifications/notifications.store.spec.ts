import { Role } from '../../../gen/schulkern/core/v1/session';
import { Notification } from '../../../gen/schulkern/account/v1/account';
import { markRead, when } from './notifications.store';

const entry = (id: string, read: boolean): Notification => ({
  id,
  createdAt: new Date('2027-01-11T07:00:00Z'),
  topic: 'Coach-Wechsel',
  what: 'Coach von Nora: Lukas Meier → Petra Lang',
  by: 'Karin Tobler (Schulleitung)',
  message: '',
  link: '/',
  read,
  button: '',
  view: Role.ROLE_UNSPECIFIED,
});

describe('markRead', () => {
  it('marks the given entries read and keeps the others and the order', () => {
    const items = [entry('a', false), entry('b', false), entry('c', true)];
    const next = markRead(items, ['b', 'c', 'x']);
    expect(next.map((n) => [n.id, n.read])).toEqual([
      ['a', false],
      ['b', true],
      ['c', true],
    ]);
    // Unchanged entries stay the same objects; the input is not changed.
    expect(next[0]).toBe(items[0]);
    expect(next[2]).toBe(items[2]);
    expect(items[1]!.read).toBe(false);
  });
});

describe('when', () => {
  const today = { year: 2027, month: 1, day: 11 };
  it('says today and yesterday by the day in Zurich, not in UTC', () => {
    // 23:30 UTC on the 10th is 00:30 on the 11th in Zurich.
    expect(when(new Date('2027-01-10T23:30:00Z'), today)).toEqual({ day: 'today', date: '11.01.2027', time: '00:30' });
    expect(when(new Date('2027-01-10T13:02:00Z'), today)).toEqual({
      day: 'yesterday',
      date: '10.01.2027',
      time: '14:02',
    });
    expect(when(new Date('2026-12-15T15:40:00Z'), today)).toEqual({ day: 'other', date: '15.12.2026', time: '16:40' });
  });
  it('falls back to the date while today is unknown', () => {
    expect(when(new Date('2027-01-11T07:00:00Z'), undefined)).toEqual({
      day: 'other',
      date: '11.01.2027',
      time: '08:00',
    });
  });
});
