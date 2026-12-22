import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus, GetWeekGridResponse, GridWindow, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { PlanModel, swapOf } from './plan';

// What a pick says before it is saved (UJ-15.E14, E20, E63, E64): the same rule as the server's Enrol (TestUndo_bringsThePlanBackAsItWas,
// TestPick_overAWholeYearSeries). Monday has W4 13:30–14:30, W5 14:45–15:45 and an extra window 17:00–18:30.

const CONFIRMED = EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED;
const PENDING = EnrolmentStatus.ENROLMENT_STATUS_PENDING;
const WAITLISTED = EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED;
const STARTS: Record<number, string> = { 4: '13:30', 5: '14:45' };
const ENDS: Record<number, string> = { 4: '14:30', 5: '15:45' };

const at = (id: string, first: number, last: number, wholeYear = false, gridId = 'own') =>
  Offering.fromPartial({
    ...{ id, moduleTitle: id, startsAt: STARTS[first], endsAt: ENDS[last], series: { wholeYear } },
    fields: { gridId, weekday: 1, firstWindow: first, lastWindow: last },
  });
const own = (id: string, startsAt: string, endsAt: string) =>
  Offering.fromPartial({
    ...{ id, moduleTitle: id, startsAt, endsAt },
    fields: { gridId: 'own', weekday: 1, ownStart: startsAt, ownEnd: endsAt },
  });
const offerings = [
  at('w4', 4, 4),
  at('w4b', 4, 4),
  at('w4c', 4, 4),
  at('w5', 5, 5),
  at('w5other', 5, 5, false, 'other'),
  at('long', 4, 5),
  at('year4', 4, 4, true),
  at('year5', 5, 5, true),
  own('early', '17:00', '17:45'),
  own('late', '17:45', '18:30'),
  own('evening', '17:00', '18:30'),
];

describe('what a pick does to the plan', () => {
  for (const [name, held, pick, goes, stays, more] of [
    ['an empty window', ['w5'], 'w4', [], [], {}],
    ['one choice', ['w4'], 'w4b', ['w4'], [], {}],
    ['one that waits', ['w4:p'], 'w4b', ['w4'], [], {}],
    ['one on the waitlist', ['w4:w'], 'w4b', ['w4'], [], {}],
    ['one over two windows', ['long'], 'w4', ['long'], [], {}],
    ['two choices', ['w4', 'w4b:p'], 'w4c', [], ['w4', 'w4b'], {}],
    ['a pick over two windows, one choice', ['w4'], 'long', ['w4'], [], {}],
    ['a pick over two windows, one in each', ['w4', 'w5'], 'long', ['w4', 'w5'], [], {}],
    ['a pick over two windows, only the second held', ['w5'], 'long', ['w5'], [], {}],
    ['a pick over two windows, two in the first', ['w4', 'w4b:p', 'w5'], 'long', ['w5'], ['w4', 'w4b'], {}],
    ['a pick over two windows, another grid in the second', ['w4', 'w5other'], 'long', ['w4'], ['w5other'], {}],
    ['a series in the first window', ['year4', 'w5'], 'long', ['w5'], ['year4'], { series: true }],
    ['a series in the second window', ['w4', 'year5'], 'long', ['w4'], ['year5'], { series: true }],
    ['a series over a normal one', ['w4'], 'year4', [], ['w4'], { series: true }],
    ['a self module in the window', ['w4'], 'w4b', [], ['w4'], { self: true }],
    ['one choice after the window', ['w4'], 'w4b', [], ['w4'], { closed: true }],
    ['one that waits after the window', ['w4:p'], 'w4b', ['w4'], [], { closed: true }],
    ['modules that follow each other', ['early'], 'late', [], [], { extra: true }],
    ['one that overlaps in the extra window', ['early'], 'evening', ['early'], [], { extra: true }],
    ['one over both', ['early', 'late'], 'evening', [], ['early', 'late'], { extra: true }],
  ] as [
    string,
    string[],
    string,
    string[],
    string[],
    { series?: boolean; self?: boolean; closed?: boolean; extra?: boolean },
  ][])
    it(name, () => {
      const state: Record<string, EnrolmentStatus> = { p: PENDING, w: WAITLISTED };
      const model = new PlanModel(
        GetWeekGridResponse.fromPartial({
          windows: [4, 5].map((position) =>
            GridWindow.fromPartial({
              ...{ weekday: 1, position, row: position },
              startsAt: STARTS[position],
              endsAt: ENDS[position],
            }),
          ),
          extraWindows: [GridWindow.fromPartial({ weekday: 1, row: 6, startsAt: '17:00', endsAt: '18:30' })],
          offerings,
        }),
        Plan.fromPartial({
          enrolments: held.map((h) => {
            const [id, s] = h.split(':');
            return { id: `e-${id}`, offeringId: id, status: s ? state[s] : CONFIRMED };
          }),
          selfModules: more.self
            ? [
                SelfModule.fromPartial({
                  ...{ id: 'self', startsAt: '13:30', endsAt: '14:30' },
                  state: SelfModuleState.SELF_MODULE_STATE_APPROVED,
                  fields: { title: 'Eigenes', weekday: 1 },
                }),
              ]
            : [],
        }),
      );
      const day = model.cells(1);
      const swap = swapOf(
        day,
        day[more.extra ? 2 : 0],
        offerings.find((o) => o.id === pick)!,
        !!more.closed,
      );
      expect(swap.goes.map((h) => h.offering.id)).toEqual(goes);
      expect(swap.held.map((h) => h.offering.id).sort()).toEqual([...stays].sort());
      expect(swap.selfs).toHaveLength(more.self ? 1 : 0);
      expect(swap.series).toBe(!!more.series);
    });
});
