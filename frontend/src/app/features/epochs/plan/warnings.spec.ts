import { RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import {
  Clash,
  EnrolmentStatus,
  GetWeekGridResponse,
  Plan,
  RuleCheck,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n } from '../../../core/i18n/i18n';
import { PlanModel } from './plan';
import { goesLine, warningLines, withoutReplaced } from './warnings';

const i18n = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

const check = (kind: RuleKind, met: boolean, gradeFrom = 0, gradeTo = 0): RuleCheck =>
  RuleCheck.fromPartial({ met, rule: { kind, gradeFrom, gradeTo } });

describe('the warnings of a pick', () => {
  it('lists a line per warning, the rule only for a rule that is not met', () => {
    const rules = [
      check(RuleKind.RULE_KIND_GRADE_RANGE, false, 10, 12),
      check(RuleKind.RULE_KIND_PREREQUISITE, true),
      check(RuleKind.RULE_KIND_AGREEMENT, false),
    ];
    const clash = Clash.fromPartial({ title: 'Theater', weekday: 4, startsAt: '13:30', endsAt: '15:45' });
    const lines = warningLines(
      i18n,
      ['RULE_GRADE', 'RULE_PREREQUISITE', 'RULE_AGREEMENT', 'CLASH', 'WINDOW_CLOSED'],
      rules,
      [clash],
    );
    expect(lines).toHaveLength(4);
    expect(lines[0]).toContain('plan.warn.rule');
    expect(lines[1]).toBe('plan.warn.agreement');
    expect(lines[2]).toBe(
      'plan.search.clash plan.clash.item{"title":"Theater","day":"modules.day.4","start":"13:30","end":"15:45"}',
    );
    expect(lines[3]).toBe('plan.warn.closed');
    expect(warningLines(i18n, [], rules, [])).toEqual([]);
  });

  it('leaves out the choice a swap replaces, and the clash with it when nothing else clashes', () => {
    const theater = Clash.fromPartial({ enrolmentId: 'e-theater', title: 'Theater' });
    const kurzfilm = Clash.fromPartial({ enrolmentId: 'e-kurzfilm', title: 'Kurzfilm' });
    expect(withoutReplaced(['CLASH', 'WINDOW_CLOSED'], [theater], ['e-theater'])).toEqual({
      warnings: ['WINDOW_CLOSED'],
      clashes: [],
    });
    expect(withoutReplaced(['CLASH'], [theater, kurzfilm], ['e-theater'])).toEqual({
      warnings: ['CLASH'],
      clashes: [kurzfilm],
    });
    expect(withoutReplaced(['CLASH'], [theater], [])).toEqual({ warnings: ['CLASH'], clashes: [theater] });
    // The server says of a choice in the second window that the pick takes it out.
    const goes = Clash.fromPartial({ enrolmentId: 'e-malen', title: 'Malen', goes: true });
    expect(withoutReplaced(['CLASH'], [goes], [])).toEqual({ warnings: [], clashes: [] });
    expect(warningLines(i18n, ['CLASH'], [], [goes, theater])[0]).not.toContain('Malen');
    expect(goesLine(i18n, ['Malen', 'Theater'])).toBe('plan.sheet.goes{"titles":"Malen, Theater"}');
    expect(goesLine(i18n, [])).toBe('');
  });
});

describe('a window held twice', () => {
  it('lists both choices of the window and the choices without a fixed time', () => {
    const o = (id: string, weekday: number, first: number, last: number) =>
      Offering.fromPartial({ id, moduleTitle: id, fields: { weekday, firstWindow: first, lastWindow: last } });
    const win = (position: number) => ({
      weekday: 2,
      position,
      startsAt: '13:30',
      endsAt: '14:30',
      fixed: false,
      label: '',
    });
    const grid = GetWeekGridResponse.fromPartial({
      windows: [win(4)],
      offerings: [o('holz', 2, 4, 4), o('robotik', 2, 4, 4), o('lese', 0, 0, 0)],
    });
    const en = (id: string, offeringId: string, status: EnrolmentStatus) => ({
      id,
      offeringId,
      status,
      warnings: [],
      studentNote: '',
    });
    const plan = Plan.fromPartial({
      enrolments: [
        en('e1', 'holz', EnrolmentStatus.ENROLMENT_STATUS_REQUESTED),
        en('e2', 'robotik', EnrolmentStatus.ENROLMENT_STATUS_PENDING),
        en('e3', 'lese', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
      ],
    });
    const model = new PlanModel(grid, plan);
    const cell = model.cells(2)[0];
    expect(cell.held.map((h) => h.offering.id)).toEqual(['holz', 'robotik']);
    expect(cell.covered).toBe(false);
    expect(model.noFixedTime.map((n) => n.offering.id)).toEqual(['lese']);
  });
});
