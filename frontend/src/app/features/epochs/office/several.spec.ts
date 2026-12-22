import { Candidate, StudentEnrolResult } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import type { I18n } from '../../../core/i18n/i18n';
import french from '../../../../i18n/fr-CH/epochs.json';
import italian from '../../../../i18n/it-CH/epochs.json';
import { classesOf, holdsPlace, listed, nobodyLines, overlapSlot, skippedLine, warningLine } from './several';

const i18n = {
  t: (key: string, params?: Record<string, string | number>) =>
    params ? `${key}(${Object.values(params).join(',')})` : key,
} as unknown as I18n;

const pupil = (name: string, className: string, status = EnrolmentStatus.ENROLMENT_STATUS_UNSPECIFIED): Candidate =>
  Candidate.fromPartial({ studentId: name, name, className, status });
const pool = [
  pupil('Lara Wenger', 'OS 7/8', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
  pupil('Tim Aebi', 'OS 7/8'),
  pupil('Ben Kaufmann', 'OS 8/9'),
  pupil('Lara Keller', 'OS 8/9'),
];
const offering = Offering.fromPartial({ enrolled: 8, fields: { maxParticipants: 8 } });

describe('several students at once', () => {
  it('lists the classes of the pool and who holds a place', () => {
    expect(classesOf(pool)).toEqual(['OS 7/8', 'OS 8/9']);
    expect(holdsPlace(pool[0]!)).toBe(true);
    expect(holdsPlace(pool[1]!)).toBe(false);
  });

  it('narrows the list by name and class; the whole-class panel lists nothing before a class is chosen', () => {
    expect(listed(pool, '', '', false)).toHaveLength(4);
    expect(listed(pool, ' lara ', '', false).map((c) => c.name)).toEqual(['Lara Wenger', 'Lara Keller']);
    expect(listed(pool, 'lara', 'OS 8/9', false).map((c) => c.name)).toEqual(['Lara Keller']);
    expect(listed(pool, '', '', true)).toEqual([]);
    expect(listed(pool, '', 'OS 7/8', true).map((c) => c.name)).toEqual(['Lara Wenger', 'Tim Aebi']);
  });

  it('reads the rule of a grade warning and the overlap of a clash', () => {
    const result = StudentEnrolResult.fromPartial({
      rules: [{ rule: { kind: RuleKind.RULE_KIND_GRADE_RANGE, gradeFrom: 9, gradeTo: 12 }, met: false }],
      overlap: { title: 'Theater', weekday: 4, startsAt: '13:30', endsAt: '15:45' },
    });
    expect(warningLine(i18n, 'RULE_GRADE', result, offering)).toContain('modules.rules.text.from');
    expect(warningLine(i18n, 'CLASH', result, offering)).toContain('Theater (');
    expect(overlapSlot(i18n, result.overlap!)).toContain('13:30–15:45');
    expect(warningLine(i18n, 'CAPACITY', result, offering)).toBe('epochs.several.warn.CAPACITY(8,8)');
    expect(warningLine(i18n, 'WINDOW_CLOSED', result, offering)).toBe('epochs.several.warn.WINDOW_CLOSED');
    expect(warningLine(i18n, 'RULE_AGREEMENT', result, offering)).toBe('epochs.several.warn.RULE_AGREEMENT');
    expect(warningLine(i18n, 'SOMETHING', result, offering)).toBe('SOMETHING');
  });

  it('falls back to the plain text without a rule or an overlap', () => {
    const bare = StudentEnrolResult.fromPartial({ overlap: { title: '', weekday: 0 } });
    expect(warningLine(i18n, 'RULE_GRADE', bare, offering)).toBe('epochs.several.warn.RULE_GRADE');
    expect(warningLine(i18n, 'RULE_PREREQUISITE', bare, offering)).toBe('epochs.several.warn.RULE_PREREQUISITE');
    expect(warningLine(i18n, 'CLASH', bare, offering)).toBe('epochs.several.warn.CLASH(epochs.several.warn.ownTime)');
    expect(warningLine(i18n, 'CLASH', StudentEnrolResult.fromPartial({}), offering)).toContain('ownTime');
  });

  it('names why a student is left out', () => {
    expect(skippedLine(i18n, 'enrolled')).toBe('epochs.several.enrolled');
    expect(skippedLine(i18n, 'other_grid')).toBe('epochs.several.otherGrid');
    expect(skippedLine(i18n, 'locked_grid')).toBe('epochs.several.otherGrid');
    expect(skippedLine(i18n, 'other_year')).toBe('epochs.several.otherYear');
    expect(skippedLine(i18n, 'not_enrolled')).toBe('epochs.several.notEnrolled');
  });

  // Issue 360, UJ-17.E101: nobody can be enrolled.
  it('names everyone who is left out once, by reason, with the way forward', () => {
    const left = (name: string, skipped: string) => StudentEnrolResult.fromPartial({ name, skipped });
    const lines = nobodyLines(i18n, [
      left('Nora Keller', 'other_grid'),
      left('Mia Roth', 'enrolled'),
      left('Tim Aebi', 'other_grid'),
      left('Leo Keller', 'locked_grid'),
      left('Ben Kaufmann', 'other_year'),
      left('Lara Wenger', 'not_enrolled'),
    ]);
    expect(lines).toEqual([
      'epochs.several.none.enrolled(Mia Roth)',
      'epochs.several.none.otherGrid(Nora Keller, Tim Aebi)',
      'epochs.several.none.lockedGrid(Leo Keller)',
      'epochs.several.none.otherYear(Ben Kaufmann)',
      'epochs.several.none.notEnrolled(Lara Wenger)',
    ]);
    expect(nobodyLines(i18n, [])).toEqual([]);
  });

  it('has no word in the singular masculine behind several names in French and Italian', () => {
    for (const texts of [french, italian] as Record<string, string>[])
      for (const [key, text] of Object.entries(texts).filter(
        ([k]) => k.startsWith('several.none.') && k !== 'several.none.lead',
      ))
        expect(text, key).not.toMatch(/\b(inscrit|iscritto)\b/);
  });
});
