import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  checkDraft,
  dayMonth,
  draftOf,
  emptyDraft,
  epochToPrepare,
  outsideYear,
  rangeText,
  windowTooEarly,
} from './epochs';

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** Epoch 4 of the seed: 01.03.–23.04.2027. */
const epoch4: Epoch = {
  id: 'e4',
  number: 4,
  dates: {
    firstDay: day(2027, 3, 1),
    lastDay: day(2027, 4, 23),
    enrolmentFirstDay: day(2027, 2, 1),
    enrolmentLastDay: day(2027, 2, 12),
    enrolmentClosesAt: '18:00',
    closingFirstDay: day(2027, 4, 19),
    closingLastDay: day(2027, 4, 23),
  },
  state: EpochState.EPOCH_STATE_PLANNED,
  closingWeekNow: false,
  enrolmentClosed: false,
  overridden: false,
  offeringCount: 0,
  releasedCount: 0,
  yearPlanningOpen: false,
  specialDays: false,
  enrolmentFrom: undefined,
};

/** Epoch 3 of the seed as the form edits it. */
const epoch3 = () => ({
  start: '04.01.2027',
  end: '19.02.2027',
  enFrom: '07.12.2026',
  enTo: '18.12.2026',
  enTime: '18:00',
  clFrom: '15.02.2027',
  clTo: '19.02.2027',
});

// The form of the board Epochs (slice 2A.1; UJ-17.S29, E14, E15).
describe('the epoch form', () => {
  it('opens on the next epoch that has not begun, else on the running one, else on the last', () => {
    const { EPOCH_STATE_DONE: done, EPOCH_STATE_RUNNING: runs, EPOCH_STATE_PLANNED: planned } = EpochState;
    const pick = (...states: EpochState[]) =>
      epochToPrepare(states.map((state, i) => ({ ...epoch4, number: i + 1, state })))?.number;
    expect(pick(done, runs, planned, planned)).toBe(3);
    expect(pick(runs, EpochState.EPOCH_STATE_ENROLMENT_OPEN, planned)).toBe(2);
    expect(pick(done, runs)).toBe(2);
    expect(pick(done, done)).toBe(2);
    expect(pick()).toBeUndefined();
  });

  it('shows ranges as the board does', () => {
    expect(rangeText(day(2026, 10, 5), day(2026, 10, 9))).toBe('05.–09.10.2026');
    expect(rangeText(day(2026, 9, 28), day(2026, 10, 9))).toBe('28.09.–09.10.2026');
    expect(rangeText(day(2026, 12, 21), day(2027, 1, 1))).toBe('21.12.2026–01.01.2027');
    expect(rangeText(undefined, day(2027, 1, 1))).toBe('');
    expect(dayMonth(day(2027, 3, 1))).toBe('01.03.');
    expect(dayMonth(undefined)).toBe('');
    expect(draftOf(epoch4).clTo).toBe('23.04.2027');
    expect(emptyDraft().enTime).toBe('18:00');
  });

  it('sends the dates of a valid draft', () => {
    const c = checkDraft(epoch3(), [epoch4], 'e3');
    expect(c.overlap).toBeNull();
    expect(c.dates?.lastDay).toEqual(day(2027, 2, 19));
  });

  it('warns about an overlap with the days both would run, and still sends', () => {
    const c = checkDraft({ ...epoch3(), end: '05.03.2027' }, [epoch4], 'e3');
    expect(c.overlap).toEqual({ number: 4, range: '01.03.–23.04.2027', from: day(2027, 3, 1), to: day(2027, 3, 5) });
    expect(c.dates).not.toBeNull();
    // The epoch itself never overlaps.
    expect(checkDraft(draftOf(epoch4), [epoch4], 'e4').overlap).toBeNull();
  });

  it('refuses an end before the start, a closing week outside, a window that closes first, missing days', () => {
    const end = checkDraft({ ...epoch3(), end: '01.01.2027' }, [], 'e3');
    expect(end.errEnd).toBe(true);
    expect(end.errClosing).toBe(false);
    expect(end.dates).toBeNull();
    const closing = checkDraft({ ...epoch3(), clFrom: '22.02.2027', clTo: '26.02.2027' }, [], 'e3');
    expect(closing.errClosing).toBe(true);
    expect(closing.dates).toBeNull();
    expect(checkDraft({ ...epoch3(), enTo: '01.12.2026' }, [], 'e3').errEnrol).toBe(true);
    const missing = checkDraft({ ...epoch3(), clTo: '' }, [], 'e3');
    expect(missing.missing).toBe(true);
    expect(missing.dates).toBeNull();
    expect(checkDraft({ ...epoch3(), enTime: '25:00' }, [], 'e3').missing).toBe(true);
  });
});

// UJ-17.S85, E66: a changed date of a school year leaves an epoch outside it, or its window too early (slice 2D.27).
describe('the warnings of an epoch against its school year', () => {
  it('finds an epoch whose days leave the school year', () => {
    expect(outsideYear(epoch4, day(2026, 8, 17), day(2027, 7, 2))).toBe(false);
    expect(outsideYear(epoch4, day(2027, 3, 2), day(2027, 7, 2))).toBe(true);
    expect(outsideYear(epoch4, day(2026, 8, 17), day(2027, 4, 22))).toBe(true);
    expect(outsideYear(epoch4, undefined, undefined)).toBe(false);
  });

  it('finds a window that opens on or before the last day of the running year', () => {
    expect(windowTooEarly(epoch4, day(2027, 2, 1))).toBe(true);
    expect(windowTooEarly(epoch4, day(2027, 1, 31))).toBe(false);
    expect(windowTooEarly(epoch4, undefined)).toBe(false);
  });
});
