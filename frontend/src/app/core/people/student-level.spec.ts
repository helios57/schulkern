import { StudentLevel } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../i18n/i18n';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { of, throwError } from 'rxjs';
import { StudentLevelApi, levelLine, nextLine } from './student-level';

/** The key and its parameters, so a test sees which text a level gets. */
const keys = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

const level = (extra: Partial<StudentLevel>): StudentLevel => ({
  levelId: 'l1',
  name: 'Mittelstufe',
  byHand: false,
  yearName: '',
  gradeLevelId: 'l1',
  gradeLevelName: 'Mittelstufe',
  fromDay: undefined,
  nextDay: undefined,
  nextName: '',
  nextByHand: false,
  epochLevelName: '',
  ...extra,
});

describe('a student level line (UJ-17.S76)', () => {
  it('says the level by grade, or by hand until the end of the school year', () => {
    expect(levelLine(keys, level({}))).toBe('people.level.byGrade{"level":"Mittelstufe"}');
    const byHand = level({ byHand: true, yearName: '2026/27', fromDay: { year: 2026, month: 12, day: 8 } });
    expect(levelLine(keys, byHand)).toBe(
      'people.level.byHand{"level":"Mittelstufe","from":"08.12.2026","year":"2026/27"}',
    );
    expect(nextLine(keys, byHand)).toBe('');
  });
  it('names a change that is set for a later day (UJ-17.S101)', () => {
    const nextDay = { year: 2027, month: 1, day: 11 };
    const until = level({ byHand: true, yearName: '2026/27', fromDay: { year: 2026, month: 12, day: 8 }, nextDay });
    expect(levelLine(keys, until)).toBe('people.level.byHandUntil{"level":"Mittelstufe","from":"08.12.2026"}');
    expect(nextLine(keys, until)).toBe('people.level.nextNone{"from":"11.01.2027"}');
    expect(nextLine(keys, level({ nextDay, nextName: 'Oberstufe', nextByHand: true }))).toBe(
      'people.level.next{"from":"11.01.2027","level":"Oberstufe"}',
    );
    expect(nextLine(keys, level({ nextDay, nextName: 'Unterstufe' }))).toBe(
      'people.level.nextGrade{"from":"11.01.2027","level":"Unterstufe"}',
    );
    expect(nextLine(keys, undefined)).toBe('');
  });
  it('says there is none for a grade no level holds', () => {
    expect(levelLine(keys, level({ levelId: '', name: '' }))).toBe('people.level.none');
    expect(levelLine(keys, undefined)).toBe('people.level.none');
  });
});

describe('the enrolments that stay in the old grid (UJ-17.S101)', () => {
  const day = { year: 2026, month: 12, day: 8 };
  const api = (answer: () => unknown) => {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        StudentLevelApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request: answer }) } },
      ],
    });
    return TestBed.inject(StudentLevelApi);
  };
  const fails = (code: GrpcStatus) => () => throwError(() => new GrpcError(code, 'x'));

  it('are unknown when the server does not answer, and none for a change it refuses', async () => {
    expect(await api(() => of({ oldGridEnrolments: 2 })).staying('s', 'l', day)).toBe(2);
    expect(await api(fails(GrpcStatus.UNAVAILABLE)).staying('s', 'l', day)).toBeNull();
    expect(await api(fails(GrpcStatus.FAILED_PRECONDITION)).staying('s', 'l', day)).toBe(0);
  });

  it('are counted by the save itself', async () => {
    const saved = await api(() => of({ level: undefined, oldGridEnrolments: 3 })).set('s', 'l', day);
    expect(saved.stayed).toBe(3);
  });
});
