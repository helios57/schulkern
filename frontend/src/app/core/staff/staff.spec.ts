import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  DayPart,
  GetMyStaffWeekResponse,
  ListStaffPlansResponse,
  StaffPresence,
} from '../../../gen/schulkern/core/v1/staff_plan';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { SessionStore } from '../rpc/session.store';
import { shellDictionary } from '../shell/shell.i18n';
import { MyStaffWeekPage } from './my-week.page';
import { StaffApi } from './staff.api';
import { staffDictionary } from './staff.i18n';
import { StaffMemberPage } from './staff-member.page';
import { StaffPlanPage } from './staff-plan.page';

const JAN = (day: number): LocalDate => ({ year: 2027, month: 1, day });
const PLACES = {
  sites: [
    { id: 'l', name: 'Lernwil' },
    { id: 's', name: 'Spielhausen' },
  ],
  levels: [
    { id: 'p', name: 'Primarschule' },
    { id: 'o', name: 'Orientierungsschule' },
  ],
  hasMidday: true,
};
const here = (day: number, siteId = 'l', levelId = 'p'): StaffPresence =>
  StaffPresence.fromPartial({ day: JAN(day), part: DayPart.DAY_PART_MORNING, there: true, siteId, levelId });
const petra = (...presences: StaffPresence[]) =>
  ListStaffPlansResponse.fromPartial({
    places: PLACES,
    weeks: [{ person: { id: 'petra', firstName: 'Petra', lastName: 'Lang' }, presences }],
  });

/** An answer that the test gives when it wants to. */
interface Asked<T> {
  week: LocalDate;
  answer: (a: T) => void;
  fail: () => void;
}

async function open<P, T>(page: Type<P>, method: 'plans' | 'mine', params: Record<string, string> = {}) {
  const asked: Asked<T>[] = [];
  const me = signal({ today: JAN(11) });
  const choice = signal({ siteId: '', levelId: '' });
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap(params)) } },
      {
        provide: StaffApi,
        useValue: {
          changes: signal(0),
          choice,
          [method]: (week: LocalDate) =>
            new Promise<T>((answer, reject) => asked.push({ week, answer, fail: () => reject(new Error('offline')) })),
        },
      },
      {
        provide: SessionStore,
        useValue: { view: signal(Role.ROLE_SCHOOL_ADMIN), features: signal([]), connected: signal(true), me },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('staff', staffDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('shell', shellDictionary);
  const fixture = TestBed.createComponent(page);
  fixture.autoDetectChanges();
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let i = 0; i < 4; i++) await fixture.whenStable();
  };
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const texts = (id: string) => all(id).map((e) => e.textContent.replace(/\s+/g, ' ').trim());
  const click = async (id: string, at = 0) => {
    all(id)[at]!.click();
    await settle();
  };
  const type = async (id: string, value: string) => {
    const field = all(id)[0] as HTMLInputElement;
    field.value = value;
    field.dispatchEvent(new Event('input'));
    await settle();
  };
  return { asked, me, choice, el, settle, all, texts, click, type };
}

