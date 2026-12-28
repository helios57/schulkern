import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  AttendancePerson,
  AttendancePhase,
  GetAttendanceRequest,
  GetAttendanceResponse,
} from '../../../gen/schulkern/safety/v1/attendance';
import { AttendanceNote } from '../../../gen/schulkern/safety/v1/attendance_types';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER } from 'rxjs';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { AlarmApi } from './alarm.api';
import { AttendanceApi } from './attendance.api';
import { attendanceDictionary } from './attendance.i18n';
import { AttendancePage } from './attendance.page';
import { RollApi } from './roll.api';
import { dayText, folderWeek, noteText, peopleText, splitText, titleOf } from './attendance-text';

const person = (name: string, more: Partial<AttendancePerson> = {}) =>
  AttendancePerson.fromPartial({ id: name, name, ...more });

async function german(): Promise<I18n> {
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('attendance', attendanceDictionary);
  await i18n.register('shell', shellDictionary);
  return i18n;
}

describe('the words of the attendance list', () => {
  it('count children, adults and visits apart, and name only who is there', async () => {
    const i18n = await german();
    const group = (visits: boolean, ...people: AttendancePerson[]) => ({ levelId: '', name: '', visits, people });
    const adult = (name: string) => person(name, { adult: true });
    const all = [group(false, person('Lena M.'), person('Tim A.'), adult('Petra L.')), group(true, person('Sara W.'))];
    expect(peopleText(i18n, all)).toBe('4 Personen');
    expect(splitText(i18n, all)).toBe('2 Kinder, 1 erwachsene Person und 1 Besuch');
    expect(splitText(i18n, [group(false, adult('Petra L.'), adult('Simon H.'))])).toBe('2 Erwachsene');
    expect(peopleText(i18n, [group(false, person('Lena M.'))])).toBe('1 Person');
    expect(splitText(i18n, [])).toBe('');
  });

  it('say beside a name where somebody is and until when', async () => {
    const i18n = await german();
    const N = AttendanceNote;
    const cases: [Partial<AttendancePerson>, boolean, string][] = [
      [{}, true, ''],
      [{ note: N.ATTENDANCE_NOTE_PARTLY, until: '14:30' }, true, 'bis 14:30'],
      [{ note: N.ATTENDANCE_NOTE_PARTLY, from: '10:00' }, false, 'ab 10:00'],
      [{ note: N.ATTENDANCE_NOTE_PARTLY, from: '10:00', until: '11:00' }, false, 'da 10:00–11:00'],
      [{ note: N.ATTENDANCE_NOTE_BETWEEN, from: '09:00', until: '10:00' }, false, 'nicht da 09:00–10:00'],
      [
        { note: N.ATTENDANCE_NOTE_OTHER_SITE, site: 'Lernwil', from: '13:30', until: '15:00' },
        true,
        'in Lernwil bis 15:00',
      ],
      [
        { note: N.ATTENDANCE_NOTE_OTHER_SITE, site: 'Lernwil', from: '13:30', until: '15:00' },
        false,
        'in Lernwil 13:30–15:00',
      ],
      [{ note: N.ATTENDANCE_NOTE_TRIP }, true, 'auf einem Ausflug'],
      [{ note: N.ATTENDANCE_NOTE_TRIP, until: '15:00' }, true, 'auf einem Ausflug bis 15:00'],
      [{ note: N.ATTENDANCE_NOTE_LATER, until: '10:00' }, true, 'kommt um 10:00'],
    ];
    for (const [p, now, text] of cases) expect(noteText(i18n, person('Leo K.', p), now)).toBe(text);
  });

  it('name the site, the day and the part, and outside the school day the time', async () => {
    const i18n = await german();
    const day = { year: 2027, month: 1, day: 12 };
    const a = (more: Partial<GetAttendanceResponse>) =>
      GetAttendanceResponse.fromPartial({
        day,
        now: true,
        clock: '17:10',
        school: true,
        site: { id: 'l', name: 'Lernwil' },
        phase: AttendancePhase.ATTENDANCE_PHASE_DURING,
        part: DayPart.DAY_PART_AFTERNOON,
        ...more,
      });
    expect(titleOf(i18n, a({}))).toBe('Lernwil, Dienstag, 12.01.2027, Nachmittag');
    expect(titleOf(i18n, a({ phase: AttendancePhase.ATTENDANCE_PHASE_AFTER, part: 0 }))).toBe(
      'Lernwil, Dienstag, 12.01.2027, 17:10',
    );
    expect(titleOf(i18n, a({ school: false }))).toBe('Lernwil, Dienstag, 12.01.2027');
    expect(titleOf(i18n, a({ site: undefined }))).toBe('Dienstag, 12.01.2027, Nachmittag');
    expect(dayText(day, 'en')).toBe('Tuesday, 12.01.2027');
    expect(folderWeek(day)).toEqual({ year: 2027, month: 1, day: 11 });
    for (const d of [16, 17, 18]) expect(folderWeek({ ...day, day: d })).toEqual({ year: 2027, month: 1, day: 18 });
  });
});

