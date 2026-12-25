import { TestBed } from '@angular/core/testing';
import { YearCoachLost, YearStudent, YearStudentState } from '../../../gen/schulkern/core/v1/school_year';
import { KEEP, NONE, choiceOf, draftOf, filtered, gradesFor, kids, marks, searched, stepped } from './children';
import { I18n } from '../i18n/i18n';
import { ListSearch } from '../lists/search';
import { child, place } from './children.testing';
import { schoolYearDictionary } from './school-year.i18n';

const goes = YearStudentState.YEAR_STUDENT_STATE_GOES;
const finishes = YearStudentState.YEAR_STUDENT_STATE_FINISHES;
const choice = (patch = {}) => ({ ...child().choice!, ...patch });

describe('the children of a school year in preparation', () => {
  it('keeps what stands by hand through the form, and nothing else', () => {
    for (const c of [
      choice(),
      choice({ goes: true }),
      choice({ grade: 0 }),
      choice({ classId: '', coachUserId: '' }),
      choice({ grade: 4, classId: 'x', levelId: 'y', coachUserId: 'z' }),
    ]) {
      const s = child({ choice: c, state: c.goes ? goes : YearStudentState.YEAR_STUDENT_STATE_STAYS });
      expect(choiceOf(draftOf(s), s)).toEqual(c);
    }
    // Who would finish: staying is what stands by hand, finishing is the proposal.
    const last = child({ state: finishes, proposalFinishes: true });
    expect(choiceOf(draftOf(last), last)).toEqual(choice());
    expect(choiceOf({ ...draftOf(last), stays: true }, last)).toEqual(choice({ goes: false }));
  });

  it('changes only the fields a step names', () => {
    const s = child({ choice: choice({ grade: 4 }) });
    const step = { classId: KEEP, coach: KEEP, stays: 'keep' as const };
    expect(stepped(s, { ...step, coach: 'l' })).toEqual(choice({ grade: 4, coachUserId: 'l' }));
    expect(stepped(s, { ...step, classId: NONE })).toEqual(choice({ grade: 4, classId: '' }));
    expect(stepped(s, { ...step, stays: 'goes' })).toEqual(choice({ grade: 4, goes: true }));
    expect(stepped(s, { ...step, stays: 'reset' })).toEqual(choice());
  });

  it('finds children by name, class and coach, and by what is special about them', () => {
    const list = [
      child(),
      child({ studentId: 'ida', firstName: 'Ida', lastName: 'Kälin', state: goes, choice: choice({ goes: true }) }),
      child({
        studentId: 'rep',
        firstName: 'Mael',
        next: place({ grade: 2, levelId: 'k', coachUserId: '', coachName: '' }),
      }),
      child({
        studentId: 'new',
        firstName: 'Noa',
        today: undefined,
        state: YearStudentState.YEAR_STUDENT_STATE_ENTERS,
        next: place({ classId: '', className: '' }),
      }),
      child({ studentId: 'moved', firstName: 'Leo', changed: true }),
    ];
    const search = new ListSearch();
    const ids = (text: string, ...args: [string, Parameters<typeof filtered>[2]]) => {
      search.text.set(text);
      return search.find(filtered(list, ...args), searched).map((s) => s.studentId);
    };
    expect(ids('kalin', '', 'all')).toEqual(['ida']);
    expect(ids('hofer basis', '', 'all')).toEqual(['mara', 'ida', 'moved']);
    expect(ids('', 'Basisstufe', 'all')).toEqual(['mara', 'ida', 'rep', 'moved']);
    expect(ids('', NONE, 'all')).toEqual(['new']);
    expect(ids('', '', 'noClass')).toEqual(['new']);
    expect(ids('', '', 'noCoach')).toEqual(['rep']);
    expect(ids('', '', 'hand')).toEqual(['ida']);
    expect(ids('', '', 'changed')).toEqual(['moved']);
    expect(ids('', '', 'enters')).toEqual(['new']);
    expect(ids('', '', 'goes')).toEqual(['ida']);
    expect(ids('', '', 'repeats')).toEqual(['rep']);
    expect(ids('', '', 'level')).toEqual(['mara', 'moved']);
  });

  it('counts one child as one', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.register('schoolyear', schoolYearDictionary);
    expect([kids(i18n, 1), kids(i18n, 0), kids(i18n, 6)]).toEqual(['1 Kind', '0 Kinder', '6 Kinder']);
  });

  it('marks what the office should see', () => {
    const keys = (s: YearStudent) => marks(s).map((m) => m.key.replace('schoolyear.', ''));
    expect(keys(child())).toEqual(['mark.level']);
    expect(keys(child({ state: goes, changed: true }))).toEqual(['mark.goes', 'mark.changed']);
    expect(keys(child({ state: finishes }))).toEqual(['mark.finishes']);
    expect(
      keys(
        child({
          state: YearStudentState.YEAR_STUDENT_STATE_ENTERS,
          today: undefined,
          incomplete: true,
          next: place({ classId: '', levelId: '', coachUserId: '' }),
          coachLost: YearCoachLost.YEAR_COACH_LOST_EXIT,
          levelKept: true,
          choice: choice({ grade: 1, classId: '', levelId: 'x', coachUserId: '' }),
        }),
      ),
    ).toEqual([
      'mark.enters',
      'mark.noClass',
      'mark.noLevel',
      'mark.noCoach',
      'lost.exit',
      'mark.incomplete',
      'mark.levelKept',
      'hand.grade',
      'hand.class',
      'hand.level',
      'hand.coach',
    ]);
    expect(keys(child({ next: place({ grade: 2, levelId: 'k' }), choice: choice({ grade: 2 }) }))).toEqual([
      'mark.repeats',
    ]);
  });

  it('offers the grade again, one up and two up, and every grade to a child who enters', () => {
    expect(gradesFor(child())).toEqual([2, 3, 4]);
    expect(gradesFor(child({ choice: choice({ grade: 9 }) }))).toEqual([2, 3, 4, 9]);
    expect(gradesFor(child({ today: undefined }))).toHaveLength(13);
  });
});
