import { YearCoachLost, YearStudent, YearStudentState } from '../../../gen/schulkern/core/v1/school_year';
import names from './children.testing.json';

/** A child of the fixtures in a school year in preparation, for the specs of this folder. */
export const place = (patch = {}) => ({
  grade: 3,
  classId: 'b',
  levelId: 'p',
  coachUserId: 'h',
  ...names.place,
  ...patch,
});

export const child = (patch: Partial<YearStudent> = {}): YearStudent => ({
  studentId: 'mara',
  ...names.child,
  state: YearStudentState.YEAR_STUDENT_STATE_STAYS,
  today: place({ grade: 2, levelId: 'k', ...names.today }),
  next: place(),
  proposal: place(),
  proposalFinishes: false,
  choice: { goes: undefined, grade: undefined, classId: undefined, levelId: undefined, coachUserId: undefined },
  version: 0n,
  changed: false,
  levelKept: false,
  coachLost: YearCoachLost.YEAR_COACH_LOST_UNSPECIFIED,
  firstDay: { year: 2027, month: 8, day: 16 },
  incomplete: false,
  setByName: '',
  setAt: undefined,
  guardianName: '',
  guardianEmail: '',
  ...patch,
});