describe('StaffPlanPage', () => {
  it('shows a week only with its own answer: while another one loads or fails, nobody reads as free', async () => {
    const { asked, el, settle, texts, click } = await open<StaffPlanPage, ListStaffPlansResponse>(
      StaffPlanPage,
      'plans',
    );
    asked[0]!.answer(petra(here(11)));
    await settle();
    const monday = texts('staff.row.day');
    expect(monday[0]).toBe('V Lernwil');
    expect(monday[1]).toBe('frei');
    await click('staff.week.after');
    expect(asked[1]!.week).toEqual(JAN(18));
    expect(texts('staff.row.day')).toEqual(monday);
    expect(el.querySelector('.sk-over')!.textContent).toContain('11.01.2027');
    asked[1]!.fail();
    await settle();
    expect(texts('staff.row.day')).toEqual(monday);
    expect(el.querySelector('.sk-over')!.textContent).toContain('11.01.2027');
    // One more week on, although the one before did not load.
    await click('staff.week.after');
    expect(asked[2]!.week).toEqual(JAN(25));
    asked[2]!.answer(petra(here(26)));
    await settle();
    expect(texts('staff.row.day')[0]).toBe('frei');
    expect(texts('staff.row.day')[1]).toBe('V Lernwil');
    expect(el.querySelector('.sk-over')!.textContent).toContain('25.01.2027');
  });

  it('shows everybody when the week does not have the level that was chosen', async () => {
    const { asked, choice, settle, texts } = await open<StaffPlanPage, ListStaffPlansResponse>(StaffPlanPage, 'plans');
    choice.set({ siteId: 's', levelId: 'o' });
    asked[0]!.answer(petra(here(11, 's', 'p'), here(12, 'l', 'o')));
    await settle();
    // Nobody works with the Orientierungsschule at Spielhausen: the filter shows all levels, and so do the rows and the numbers.
    expect(texts('staff.row.name')).toEqual(['Petra Lang']);
    expect(texts('staff.totals.day')[0]).toContain('V 1');
    expect(texts('staff.totals.day')[1]).toContain('V 0');
  });
});

describe('StaffChanges', () => {
  const week = (day: number) =>
    GetMyStaffWeekResponse.fromPartial({
      places: PLACES,
      week: {
        person: { id: 'me' },
        presences: [here(day)],
        absences: [
          { id: 'a', version: 1n, firstDay: JAN(13), lastDay: JAN(13), parts: [DayPart.DAY_PART_MORNING] },
          { id: 'b', version: 1n, firstDay: JAN(20), lastDay: JAN(20), parts: [DayPart.DAY_PART_MORNING] },
        ],
      },
    });

  it('keeps the week with its answer', async () => {
    const { asked, settle, texts, click } = await open<MyStaffWeekPage, GetMyStaffWeekResponse>(
      MyStaffWeekPage,
      'mine',
    );
    expect(texts('staff.changes.day')).toEqual([]);
    asked[0]!.answer(week(11));
    await settle();
    const before = texts('staff.changes.day');
    expect(before[0]).toContain('Primarschule');
    await click('staff.changes.after');
    expect(texts('staff.changes.day')).toEqual(before);
    asked[1]!.fail();
    await settle();
    expect(texts('staff.changes.day')).toEqual(before);
    expect(texts('staff.changes.week')[0]).toContain('11.01.2027');
  });

  it('asks before the form of another absence takes the place of what is typed', async () => {
    const { asked, settle, all, click, type } = await open<MyStaffWeekPage, GetMyStaffWeekResponse>(
      MyStaffWeekPage,
      'mine',
    );
    asked[0]!.answer(week(11));
    await settle();
    const last = () => (all('staff.away.last')[0] as HTMLInputElement | undefined)?.value;
    // Without a change nobody is asked.
    await click('staff.absence.change', 0);
    await click('staff.absence.change', 1);
    expect(last()).toBe('20.01.2027');
    await type('staff.away.last', '22.01.2027');
    await click('staff.absence.change', 0);
    expect(last()).toBe('22.01.2027');
    await click('shell.leave.stay');
    expect(last()).toBe('22.01.2027');
    await click('staff.absence.change', 0);
    await click('shell.leave.go');
    expect(last()).toBe('13.01.2027');
  });
});

describe('StaffMemberPage', () => {
  it('keeps what is typed when the session renews its day', async () => {
    const { asked, me, settle, all, type } = await open<StaffMemberPage, ListStaffPlansResponse>(
      StaffMemberPage,
      'plans',
    );
    asked[0]!.answer(ListStaffPlansResponse.fromPartial({ places: PLACES }));
    await settle();
    await type('staff.member.firstName', 'Nina');
    me.set({ today: JAN(11) });
    await settle();
    asked[1]?.answer(ListStaffPlansResponse.fromPartial({ places: PLACES }));
    await settle();
    expect(asked.length).toBeGreaterThan(1);
    expect((all('staff.member.firstName')[0] as HTMLInputElement).value).toBe('Nina');
  });
});
