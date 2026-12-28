import { describe, expect, it } from 'vitest';
import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { epochGroups } from './module-catalog';

const epoch = (number: number, state: EpochState) => Epoch.fromPartial({ id: `e${number}`, number, state });
const offering = (id: string, epochId: string, status = OfferingStatus.OFFERING_STATUS_RELEASED) =>
  Offering.fromPartial({ id, moduleId: 'm', status, fields: { epochId } });
const link = (offeringId: string, epochNumber: number) =>
  OfferingLink.fromPartial({ offeringId, moduleId: 'm', epochNumber, teacherNames: ['Ruth Ammann'] });
const { EPOCH_STATE_DONE: DONE, EPOCH_STATE_RUNNING: RUNNING, EPOCH_STATE_PLANNED: PLANNED } = EpochState;

// REQ-CUST-ACAD-106 (UJ-14.S45): a module's offerings by epoch, only the running one open.
describe('the offerings of a module by epoch', () => {
  const offerings = [
    offering('a', 'e1'),
    offering('b', 'e2'),
    offering('c', 'e3', OfferingStatus.OFFERING_STATUS_DRAFT),
    offering('d', 'e4', OfferingStatus.OFFERING_STATUS_CANCELLED),
  ];

  it('opens the running epoch alone, marks what is over and leaves an epoch without an offering out', () => {
    const epochs = [epoch(1, DONE), epoch(2, RUNNING), epoch(3, PLANNED), epoch(4, PLANNED)];
    // The own offering is also a released link: it counts once. Ruth's stands beside it.
    const groups = epochGroups('m', epochs, offerings, [link('b', 2), link('r', 2)], 'e3');
    expect(groups.map((g) => [g.epoch.number, g.count, g.over, g.running, g.open])).toEqual([
      [1, 1, true, false, false],
      [2, 2, false, true, true],
      [3, 1, false, false, false],
    ]);
    expect(groups[1]!.others.map((l) => l.offeringId)).toEqual(['r']);
  });

  it('opens the next epoch to come when none runs, and shows a cancelled one only where one plans', () => {
    const epochs = [epoch(1, DONE), epoch(3, PLANNED), epoch(4, PLANNED)];
    const groups = epochGroups('m', epochs, offerings, [], 'e4');
    expect(groups.map((g) => [g.epoch.number, g.count, g.open])).toEqual([
      [1, 1, false],
      [3, 1, true],
      [4, 1, false],
    ]);
  });
});
