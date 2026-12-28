import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { provideNgGoRpc } from 'nggorpc';
import {
  Absence,
  AbsenceClass,
  AbsenceHalf,
  AbsenceState,
  ListAbsencesResponse,
} from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { AbsencesApi } from './absences.api';
import { absencesDictionary } from './absences.i18n';
import { AbsenceDayPage } from './day.page';

const day = (date: number) => ({ year: 2027, month: 1, day: date });
const classes = [
  AbsenceClass.fromPartial({ id: 'c34', name: '3./4. Klasse' }),
  AbsenceClass.fromPartial({ id: 'c56', name: '5./6. Klasse' }),
];
const absence = (id: string, studentName: string, className: string, patch: Partial<Absence> = {}) =>
  Absence.fromPartial({
    id,
    studentId: studentName,
    studentName,
    className,
    firstDay: day(11),
    lastDay: day(13),
    half: AbsenceHalf.ABSENCE_HALF_DAY,
    category: { id: 'ill', builtin: 'ILLNESS', label: '' },
    reportedBy: 'Mirjam Keller',
    state: AbsenceState.ABSENCE_STATE_ACTIVE,
    version: 1n,
    changeable: true,
    ...patch,
  });
const leo = absence('a', 'Leo Keller', '3./4. Klasse');
const mael = absence('b', 'Mael Wyss', '5./6. Klasse');
const listOf = (...absences: Absence[]) => ListAbsencesResponse.fromPartial({ absences, classes });

