import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Module, OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';
import { byModule, firstEpoch, offeredBy } from './module-catalog';

const { EPOCH_STATE_DONE: done, EPOCH_STATE_RUNNING: running, EPOCH_STATE_PLANNED: planned } = EpochState;
const epochs = (...states: EpochState[]) =>
  states.map((state, i) => Epoch.fromPartial({ id: `e${i + 1}`, number: i + 1, state }));
const link = (moduleId: string, epochNumber: number, ...teacherNames: string[]) =>
  OfferingLink.fromPartial({
    offeringId: `${moduleId}-${epochNumber}-${teacherNames[0]}`,
    moduleId,
    epochNumber,
    teacherNames,
  });

describe('the module catalog by epoch', () => {
  it('shows the running epoch first, in the holidays the next one, after the year the last one', () => {
    expect(firstEpoch(epochs(done, running, planned))?.number).toBe(2);
    expect(firstEpoch(epochs(done, EpochState.EPOCH_STATE_ENROLMENT_OPEN, planned))?.number).toBe(2);
    expect(firstEpoch(epochs(done, done))?.number).toBe(2);
    expect(firstEpoch([])).toBeUndefined();
  });

  it('names who offers a module in the epoch, each teacher once, and its author for all epochs', () => {
    const holz = Module.fromPartial({ id: 'holz', ownerName: 'Lukas Meier' });
    const links = [
      link('holz', 2, 'Petra Lang', 'Lukas Meier'),
      link('holz', 2, 'Petra Lang'),
      link('holz', 3, 'Ruth Ammann'),
      link('chor', 2, 'Miriam Hofer'),
    ];
    const second = byModule(links, 2);
    expect([...second.keys()]).toEqual(['holz', 'chor']);
    expect(offeredBy(holz, 2, second.get('holz')!)).toBe('Petra Lang, Lukas Meier');
    expect(byModule(links, 0).size).toBe(0);
    expect(offeredBy(holz, 0, [])).toBe('Lukas Meier');
  });
});
