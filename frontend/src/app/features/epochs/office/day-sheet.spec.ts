import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, provideNgGoRpc } from 'nggorpc';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Epoch, EpochDates } from '../../../../gen/schulkern/epochs/v1/catalog';
import {
  DaySheetCell,
  DaySheetStudent,
  DaySheetWindow,
  GetDaySheetResponse,
  NotThereMark,
} from '../../../../gen/schulkern/epochs/v1/daysheet';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import {
  cellTexts,
  classesOf,
  inClass,
  isoOf,
  localDateOf,
  markKey,
  refusalKey,
  weekdayOfIso,
  windowLabel,
} from './day-sheet';
import { DaySheetApi } from './day-sheet.api';
import { DaySheetPage } from './day-sheet.page';

const student = (id: string, name: string, className: string, canMark: boolean, cells: DaySheetCell[] = []) =>
  DaySheetStudent.fromPartial({ studentId: id, name, className, canMark, cells });

// UJ-17.S64: the pure parts of Tagblatt.
describe('Tagblatt (slice 2E.6)', () => {
  it('writes and reads a day as 2026-11-02', () => {
    expect(isoOf({ year: 2026, month: 11, day: 2 })).toBe('2026-11-02');
    expect(isoOf(undefined)).toBe('');
    expect(localDateOf('2026-11-02')).toEqual({ year: 2026, month: 11, day: 2 });
    expect(localDateOf('02.11.2026')).toBeUndefined();
    expect(weekdayOfIso('2026-11-02')).toBe(1);
    expect(weekdayOfIso('2026-11-08')).toBe(7);
  });

  it('names a refusal of the server by its code and any other failure in general words', () => {
    expect(refusalKey('fixed_block')).toBe('epochs.ds.error.fixed_block');
    expect(refusalKey('outside_epoch')).toBe('epochs.ds.error.outside_epoch');
    expect(refusalKey('student')).toBe('epochs.ds.error.student');
    expect(refusalKey('internal')).toBe('epochs.ds.error.failed');
  });

  it('labels a window by its position and a fixed block by its label', () => {
    expect(windowLabel(DaySheetWindow.fromPartial({ position: 5, number: 4 }))).toBe('W4');
    expect(windowLabel(DaySheetWindow.fromPartial({ position: 3, fixed: true, label: 'Coaching' }))).toBe('Coaching');
    expect(markKey('s', 'w')).toBe('s|w');
  });

  it('filters the students by class and names their offerings in a window, with the own times', () => {
    const list = [
      student('a', 'Lara Wenger', 'OS 7/8', true, [
        DaySheetCell.fromPartial({ windowId: 'w1', title: 'Holzwerkstatt II' }),
        DaySheetCell.fromPartial({ windowId: 'w2', title: 'Zeichnen', times: '14:30–15:00' }),
      ]),
      student('b', 'Ben Kaufmann', '5./6. Klasse', false),
    ];
    expect(classesOf(list)).toEqual(['OS 7/8', '5./6. Klasse']);
    expect(inClass(list, '').map((s) => s.studentId)).toEqual(['a', 'b']);
    expect(inClass(list, '5./6. Klasse').map((s) => s.studentId)).toEqual(['b']);
    expect(cellTexts(list[0]!, 'w1')).toEqual(['Holzwerkstatt II']);
    expect(cellTexts(list[0]!, 'w2')).toEqual(['Zeichnen (14:30–15:00)']);
    expect(cellTexts(list[1]!, 'w1')).toEqual([]);
  });
});

