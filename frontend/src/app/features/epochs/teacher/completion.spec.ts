import { describe, expect, it } from 'vitest';
import { CompletionRow, CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import { draftOf, percentOf, recorded } from './completion';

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
    expect(d).toEqual({ status: 1, comment: 'Sauber', tests: '80', tasks: '0', dirty: false, sheet: false });
    expect(draftOf(row({}), true).sheet).toBe(true);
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
});
