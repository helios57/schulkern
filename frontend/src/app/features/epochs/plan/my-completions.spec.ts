import { describe, expect, it } from 'vitest';
import {
  CompletionStatus,
  CompletionTotals,
  GoalLevel,
  MyCompletion,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { LEVELS, levelKey, percentText, stateKey, tileOf } from './my-completions';

const totals = (p: Partial<CompletionTotals>): CompletionTotals => ({
  enrolledTenths: 0,
  completedTenths: 0,
  modules: 0,
  completedModules: 0,
  ...p,
});

const row = (p: Partial<MyCompletion>): MyCompletion => ({
  enrolmentId: 'e',
  selfModuleId: '',
  title: 'Holzwerkstatt II',
  teachers: 'Lukas Meier',
  workloadTenths: 20,
  status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED,
  comment: '',
  testsPercent: undefined,
  assignmentsPercent: undefined,
  retakeOn: undefined,
  assessedOn: undefined,
  requiredPercent: undefined,
  retakePercent: undefined,
  goals: [],
  recordedByName: '',
  recordedOn: undefined,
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

  it('names the state of a row: a second attempt, not completed and open', () => {
    expect(stateKey(row({ status: CompletionStatus.COMPLETION_STATUS_COMPLETED }))).toBe('plan.cp.state.done');
    expect(
      stateKey(
        row({ status: CompletionStatus.COMPLETION_STATUS_COMPLETED, retakeOn: { year: 2026, month: 12, day: 17 } }),
      ),
    ).toBe('plan.cp.state.retake');
    expect(stateKey(row({ status: CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED }))).toBe('plan.cp.state.not');
    expect(stateKey(row({}))).toBe('plan.cp.state.open');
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
