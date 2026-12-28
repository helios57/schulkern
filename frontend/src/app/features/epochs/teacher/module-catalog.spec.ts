import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Module, OfferingLink } from '../../../../gen/schulkern/epochs/v1/modules';
import { TestBed } from '@angular/core/testing';
import { I18n } from '../../../core/i18n/i18n';
import { byModule, byline, firstEpoch, teachersOf } from './module-catalog';
import { modulesDictionary } from '../plan/plan.i18n';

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

  it('names who wrote a module and who teaches it, each once, and one person who does both once', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('modules', modulesDictionary);
    const holz = Module.fromPartial({ id: 'holz', ownerName: 'Lukas Meier' });
    const links = [
      link('holz', 2, 'Petra Lang', 'Lukas Meier'),
      link('holz', 2, 'Petra Lang'),
      link('holz', 3, 'Ruth Ammann'),
      link('chor', 2, 'Miriam Hofer'),
    ];
    const second = byModule(links, 2);
    expect([...second.keys()]).toEqual(['holz', 'chor']);
    expect(byline(i18n, holz, teachersOf(second.get('holz')!))).toBe(
      'Modul von Lukas Meier · unterrichtet von Petra Lang, Lukas Meier',
    );
    expect(byline(i18n, holz, ['Lukas Meier'])).toBe('Geschrieben und unterrichtet von Lukas Meier');
    expect(byline(i18n, Module.fromPartial({}), ['Petra Lang'])).toBe('unterrichtet von Petra Lang');
    expect(byModule(links, 0).size).toBe(0);
    expect(byline(i18n, holz, [])).toBe('Modul von Lukas Meier');
  });
});
