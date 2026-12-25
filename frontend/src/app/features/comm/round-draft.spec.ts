import { ConferenceRow, ConferenceStatus } from '../../../gen/schulkern/comm/v1/conference_rounds';
import { daysBefore, newGroup, planDraft, readDraft, readStarts, roundFrom, workOut } from './round-draft';
import { rowGroups } from './round-labels';

describe('the form of the rounds', () => {
  it('works out the beginnings from the first one, the length, the pause and how many', () => {
    expect(workOut('08:00', 20, 5, 4)).toBe('08:00, 08:25, 08:50, 09:15');
    expect(workOut('08.00', 35, 5, 2)).toBe('08:00, 08:40');
    for (const [first, minutes, pause, n] of [
      ['', 20, 5, 3],
      ['08:00', NaN, 5, 3],
      ['08:00', 20, -1, 3],
      ['08:00', 20, 5, 0],
      ['22:00', 60, 0, 3],
    ] as const)
      expect(workOut(first, minutes, pause, n)).toBe('');
  });

  it('reads the times as they are typed, in order, and says when one is none', () => {
    expect(readStarts('09:15, 08:00;8.25')).toEqual(['08:00', '08:25', '09:15']);
    expect(readStarts('08:00, acht')).toBeUndefined();
    expect(readStarts('  ')).toBeUndefined();
  });

  it('counts the deadline back over the end of a month', () => {
    expect(daysBefore({ year: 2026, month: 11, day: 4 }, 14)).toEqual({ year: 2026, month: 10, day: 21 });
  });

  it('names the first thing that is wrong, and sends no assignment for a voluntary conference', () => {
    const plan = planDraft();
    expect(readDraft(plan).error).toBe('rounds.error.name');
    const named = { ...plan, name: '1. Gespräch' };
    expect(readDraft(named).error).toBe('rounds.error.starts');
    const group = { ...newGroup(), starts: '08:00', forAll: false, assign: true };
    const good = readDraft({ ...named, groups: [group] });
    expect(good.error).toBeUndefined();
    expect(good.groups[0]!.settings).toMatchObject({ forAll: false, assign: false, deadlineDays: 14, remindDays: 3 });
    expect(readDraft({ ...named, groups: [{ ...group, minutes: '4' }] }).error).toBe('rounds.error.minutes');
    expect(readDraft({ ...named, groups: [{ ...group, remindDays: '' }] }).error).toBe('rounds.error.days');
    const round = roundFrom({ planId: 'p', version: 3n, name: 'Runde', groups: [good.groups[0]!.settings!] });
    expect([round.what, round.id, round.version]).toEqual(['round', '', 0n]);
    expect(readDraft(round).error).toBe('rounds.error.date');
    const dated = { ...round, groups: [{ ...round.groups[0]!, dateId: 'd', deadline: '31.02.2026' }] };
    expect(readDraft(dated).error).toBe('rounds.error.deadline');
  });
});

describe('the list of a round', () => {
  const row = (studentName: string, ...team: string[]) =>
    ConferenceRow.create({
      studentName,
      status: ConferenceStatus.CONFERENCE_STATUS_BOOKED,
      team: team.map((name) => ({ userId: name, name })),
    });
  const rows = [row('Leo', 'Lukas', 'Claudia'), row('Mael', 'Lukas'), row('Anna', 'Lukas', 'Claudia'), row('Tim')];
  const shown = (byPerson: boolean, userId = '') =>
    rowGroups(rows, byPerson, userId).map((g) => `${g.name}: ${g.rows.map((r) => r.studentName).join(' ')}`);

  it('stands by team, and by person with every conference of hers', () => {
    expect(shown(false)).toEqual([': Tim', 'Lukas: Mael', 'Lukas, Claudia: Leo Anna']);
    expect(shown(true)).toEqual([': Tim', 'Claudia: Leo Anna', 'Lukas: Leo Mael Anna']);
    expect(shown(true, 'Claudia')).toEqual([': Tim', 'Claudia: Leo Anna']);
  });
});