// UJ-03.E15: what the page of a day shows while its answers come late, in another order, or change under an open form.
describe('the absences of a day', () => {
  /** Every call waits until the test answers it. */
  async function open(url = '/absences') {
    const changes = signal(0);
    const calls: { day: LocalDate; classId: string; answer: (list: ListAbsencesResponse) => void }[] = [];
    const api = {
      changes,
      list: vi.fn(
        (d: LocalDate, classId: string) =>
          new Promise<ListAbsencesResponse>((answer) => calls.push({ day: d, classId, answer })),
      ),
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: 'absences', component: AbsenceDayPage }]),
        provideNgGoRpc(),
        SessionStore,
        { provide: AbsencesApi, useValue: api },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('absences', absencesDictionary);
    await i18n.register('settings', settingsDictionary);
    TestBed.inject(SessionStore).me.set({
      userId: '0198',
      firstName: 'Andrea',
      lastName: 'Brunner',
      email: 'andrea@example.ch',
      roles: [Role.ROLE_SECRETARY],
      features: ['absences'],
      today: day(11),
      appearance: undefined,
      locale: 'de-CH',
      env: 'development',
      build: 'dev',
      appearanceVersion: 0n,
      device: '',
      gradeLabels: [],
      roleNames: [],
      yearReports: false,
      weekPlans: false,
      chores: false,
      studyTimeName: '',
    });
    const harness = await RouterTestingHarness.create(url);
    const el = harness.routeNativeElement!;
    document.body.append(el);
    const settle = async () => {
      for (let turn = 0; turn < 10; turn++) await harness.fixture.whenStable();
    };
    await settle();
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const enter = async (id: string, value: string, event: string) => {
      const field = at(id) as HTMLInputElement;
      field.value = value;
      field.dispatchEvent(new Event(event));
      await settle();
    };
    return {
      calls,
      at,
      settle,
      answer: async (n: number, list: ListAbsencesResponse) => {
        calls[n]!.answer(list);
        await settle();
      },
      live: async () => {
        changes.update((n) => n + 1);
        await settle();
      },
      names: () => [...el.querySelectorAll('[data-e2e="absences.item.title"]')].map((x) => x.textContent!.trim()),
      click: async (id: string) => {
        at(id)!.click();
        await settle();
      },
      type: (id: string, text: string) => enter(id, text, 'input'),
      pick: (id: string, value: string) => enter(id, value, 'change'),
      go: async (to: string) => {
        await TestBed.inject(Router).navigateByUrl(to);
        await settle();
      },
      url: () => TestBed.inject(Router).url,
    };
  }

  it('shows no child under a day that is not hers, whatever order the answers come in', async () => {
    const page = await open();
    await page.answer(0, listOf(leo));
    expect(page.names()).toEqual(['Leo Keller']);
    await page.click('absences.day.after');
    expect(page.names()).toEqual([]);
    expect(page.at('absences.day.count')).toBeNull();
    expect(page.at('absences.day.none')).toBeNull();
    await page.click('absences.day.after');
    expect(page.calls.map((c) => c.day.day)).toEqual([11, 12, 13]);
    await page.answer(2, listOf(mael));
    await page.answer(1, listOf(leo));
    expect(page.names()).toEqual(['Mael Wyss']);
  });

  it('counts the children, not the reports', async () => {
    const page = await open();
    await page.answer(
      0,
      listOf(
        absence('a', 'Leo Keller', '3./4. Klasse', { half: AbsenceHalf.ABSENCE_HALF_MORNING }),
        absence('c', 'Leo Keller', '3./4. Klasse', { half: AbsenceHalf.ABSENCE_HALF_AFTERNOON }),
      ),
    );
    expect(page.names()).toHaveLength(2);
    expect(page.at('absences.day.count')?.textContent).toMatch(/^1 /);
  });

  it('keeps an open change with what was typed while its class is chosen, and closes it with another one', async () => {
    const page = await open();
    await page.answer(0, listOf(leo, mael));
    await page.click('absences.item.change');
    await page.click('absences.change.back');
    await page.type('absences.change.day', '12.01.2027');
    await page.pick('absences.day.class', 'c34');
    const typed = () => (page.at('absences.change.day') as HTMLInputElement | null)?.value;
    expect(typed()).toBe('12.01.2027');
    expect(page.at('absences.change.form')?.textContent).not.toContain('gibt es nicht mehr');
    await page.answer(1, listOf(leo));
    expect(typed()).toBe('12.01.2027');

    await page.pick('absences.day.class', 'c56');
    await page.click('shell.leave.go');
    expect(page.at('absences.change.form')).toBeNull();
    await page.answer(2, listOf(mael));
    expect(page.names()).toEqual(['Mael Wyss']);
  });

  it('keeps the row of a withdrawn absence while its change is open, and only then says that it is gone', async () => {
    const page = await open();
    await page.answer(0, listOf(leo, mael));
    await page.click('absences.item.change');
    await page.live();
    expect(page.at('absences.change.form')?.textContent).not.toContain('gibt es nicht mehr');
    await page.answer(1, listOf(mael));
    expect(page.names()).toEqual(['Leo Keller', 'Mael Wyss']);
    expect(page.at('absences.change.form')?.textContent).toContain('gibt es nicht mehr');
  });

  it('writes the day into the address and follows it', async () => {
    const page = await open('/absences?day=2027-01-15');
    expect(page.calls.at(-1)!.day.day).toBe(15);
    await page.click('absences.day.after');
    expect(page.url()).toBe('/absences?day=2027-01-18');
    await page.type('absences.day.date', '1.2.2027');
    expect(page.url()).toBe('/absences?day=2027-02-01');
    expect((page.at('absences.day.date') as HTMLInputElement).value).toBe('1.2.2027');
    await page.go('/absences?day=2027-01-13');
    expect(page.calls.at(-1)!.day).toEqual(day(13));
    expect((page.at('absences.day.date') as HTMLInputElement).value).toBe('13.01.2027');
    await page.click('absences.day.today');
    expect(page.url()).toBe('/absences');
    expect(page.calls.at(-1)!.day).toEqual(day(11));
  });

  it('asks before another day or class closes a change with something typed in it', async () => {
    const page = await open();
    await page.answer(0, listOf(leo, mael));
    await page.click('absences.item.change');
    // Nothing is chosen yet: another day opens at once.
    await page.click('absences.day.after');
    expect(page.url()).toContain('2027-01-12');
    await page.answer(1, listOf(leo, mael));
    await page.click('absences.item.change');
    await page.click('absences.change.withdraw');
    const kept = async (go: () => Promise<void>) => {
      await go();
      expect(page.url()).toContain('2027-01-12');
      await page.click('shell.leave.stay');
      expect(page.at('absences.change.form')).not.toBeNull();
    };
    await kept(() => page.click('absences.day.after'));
    await kept(() => page.type('absences.day.date', '14.01.2027'));
    expect((page.at('absences.day.date') as HTMLInputElement).value).toBe('12.01.2027');
    await kept(() => page.pick('absences.day.class', 'c56'));
    expect((page.at('absences.day.class') as HTMLSelectElement).value).toBe('');
    await page.pick('absences.day.class', 'c56');
    await page.click('shell.leave.go');
    expect(page.at('absences.change.form')).toBeNull();
    expect(page.calls.at(-1)!.classId).toBe('c56');
  });
});
