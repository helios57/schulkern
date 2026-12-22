import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { describe, expect, it } from 'vitest';
import {
  CompletionStatus,
  CompletionTotals,
  GoalLevel,
  MyCompletion,
} from '../../../../gen/schulkern/epochs/v1/completions';
import {
  LEVELS,
  countsAsDone,
  levelKey,
  percentText,
  stateKey,
  stateTone,
  tileOf,
  upgradeText,
} from './my-completions';

const totals = (p: Partial<CompletionTotals>): CompletionTotals => ({
  enrolledTenths: 0,
  completedTenths: 0,
  modules: 0,
  completedModules: 0,
  ...p,
});

const row = (p: Partial<MyCompletion>): MyCompletion => ({
  enrolmentId: 'e',
  noSheet: false,
  excluded: false,
  selfModuleId: '',
  title: 'Holzwerkstatt II',
  teachers: 'Lukas Meier',
  workloadTenths: 20,
  status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
  comment: '',
  testsPercent: undefined,
  assignmentsPercent: undefined,
  assessedOn: undefined,
  requiredPercent: undefined,
  upgrades: [],
  goals: [],
  recordedByName: '',
  recordedOn: undefined,
  moduleKind: ModuleKind.MODULE_KIND_GUIDED,
  ...p,
});

describe('my completions', () => {
  it('reads the tile of Epoche 2: 19 of 20.5 WS, 13 of 14 modules', () => {
    const t = tileOf(totals({ enrolledTenths: 205, completedTenths: 190, modules: 14, completedModules: 13 }), ',');
    expect(t).toEqual({ empty: false, done: '19', enrolled: '20,5', percent: 93, modulesDone: 13, modules: 14 });
    expect(
      tileOf(totals({ enrolledTenths: 205, completedTenths: 190, modules: 14, completedModules: 13 }), '.').enrolled,
    ).toBe('20.5');
  });

  it('reads a tile without a module as empty, and none at all too', () => {
    expect(tileOf(totals({}), ',')).toMatchObject({ empty: true, percent: 0, done: '0' });
    expect(tileOf(undefined, ',').empty).toBe(true);
  });

  it('writes Tests · Aufträge with a dash for what is missing', () => {
    expect(percentText(45, 60)).toBe('45 % · 60 %');
    expect(percentText(undefined, 90)).toBe('– · 90 %');
    expect(percentText(85, undefined)).toBe('85 % · –');
    expect(percentText(undefined, undefined)).toBe('–');
  });

  it('names the state of a row: the five statuses the family sees and open', () => {
    const key = (status: CompletionStatus) => stateKey(row({ status }));
    expect(key(CompletionStatus.COMPLETION_STATUS_COMPLETED)).toBe('plan.cp.state.done');
    expect(key(CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE)).toBe('plan.cp.state.upgrade');
    expect(key(CompletionStatus.COMPLETION_STATUS_ATTENDED)).toBe('plan.cp.state.attended');
    expect(key(CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED)).toBe('plan.cp.state.not');
    expect(key(CompletionStatus.COMPLETION_STATUS_WORK_MISSING)).toBe('plan.cp.state.missing');
    expect(stateKey(row({}))).toBe('plan.cp.state.open');
    // *Bitte abmelden* is between the teacher and the coach: the family reads it as open.
    expect(key(CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED)).toBe('plan.cp.state.open');
  });

  it('counts Abgeschlossen, Abgeschlossen mit Upgrade and Besucht as completed and tones the chip', () => {
    const done = [1, 3, 4] as CompletionStatus[];
    for (const s of done) {
      expect(countsAsDone(s)).toBe(true);
      expect(stateTone(s)).toBe('ok');
    }
    for (const s of [0, 2, 5, 6] as CompletionStatus[]) expect(countsAsDone(s)).toBe(false);
    expect(stateTone(CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED)).toBe('danger');
    expect(stateTone(CompletionStatus.COMPLETION_STATUS_WORK_MISSING)).toBe('warn');
    expect(stateTone(CompletionStatus.COMPLETION_STATUS_UNSPECIFIED)).toBe('neutral');
  });

  it('writes an upgrade as the parts that are set', () => {
    const day = (d: { year: number; month: number; day: number }) => `${d.day}.${d.month}.${d.year}`;
    expect(upgradeText({ on: { year: 2027, month: 1, day: 8 }, percent: undefined }, day)).toBe('8.1.2027');
    expect(upgradeText({ on: undefined, percent: 80 }, day)).toBe('80 %');
    expect(upgradeText({ on: { year: 2026, month: 12, day: 17 }, percent: 70 }, day)).toBe('17.12.2026 · 70 %');
    expect(upgradeText({ on: undefined, percent: undefined }, day)).toBe('–');
  });

  it('lists the three levels worst first and names each', () => {
    expect(LEVELS).toEqual([
      GoalLevel.GOAL_LEVEL_PRACTISING,
      GoalLevel.GOAL_LEVEL_GOOD,
      GoalLevel.GOAL_LEVEL_VERY_GOOD,
    ]);
    expect(LEVELS.map(levelKey)).toEqual(['plan.rf.level.1', 'plan.rf.level.2', 'plan.rf.level.3']);
    expect(levelKey(GoalLevel.GOAL_LEVEL_UNSPECIFIED)).toBe('plan.rf.level.0');
  });
});
