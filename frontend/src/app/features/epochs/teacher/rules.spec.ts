import { Module, RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import type { I18n } from '../../../core/i18n/i18n';
import {
  agreementRule,
  cyclePath,
  gradeRangeText,
  gradeRule,
  moduleRule,
  ruleCount,
  ruleText,
  rulesLine,
} from './rules';

/** The key and its parameters, so a test sees which text a rule gets. */
const i18n = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

const mod = (id: string, requires: string[]): Module =>
  ({
    id,
    title: id,
    code: id,
    rules: requires.map((r) => moduleRule({ id: r, title: r, code: r })),
  }) as unknown as Module;

describe('the rules of a module', () => {
  it('keeps a grade range inside the grades, from at most to, open ends open', () => {
    expect(gradeRule(10, 11)).toMatchObject({ gradeFrom: 10, gradeTo: 12 });
    expect(gradeRule(11, 9)).toMatchObject({ gradeFrom: 11, gradeTo: 12 });
    expect(gradeRule(0, 40)).toMatchObject({ gradeFrom: 0, gradeTo: 12 });
    expect(gradeRule(5, 8)).toMatchObject({ gradeFrom: 5, gradeTo: 8 });
    expect(agreementRule().kind).toBe(RuleKind.RULE_KIND_AGREEMENT);
  });

  it('reads a grade range through the shared grade labels', () => {
    expect(gradeRangeText(i18n, 3, 11)).toBe('modules.rules.text.all');
    expect(gradeRangeText(i18n, 10, 11)).toContain('modules.rules.text.from{"grade":"people.grade.os{\\"n\\":8}"');
    expect(gradeRangeText(i18n, 3, 5)).toContain('modules.rules.text.to');
    expect(gradeRangeText(i18n, 10, 10)).toContain('modules.rules.text.only');
    expect(gradeRangeText(i18n, 6, 10)).toContain('modules.rules.text.range');
    expect(ruleText(i18n, moduleRule({ id: 'a', title: 'Holzwerkstatt II', code: 'WER-002' }))).toBe(
      'modules.rules.text.module{"title":"Holzwerkstatt II"}',
    );
    expect(ruleText(i18n, agreementRule())).toBe('modules.rules.text.agreement');
    expect(rulesLine(i18n, [agreementRule(), agreementRule()])).toBe(
      'modules.rules.text.agreement · modules.rules.text.agreement',
    );
    expect(ruleCount(i18n, 1)).toBe('modules.rules.count.one');
    expect(ruleCount(i18n, 2)).toBe('modules.rules.count.other{"n":2}');
  });

  it('finds the circle over 1, 2 and 3 hops and none without one', () => {
    // III requires II; adding "III" to II closes a circle of two modules.
    const all = [mod('II', []), mod('III', ['II'])];
    expect(cyclePath('II', 'III', ['III'], all)).toEqual(['III']);
    // II requires I; adding "III" to I closes one over three.
    const three = [mod('I', []), mod('II', ['I']), mod('III', ['II'])];
    expect(cyclePath('I', 'III', ['III'], three)).toEqual(['III', 'II']);
    // A diamond and an unrelated module are no circle.
    const diamond = [mod('I', []), mod('II', ['I']), mod('III', ['I', 'II']), mod('IV', [])];
    expect(cyclePath('IV', 'III', ['III'], diamond)).toBeNull();
    expect(cyclePath('IV', 'I', ['I'], diamond)).toBeNull();
  });

  it('does not loop on a circle that does not touch the module', () => {
    const loop = [mod('A', ['B']), mod('B', ['A']), mod('C', [])];
    expect(cyclePath('C', 'A', ['A'], loop)).toBeNull();
  });
});