describe('the Tagblatt page', () => {
  const windows = [
    DaySheetWindow.fromPartial({ id: 'w1', position: 1, startsAt: '08:30', endsAt: '09:30' }),
    DaySheetWindow.fromPartial({
      id: 'w3',
      position: 3,
      startsAt: '11:00',
      endsAt: '11:45',
      fixed: true,
      label: 'Coaching',
    }),
  ];
  const answer = GetDaySheetResponse.fromPartial({
    epochs: [
      Epoch.fromPartial({
        id: 'e2',
        number: 2,
        dates: EpochDates.fromPartial({
          firstDay: { year: 2026, month: 10, day: 26 },
          lastDay: { year: 2026, month: 12, day: 18 },
        }),
      }),
    ],
    epoch: Epoch.fromPartial({
      id: 'e2',
      number: 2,
      dates: EpochDates.fromPartial({
        firstDay: { year: 2026, month: 10, day: 26 },
        lastDay: { year: 2026, month: 12, day: 18 },
      }),
    }),
    date: { year: 2026, month: 11, day: 2 },
    weekday: 1,
    windows,
    students: [student('a', 'Lara Wenger', 'OS 7/8', true), student('b', 'Ben Kaufmann', '5./6. Klasse', false)],
  });
  const calls: string[] = [];

  async function render(role: Role, refuse?: string, sheet = () => Promise.resolve(answer)) {
    calls.length = 0;
    const api = {
      changes: () => 0,
      sheet: () => (refuse ? Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, refuse)) : sheet()),
      marks: () =>
        Promise.resolve([
          NotThereMark.fromPartial({
            studentId: 'a',
            windowId: 'w1',
            position: 1,
            studentName: 'Lara Wenger',
            markedByName: 'Andrea Brunner',
          }),
        ]),
      mark: (...args: unknown[]) => Promise.resolve(void calls.push(`mark ${String(args[0])}`)),
      unmark: (...args: unknown[]) => Promise.resolve(void calls.push(`unmark ${String(args[0])}`)),
      pdf: () => Promise.reject(new Error('no file here')),
    };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideNgGoRpc(), SessionStore, { provide: DaySheetApi, useValue: api }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    TestBed.inject(SessionStore).me.set({
      userId: '0198',
      firstName: 'Andrea',
      lastName: 'Brunner',
      email: 'andrea@example.ch',
      roles: [role],
      features: ['epochs'],
      today: { year: 2026, month: 11, day: 2 },
      appearance: undefined,
      locale: 'de-CH',
      env: 'development',
      build: 'dev',
      appearanceVersion: 0n,
      device: '',
      gradeLabels: [],
      yearReports: false,
      weekPlans: false,
      chores: false,
      studyTimeName: '',
      roleNames: [],
    });
    const fixture = TestBed.createComponent(DaySheetPage);
    // The sheet and then the marks arrive one after the other.
    const settle = async () => {
      for (let i = 0; i < 6; i++) {
        await Promise.resolve();
        fixture.detectChanges();
        await fixture.whenStable();
      }
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    return {
      el,
      settle,
      at: (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`),
      all: (id: string) => [...el.querySelectorAll<HTMLInputElement>(`[data-e2e="${id}"]`)],
    };
  }

  it('opens on today inside the epoch with the students, the count and the marks, and the switch of a student she may mark', async () => {
    const page = await render(Role.ROLE_SECRETARY);
    expect((page.at('ds.date') as HTMLInputElement).value).toBe('2026-11-02');
    expect(page.at('ds.count')?.textContent).toContain('1 nicht da');
    expect(page.all('ds.row')).toHaveLength(2);
    const toggles = page.all('ds.toggle');
    expect(toggles[0]!.checked).toBe(true);
    expect(toggles[0]!.disabled).toBe(false);
    expect(toggles[1]!.disabled).toBe(true);
    expect(page.at('ds.readonly')).not.toBeNull();
    expect(page.at('ds.marks')?.textContent).toContain('Andrea Brunner');
  });

  it('sends a mark and its removal for the student of the row', async () => {
    const page = await render(Role.ROLE_TEACHER);
    const toggle = page.all('ds.toggle')[0]!;
    toggle.checked = false;
    toggle.dispatchEvent(new Event('change'));
    await Promise.resolve();
    expect(calls).toEqual(['unmark a']);
  });

  it('shows no mark and no absence of another date, whatever order the answers come in', async () => {
    const waiting: ((d: GetDaySheetResponse) => void)[] = [];
    let late = false;
    const page = await render(Role.ROLE_SECRETARY, undefined, () =>
      late ? new Promise((resolve) => waiting.push(resolve)) : Promise.resolve(answer),
    );
    late = true;
    const pick = async (date: string) => {
      const field = page.at('ds.date') as HTMLInputElement;
      field.value = date;
      field.dispatchEvent(new Event('change'));
      await page.settle();
    };
    await pick('2026-11-03');
    expect(page.at('ds.list')).toBeNull();
    await pick('2026-11-04');
    const lara = (className: string) =>
      GetDaySheetResponse.fromPartial({ ...answer, students: [student('a', 'Lara Wenger', className, true)] });
    waiting[1]!(lara('zweite'));
    await page.settle();
    waiting[0]!(lara('erste'));
    await page.settle();
    expect(page.at('ds.row.class')?.textContent).toBe('zweite');
    expect(page.at('ds.marks')).not.toBeNull();
  });

  it('says in words that a date outside an epoch is refused, and shows no list', async () => {
    const page = await render(Role.ROLE_SECRETARY, 'outside_epoch');
    expect(page.at('ds.error')?.textContent).toContain('Das Datum liegt in keiner Epoche.');
    expect(page.at('ds.list')).toBeNull();
  });
});
