import { describe, expect, it } from 'vitest';
import { CompletionRow, CompletionStatus, GoalLevel } from '../../../../gen/schulkern/epochs/v1/completions';
import { carryLevels, dayOf, draftOf, goalsProblem, isoOf, percentOf, recorded } from './completion';

const row = (p: Partial<CompletionRow>): CompletionRow => ({
  studentId: 's',
  name: 'Lara Wenger',
  className: 'OS 7/8',
  status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
  comment: '',
  testsPercent: undefined,
  assignmentsPercent: undefined,
  lateReason: '',
  recordedByName: '',
  recordedOn: undefined,
  assessedOn: undefined,
  requiredPercent: undefined,
  retakeOn: undefined,
  retakePercent: undefined,
  goals: [],
  enrolmentId: 'e',
  individual: false,
  goalsOpen: true,
  ...p,
});

describe('completion', () => {
  it('reads a percent as typed: none, digits or something else', () => {
    expect(percentOf('')).toBeUndefined();
    expect(percentOf('  ')).toBeUndefined();
    expect(percentOf(' 80 ')).toBe(80);
    expect(percentOf('120')).toBe(120);
    expect(percentOf('8x')).toBeNaN();
    expect(percentOf('-5')).toBeNaN();
  });

  it('draws the draft of a saved row, clean and with the sheet closed unless asked', () => {
    const d = draftOf(
      row({
        status: CompletionStatus.COMPLETION_STATUS_COMPLETED,
        comment: 'Sauber',
        testsPercent: 80,
        assignmentsPercent: 0,
      }),
    );
    expect(d).toEqual({
      status: 1,
      comment: 'Sauber',
      tests: '80',
      tasks: '0',
      assessed: '',
      required: '',
      retakeOn: '',
      retakePct: '',
      levels: [],
      dirty: false,
      sheet: false,
    });
    expect(draftOf(row({}), true).sheet).toBe(true);
  });

  it('pre-fills Verlangt with the pass mark until the sheet is saved, then keeps what was saved', () => {
    expect(draftOf(row({}), false, 60).required).toBe('60');
    expect(draftOf(row({ status: CompletionStatus.COMPLETION_STATUS_COMPLETED }), false, 60).required).toBe('');
    expect(
      draftOf(row({ status: CompletionStatus.COMPLETION_STATUS_COMPLETED, requiredPercent: 50 }), false, 60).required,
    ).toBe('50');
  });

  it('carries the dates and the ratings of a saved sheet', () => {
    const d = draftOf(
      row({
        assessedOn: { year: 2026, month: 12, day: 15 },
        retakeOn: { year: 2026, month: 12, day: 17 },
        retakePercent: 70,
        goals: [
          { text: 'Sägen', level: 3, selfLevel: 0 },
          { text: 'Planen', level: 0, selfLevel: 0 },
        ],
      }),
    );
    expect([d.assessed, d.retakeOn, d.retakePct, d.levels]).toEqual(['2026-12-15', '2026-12-17', '70', [3, 0]]);
  });

  it('reads and writes a day as an ISO text', () => {
    expect(isoOf(undefined)).toBe('');
    expect(isoOf({ year: 2026, month: 1, day: 5 })).toBe('2026-01-05');
    expect(dayOf('2026-01-05')).toEqual({ year: 2026, month: 1, day: 5 });
    expect(dayOf('')).toBeUndefined();
    expect(dayOf('5.1.2026')).toBeUndefined();
  });

  it('counts the participants with a saved completion', () => {
    expect(
      recorded([
        row({ status: CompletionStatus.COMPLETION_STATUS_COMPLETED }),
        row({ status: CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED }),
        row({}),
      ]),
    ).toBe(2);
  });

  it('finds the first problem of the typed goals: more than 15 lines, or one line of more than 200 characters', () => {
    const fifteen = Array.from({ length: 15 }, (_, i) => `Ziel ${i + 1}`);
    expect(goalsProblem(fifteen)).toBeUndefined();
    expect(goalsProblem([...fifteen, 'Ziel 16'])).toEqual({ code: 'count' });
    // Blank lines are dropped by the server and do not count.
    expect(goalsProblem([...fifteen, '', '  '])).toBeUndefined();
    expect(goalsProblem(['a', 'ä'.repeat(200)])).toBeUndefined();
    expect(goalsProblem(['a', ' ' + 'ä'.repeat(201) + ' '])).toEqual({ code: 'length', line: 1 });
    // The count is judged first.
    expect(goalsProblem([...fifteen, 'ä'.repeat(201)])).toEqual({ code: 'count' });
  });

  it('moves the typed ratings to goals worded the same, and leaves a new goal unrated', () => {
    const good = GoalLevel.GOAL_LEVEL_GOOD;
    const very = GoalLevel.GOAL_LEVEL_VERY_GOOD;
    expect(carryLevels([very, good, 0], ['Sägen', 'Messen', 'Planen'], ['Planen', 'Neu', 'Sägen'])).toEqual([
      0,
      0,
      very,
    ]);
    expect(carryLevels([good], ['Sägen'], ['Sägen', 'Sägen'])).toEqual([good, 0]);
    expect(carryLevels([], ['Sägen'], ['Sägen'])).toEqual([0]);
  });
});