describe('AttendancePage', () => {
  async function setup() {
    const asked: GetAttendanceRequest[] = [];
    const answers: ((a: Partial<GetAttendanceResponse> | null) => void)[] = [];
    const changes = signal(0);
    const printed: unknown[] = [];
    const api = {
      changes,
      week: (...of: unknown[]) => {
        printed.push(of);
        return Promise.reject(new Error('gone'));
      },
      get: (r: GetAttendanceRequest) => {
        asked.push(r);
        return new Promise<GetAttendanceResponse>((resolve, reject) =>
          answers.push((a) => (a ? resolve(GetAttendanceResponse.fromPartial(a)) : reject(new Error('gone')))),
        );
      },
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: { connectionState$: NEVER } },
        { provide: AttendanceApi, useValue: api },
        {
          provide: RollApi,
          useValue: { changes: signal(0), connected: signal(true), lists: () => Promise.reject(new Error('gone')) },
        },
        { provide: AlarmApi, useValue: { connected: signal(true), lists: () => Promise.reject(new Error('gone')) } },
        {
          provide: SessionStore,
          useValue: {
            view: signal(Role.ROLE_SCHOOL_ADMIN),
            features: signal(['safety']),
            chores: signal(false),
            connected: signal(true),
            me: signal({ today: { year: 2027, month: 1, day: 12 } }),
          },
        },
      ],
    });
    await german();
    const fixture = TestBed.createComponent(AttendancePage);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    const text = (id: string) => el.querySelector(`[data-e2e="${id}"]`)?.textContent?.replace(/\s+/g, ' ').trim();
    return { asked, answers, changes, el, printed, settle, text };
  }
  const list = (name: string, more: Partial<GetAttendanceResponse> = {}): Partial<GetAttendanceResponse> => ({
    day: { year: 2027, month: 1, day: 12 },
    now: true,
    clock: '14:00',
    school: true,
    hasMidday: true,
    phase: AttendancePhase.ATTENDANCE_PHASE_DURING,
    part: DayPart.DAY_PART_AFTERNOON,
    sites: [
      { id: 'l', name: 'Lernwil' },
      { id: 's', name: 'Spielhausen' },
    ],
    site: { id: 'l', name: 'Lernwil' },
    groups: [{ levelId: 'p', name: 'Primarschule', visits: false, people: [person(name)] }],
    ...more,
  });

  it('asks for now at the own site, and an older answer never replaces a newer one', async () => {
    const { asked, answers, el, settle, text } = await setup();
    expect(asked).toEqual([{ day: undefined, part: 0, siteId: '' }]);
    answers[0]!(list('Lena M.'));
    await settle();
    expect(text('attendance.all')).toBe('1 Person');
    const site = el.querySelector<HTMLSelectElement>('[data-e2e="attendance.site"]')!;
    for (const id of ['s', 'l']) {
      site.value = id;
      site.dispatchEvent(new Event('change'));
      await settle();
    }
    expect(asked.slice(1).map((r) => r.siteId)).toEqual(['s', 'l']);
    answers[2]!(list('Tim A.'));
    await settle();
    answers[1]!(list('Leo K.', { site: { id: 's', name: 'Spielhausen' } }));
    await settle();
    expect(text('attendance.person')).toBe('Tim A.');
    expect(text('attendance.title')).toContain('Lernwil');
  });

  it('reads another day from its morning on, and nothing for a day that does not exist', async () => {
    const { asked, answers, el, printed, settle, text } = await setup();
    answers[0]!(list('Lena M.'));
    await settle();
    const day = el.querySelector<HTMLInputElement>('[data-e2e="attendance.day"]')!;
    const type = async (text: string) => {
      day.value = text;
      day.dispatchEvent(new Event('input'));
      await settle();
    };
    await type('14.01.20');
    expect(asked).toHaveLength(1);
    await type('14.01.2027');
    expect(asked.at(-1)).toEqual({ day: { year: 2027, month: 1, day: 14 }, part: 1, siteId: '' });
    const options = [...el.querySelectorAll('[data-e2e="attendance.part"] option')].map((o) => o.textContent.trim());
    expect(options).toEqual(['Vormittag', 'Mittag', 'Nachmittag']);
    el.querySelector<HTMLButtonElement>('[data-e2e="attendance.toNow"]')!.click();
    await settle();
    expect(asked.at(-1)).toEqual({ day: undefined, part: 0, siteId: '' });

    // The file is of the week and the site that were chosen, although their list is still on the way.
    await type('23.02.2027');
    const site = el.querySelector<HTMLSelectElement>('[data-e2e="attendance.site"]')!;
    site.value = 's';
    site.dispatchEvent(new Event('change'));
    await settle();
    expect(text('attendance.print')).toContain('Spielhausen');
    el.querySelector<HTMLButtonElement>('[data-e2e="attendance.print"]')!.click();
    await settle();
    expect(printed).toEqual([[{ year: 2027, month: 2, day: 22 }, 's']]);
    expect(text('attendance.print.failed')).toBeTruthy();
  });

  it('shows no number to a reader who does not see everybody, after school nobody counts, and a failed read keeps the last list', async () => {
    const { answers, changes, settle, text } = await setup();
    answers[0]!(list('Lena M.', { noNumbers: true, askName: 'Petra Lang' }));
    await settle();
    expect(text('attendance.all')).toBeUndefined();
    expect(text('attendance.group.head')).toBe('Primarschule');
    expect(text('attendance.ask')).toContain('Petra Lang');
    changes.update((n) => n + 1);
    await settle();
    answers[1]!(null);
    await settle();
    expect(text('attendance.stale')).toContain('14:00');
    expect(text('attendance.person')).toBe('Lena M.');
    changes.update((n) => n + 1);
    await settle();
    answers[2]!(
      list('', {
        clock: '17:10',
        dayUntil: '16:00',
        phase: AttendancePhase.ATTENDANCE_PHASE_AFTER,
        part: 0,
        groups: [],
        justLeft: [person('Lena M.')],
      }),
    );
    await settle();
    expect(text('attendance.after')).toContain('16:00');
    expect(text('attendance.all')).toBeUndefined();
    expect(text('attendance.beside.left')).toContain('Lena M.');
  });

  it('says what to do when nothing could be loaded', async () => {
    const { answers, settle, text } = await setup();
    answers[0]!(null);
    await settle();
    expect(text('attendance.failed')).toContain('Notfallordner');
  });
});
