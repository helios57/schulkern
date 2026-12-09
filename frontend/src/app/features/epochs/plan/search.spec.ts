import { describe, expect, it } from 'vitest';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { EnrolmentStatus, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { DEFAULT_FILTERS, enrolmentOf, filterParams, isFiltered, parseFilters, setParams, toRequest } from './search';

const from = (q: Record<string, string>) => parseFilters((k) => q[k] ?? null);

describe('search filters', () => {
  it('reads the default from an empty address', () => {
    expect(from({})).toEqual(DEFAULT_FILTERS);
  });

  it('round-trips through the address and writes only what differs from the default', () => {
    const f = {
      q: 'holz',
      subject: 'Werken',
      day: '2' as const,
      kind: ModuleKind.MODULE_KIND_GUIDED_TASKS,
      free: false,
      places: true,
      epoch: 'e3',
    };
    expect(setParams(f)).toEqual({
      q: 'holz',
      subject: 'Werken',
      day: '2',
      kind: '2',
      free: '0',
      places: '1',
      epoch: 'e3',
    });
    expect(from(setParams(f))).toEqual(f);
    expect(setParams(DEFAULT_FILTERS)).toEqual({});
    expect(filterParams(DEFAULT_FILTERS)['free']).toBeNull();
  });

  it('ignores values it cannot read', () => {
    expect(from({ day: '9', kind: '77' })).toEqual(DEFAULT_FILTERS);
  });

  it('builds the call: a weekday, or the offerings without a fixed time', () => {
    expect(toRequest({ ...DEFAULT_FILTERS, day: '4' })).toMatchObject({ weekday: 4, noFixedTime: false });
    expect(toRequest({ ...DEFAULT_FILTERS, day: 'none' })).toMatchObject({ weekday: 0, noFixedTime: true });
    expect(toRequest(DEFAULT_FILTERS)).toMatchObject({ onlyFreeWindows: true, onlyWithPlaces: false });
  });

  it('tells a filtered list from the plain one', () => {
    expect(isFiltered(DEFAULT_FILTERS)).toBe(true); // free windows is on by default
    expect(isFiltered({ ...DEFAULT_FILTERS, free: false })).toBe(false);
    expect(isFiltered({ ...DEFAULT_FILTERS, free: false, q: '  ' })).toBe(false);
    expect(isFiltered({ ...DEFAULT_FILTERS, free: false, places: true })).toBe(true);
  });

  it('finds the enrolment of an offering, not a cancelled one', () => {
    const plan = {
      enrolments: [
        { id: 'a', offeringId: 'x', status: EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, warnings: [] },
        { id: 'b', offeringId: 'y', status: EnrolmentStatus.ENROLMENT_STATUS_CANCELLED, warnings: [] },
      ],
    } as unknown as Plan;
    expect(enrolmentOf(plan, 'x')?.id).toBe('a');
    expect(enrolmentOf(plan, 'y')).toBeUndefined();
    expect(enrolmentOf(undefined, 'x')).toBeUndefined();
  });
});
