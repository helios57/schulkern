import { Type, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, provideNgGoRpc } from 'nggorpc';
import { Subject } from 'rxjs';
import {
  GetFamilyMealsResponse,
  GetKitchenDayResponse,
  KitchenTagState,
  MealBillingMode,
  MealDayState,
  MealMenu,
  MealPeriod,
  MealPlan,
  MealRules,
  MealSettings,
  MealSingle,
  MealSubscription,
  StudentMeals,
} from '../../../gen/schulkern/meals/v1/meals';
import { GetMyStaffMealsResponse, MenuDish, MenuWeek } from '../../../gen/schulkern/meals/v1/menu';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED, SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { Unsaved } from '../../core/unsaved';
import { KeptLists } from './kept-lists';
import { KitchenPage } from './kitchen.page';
import { MealForm } from './meal-form';
import { MealsApi } from './meals.api';
import { mealsDictionary } from './meals.i18n';
import { MenuApi } from './menu.api';
import { FamilyMealsPage } from './family.page';
import { MenuPage } from './menu.page';
import { MealSettingsCard } from './settings-card';
import { StaffForm } from './staff-form';
import { StaffWeekly } from './staff-weekly';
import { StudentMealsView } from './student-meals';

// The pages of the lunch while something else changes: what was typed stays, and what came of a button stands beside it.

const day = (d: number, month = 11) => ({ year: 2026, month, day: d });
const sites = [
  { siteId: 'a', name: 'Lernwil', weekdays: [1, 2, 3, 4, 5] },
  { siteId: 'b', name: 'Spielhausen', weekdays: [1, 2, 3, 4, 5] },
];
/** New objects at each call, as after every reload. */
const rules = (first = 3) =>
  MealRules.fromPartial({
    priceRappen: 950n,
    cutoff: '08:00',
    firstOpenDay: day(first),
    sites,
    periods: [MealPeriod.MEAL_PERIOD_YEAR, MealPeriod.MEAL_PERIOD_MONTH],
  });
const abo = (id: string, weekdays: number[]) =>
  MealSubscription.fromPartial({
    subscriptionId: id,
    weekdays,
    menu: MealMenu.MEAL_MENU_VEGETARIAN,
    period: MealPeriod.MEAL_PERIOD_MONTH,
    siteId: 'a',
    firstDay: day(3),
  });
const leo = (subscription?: MealSubscription) =>
  StudentMeals.fromPartial({
    studentId: 'leo',
    firstName: 'Leo',
    siteId: 'a',
    mayWeekdays: true,
    subscriptions: subscription ? [subscription] : [],
    days: [10, 12].map((d) => ({
      day: day(d),
      state: MealDayState.MEAL_DAY_STATE_ON,
      menu: MealMenu.MEAL_MENU_VEGETARIAN,
      canCancel: true,
    })),
  });

describe('the pages of the lunch', () => {
  async function render<T>(page: Type<T>, provide: Type<unknown>, api: object, inputs: Record<string, unknown> = {}) {
    const events = new Subject<unknown>();
    const asked: string[] = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        {
          provide: EventStream,
          useValue: {
            of: (type: string) => {
              asked.push(type);
              return type === SETTINGS_CHANGED ? events : new Subject();
            },
            snapshots: new Subject(),
          },
        },
        { provide, useValue: api },
        KeptLists,
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('meals', mealsDictionary);
    await i18n.register('settings', settingsDictionary);
    const connected = signal(true);
    // The kitchen alone asks for it; the other pages come without a session.
    if ((page as unknown) === KitchenPage)
      Object.defineProperty(TestBed.inject(SessionStore), 'connected', { value: connected });
    const fixture: ComponentFixture<T> = TestBed.createComponent(page);
    for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const settle = async () => {
      for (let i = 0; i < 20; i++) await Promise.resolve();
      await fixture.whenStable();
    };
    const press = async (id: string, within: Element = el) => {
      within.querySelector<HTMLElement>(`[data-e2e="${id}"]`)!.click();
      await settle();
    };
    const type = async (id: string, text: string, event = 'input') => {
      const input = at(id) as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event(event));
      await settle();
    };
    await settle();
    return { fixture, el, at, press, type, settle, events, connected };
  }

  it('keeps the form of a subscription as typed when the lunch is read again, and changes the one it was opened with', async () => {
    const sent: { id: string; plan: MealPlan }[] = [];
    const api = {
      quote: () => Promise.resolve({ lines: [], meals: 0, totalRappen: 0n }),
      change: (_: string, id: string, plan: MealPlan) => {
        sent.push({ id, plan });
        return Promise.reject(new GrpcError(GrpcStatus.NOT_FOUND, 'subscription'));
      },
    };
    const { fixture, at, press, type } = await render(MealForm, MealsApi, api, {
      student: leo(abo('one', [2, 4])),
      rules: rules(),
      subscription: abo('one', [2, 4]),
      staff: true,
    });
    await press('meals.form.day-1');
    await press('meals.form.menu-3');
    await type('meals.form.site', 'b', 'change');
    await type('meals.form.first', '17.11.2026');
    await type('meals.form.message', 'Ab jetzt auch Montag');
    // Somebody else changed the lunch: new objects, another subscription, another first open day.
    fixture.componentRef.setInput('student', leo(abo('two', [5])));
    fixture.componentRef.setInput('rules', rules(4));
    fixture.componentRef.setInput('subscription', abo('two', [5]));
    await fixture.whenStable();
    expect((at('meals.form.day-1') as HTMLInputElement).checked).toBe(true);
    expect((at('meals.form.day-5') as HTMLInputElement).checked).toBe(false);
    expect((at('meals.form.first') as HTMLInputElement).value).toBe('17.11.2026');
    await press('meals.form.save');
    expect(sent).toEqual([
      {
        id: 'one',
        plan: expect.objectContaining({
          weekdays: [1, 2, 4],
          menu: MealMenu.MEAL_MENU_VEGAN,
          siteId: 'b',
          firstDay: day(17),
        }) as MealPlan,
      },
    ]);
    // Refused at the button, with what to do; the typed text stays.
    expect(at('meals.form.error')!.textContent).toContain('Das Abo wurde inzwischen geändert.');
    expect((at('meals.form.message') as HTMLTextAreaElement).value).toBe('Ab jetzt auch Montag');
  });

  it('keeps the site and the guest of a staff booking', async () => {
    const mine = () => GetMyStaffMealsResponse.fromPartial({ name: 'Lukas Meier', rules: rules(), meals: [] });
    const { at, type, press, events, settle } = await render(StaffForm, MenuApi, fakeMenu({ mine }));
    await type('staff.site', 'b', 'change');
    await press('staff.guest');
    await type('staff.guest.name', 'Frau Muster');
    events.next({});
    await settle();
    expect((at('staff.site') as HTMLSelectElement).value).toBe('b');
    expect((at('staff.guest.name') as HTMLInputElement).value).toBe('Frau Muster');
  });

  it('leaves a guardian the menu and the single days where the office enters the weekdays, and says what a month costs', async () => {
    const flat = MealRules.fromPartial({
      ...rules(),
      weekdaysByOffice: true,
      officePhone: '+41260000100',
      billing: {
        mode: MealBillingMode.MEAL_BILLING_MODE_FLAT,
        rates: [
          { weekdays: 0, priceRappen: 950n },
          { weekdays: 2, priceRappen: 7500n },
        ],
      },
      nextBilling: {
        mode: MealBillingMode.MEAL_BILLING_MODE_PER_MEAL,
        validFrom: { year: 2027, month: 2, day: 1 },
      },
    });
    const month = (m: number, year = 2026) => ({ year, month: m, day: 1 });
    const singles = [
      { month: month(11), mode: MealBillingMode.MEAL_BILLING_MODE_FLAT, included: true },
      { month: month(12), mode: MealBillingMode.MEAL_BILLING_MODE_FLAT, priceRappen: 950n },
      { month: month(2, 2027), mode: MealBillingMode.MEAL_BILLING_MODE_PER_MEAL, priceRappen: 900n },
      { month: month(3, 2027), mode: MealBillingMode.MEAL_BILLING_MODE_NONE },
    ].map((m) => MealSingle.fromPartial(m));
    const hers = {
      // Friday is no day with lunch at her site: it costs nothing.
      ...leo(abo('one', [2, 4, 5])),
      mayWeekdays: false,
      endDays: [day(30)],
      showsBilling: true,
      singleMeals: singles,
    };
    flat.sites[0]!.weekdays = [1, 2, 4];
    const { el, at, type, fixture } = await render(StudentMealsView, MealsApi, {}, { student: hers, rules: flat });
    expect(at('meals.byOffice')!.textContent).toContain('Die Wochentage trägt das Sekretariat ein.');
    expect(at('meals.byOffice.call')!.getAttribute('href')).toBe('tel:+41260000100');
    expect(at('meals.edit')!.textContent).toContain('Menü ändern');
    expect(at('meals.end')).toBeNull();
    expect(at('meals.subscription')!.textContent).toContain('CHF 75.00 pro Monat');
    expect(at('meals.subscription')!.textContent).toContain('CHF 9.50 pro Mahlzeit');
    expect(at('meals.extra.help')!.textContent).toContain('inbegriffen');
    // It follows the month of the day that is typed.
    await type('meals.extra.date', '04.12.2026');
    expect(at('meals.extra.help')!.textContent).toContain('CHF 9.50');
    await type('meals.extra.date', '05.02.2027');
    expect(at('meals.extra.help')!.textContent).toContain('CHF 9.00');
    await type('meals.extra.date', '05.03.2027');
    expect(at('meals.extra.help')).toBeNull();
    // Not billed in Schulkern: no price and no bill anywhere.
    fixture.componentRef.setInput('rules', {
      ...flat,
      nextBilling: undefined,
      billing: { mode: MealBillingMode.MEAL_BILLING_MODE_NONE, rates: [], validFrom: undefined },
    });
    await fixture.whenStable();
    expect(el.textContent).not.toContain('CHF');
    expect(at('meals.bill')).toBeNull();
  });

  it('keeps what is typed for one person and shows nothing of it for the next', async () => {
    const lunch = (name: string) =>
      GetMyStaffMealsResponse.fromPartial({
        name,
        rules: rules(),
        mayWeekdays: true,
        days: [{ day: day(10), weekly: true, open: true }],
      });
    const saved: unknown[] = [];
    let refuse: Error | undefined = new GrpcError(GrpcStatus.ABORTED, 'stale');
    const api = fakeMenu({
      mine: (id = '') => lunch(id),
      saveWeekly: (l: unknown) => {
        saved.push(l);
        return refuse ? Promise.reject(refuse) : Promise.resolve();
      },
    });
    const { fixture, el, at, press, type, events, settle } = await render(StaffWeekly, MenuApi, api, {
      personId: 'Mia Praktikum',
    });
    await press('staff.weekly.edit');
    await press('staff.weekly.day-2');
    await type('staff.weekly.first', '17.11.2026');
    events.next({});
    await settle();
    expect((at('staff.weekly.first') as HTMLInputElement).value).toBe('17.11.2026');
    await press('staff.weekly.save');
    expect(at('staff.weekly.error')!.textContent).toContain('inzwischen');
    expect((at('staff.weekly.day-2') as HTMLInputElement).checked).toBe(true);
    refuse = undefined;
    await press('staff.weekly.save');
    expect(saved).toHaveLength(2);
    expect(saved[1]).toMatchObject({ personId: 'Mia Praktikum', weekdays: [2], firstDay: day(17) });
    expect(at('staff.weekly.form')).toBeNull();
    await press('staff.weekly.edit');
    fixture.componentRef.setInput('personId', 'Lukas Meier');
    await settle();
    expect(el.textContent).toContain('Lukas Meier');
    expect(at('staff.weekly.form')).toBeNull();
  });

  it('the office signs a colleague in and off for a single day', async () => {
    const calls: unknown[] = [];
    let refuse: Error | undefined = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'no_lunch_day');
    const meal = { staffMealId: 'm1', day: day(20), menu: 2, name: 'Mia Praktikum' };
    const api = fakeMenu({
      mine: (id = '') =>
        GetMyStaffMealsResponse.fromPartial({
          name: id,
          rules: rules(),
          mayWeekdays: true,
          withoutLogin: true,
          meals: [meal],
        }),
      book: (b: unknown) => {
        calls.push(b);
        return refuse ? Promise.reject(refuse) : Promise.resolve([]);
      },
      cancel: (...args: unknown[]) => {
        calls.push(args);
        return Promise.resolve([]);
      },
    });
    const { at, press, type, fixture } = await render(StaffWeekly, MenuApi, api, { personId: 'mia' });
    await press('staff.weekly.single.on');
    expect(calls).toEqual([]);
    await type('staff.weekly.single.date', '17.11.2026');
    await press('staff.weekly.single.menu-2');
    await press('staff.weekly.single.on');
    expect(at('staff.weekly.error')!.textContent).toContain('An diesem Tag gibt es kein Mittagessen.');
    expect((at('staff.weekly.single.date') as HTMLInputElement).value).toBe('17.11.2026');
    refuse = undefined;
    await press('staff.weekly.single.on');
    expect(calls[1]).toMatchObject({ personId: 'mia', day: day(17), ownMenu: 2, guestMenu: 0, guest: '' });
    expect((at('staff.weekly.single.date') as HTMLInputElement).value).toBe('');
    await press('staff.weekly.single.off');
    expect(calls[2]).toEqual(['m1', 'mia']);
    // Her own page has the form of the staff for it.
    fixture.componentRef.setInput('personId', '');
    await fixture.whenStable();
    expect(at('staff.weekly.single.form')).toBeNull();
  });

  it('says under the day what came of its button, and keeps the menu of a single meal', async () => {
    let answer: Promise<StudentMeals> = Promise.resolve(leo(abo('one', [2, 4])));
    const api = { cancel: () => answer };
    const { fixture, el, at, press, type } = await render(StudentMealsView, MealsApi, api, {
      student: leo(abo('one', [2, 4])),
      rules: rules(),
    });
    await type('meals.extra.menu', '3', 'change');
    const row = (d: string) => at(`meals.day-${d}.11.2026`)!;
    await press('meals.day.cancel', row('12'));
    expect(row('12').querySelector('[data-e2e="meals.note"]')!.textContent).toContain('Do 12.11.2026 ist abgemeldet.');
    expect(el.querySelectorAll('sk-save-note [data-e2e="meals.note"]')).toHaveLength(1);
    answer = Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'day_past'));
    await press('meals.day.cancel', row('10'));
    expect(row('10').querySelector('[data-e2e="meals.error"]')!.textContent!.trim()).not.toBe('');
    expect(row('12').querySelector('sk-save-note')).toBeNull();
    // An extra meal that is cancelled leaves the list: what came of it stands below.
    answer = Promise.resolve({ ...leo(abo('one', [2, 4])), days: leo().days.slice(0, 1) });
    fixture.componentInstance.changed.subscribe((next) => fixture.componentRef.setInput('student', next));
    await press('meals.day.cancel', row('12'));
    expect(at('meals.day-12.11.2026')).toBeNull();
    expect(at('meals.note')!.textContent).toContain('Do 12.11.2026 ist abgemeldet.');
    fixture.componentRef.setInput('student', leo(abo('two', [2])));
    await fixture.whenStable();
    expect((at('meals.extra.menu') as HTMLSelectElement).value).toBe('3');
  });

  it('takes back a subscription that has not begun, and shows the office the weekdays without lunch', async () => {
    const ended: unknown[] = [];
    const api = {
      withdraw: (_: string, id: unknown) => {
        ended.push(id);
        return Promise.resolve(leo());
      },
    };
    const student = StudentMeals.fromPartial({
      ...leo({ ...abo('one', [2, 4]), canWithdraw: true, notServedWeekdays: [4] }),
      toldNames: ['Mirjam Keller', 'Daniel Keller'],
    });
    const { at, press } = await render(StudentMealsView, MealsApi, api, { student, rules: rules(), staff: true });
    expect(at('meals.weekdaysNotServed')!.textContent).toContain('Am Standort Lernwil');
    expect(at('meals.weekdaysNotServed')!.textContent).toContain('Donnerstag');
    expect(at('meals.end')).toBeNull();
    await press('meals.withdraw');
    expect(at('meals.withdraw.form')!.textContent).toContain('Das Abo ab 03.11.2026 hat noch nicht begonnen.');
    expect(at('meals.withdraw.form')!.textContent).not.toContain('läuft dann weiter');
    await press('meals.withdraw.yes');
    expect(ended).toEqual(['one']);
    expect(at('meals.end.note')!.textContent).toContain('Das Abo ab 03.11.2026 ist zurückgenommen.');
  });

  it('takes the end back for staff alone', async () => {
    const back: string[] = [];
    const api = {
      goOn: (_: string, id: string) => {
        back.push(id);
        return Promise.resolve(leo(abo('one', [2, 4])));
      },
    };
    const student = leo({ ...abo('one', [2, 4]), lastDay: day(18, 12), endedOn: day(19) });
    const office = await render(StudentMealsView, MealsApi, api, { student, rules: rules(), staff: true });
    await office.press('meals.goOn');
    expect(back).toEqual(['one']);
    expect(office.at('meals.end.note')!.textContent).toContain('Das Abo endet nicht mehr am 19.11.2026.');
    office.fixture.componentRef.setInput('staff', false);
    await office.fixture.whenStable();
    expect(office.at('meals.goOn')).toBeNull();
  });

  it('shows every planned subscription with buttons of its own', async () => {
    const taken: string[] = [];
    const api = {
      withdraw: (_: string, id: string) => {
        taken.push(id);
        return Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'subscription_begun'));
      },
    };
    const student = StudentMeals.fromPartial({
      ...leo(),
      subscriptions: [
        { ...abo('one', [2, 4]), lastDay: day(15) },
        { ...abo('two', [1, 2]), firstDay: day(16), lastDay: day(30), canWithdraw: true },
        { ...abo('three', [2]), firstDay: day(1, 12), canWithdraw: true },
      ],
    });
    const { fixture, el, at, press } = await render(StudentMealsView, MealsApi, api, { student, rules: rules() });
    const edited: string[] = [];
    fixture.componentInstance.edit.subscribe((s) => edited.push(s.subscriptionId));
    const planned = el.querySelectorAll('[data-e2e="meals.planned"]');
    expect([...planned].map((p) => p.querySelector('h2')!.textContent!.trim())).toEqual([
      'Geplant ab 16.11.2026',
      'Geplant ab 01.12.2026',
    ]);
    await press('meals.edit', at('meals.subscription')!);
    await press('meals.edit', planned[1]);
    expect(edited).toEqual(['one', 'three']);
    expect(at('meals.subscription')!.querySelector('[data-e2e="meals.withdraw"]')).toBeNull();
    await press('meals.withdraw', planned[0]);
    expect(el.querySelectorAll('[data-e2e="meals.withdraw.form"]')).toHaveLength(1);
    expect(at('meals.withdraw.form')!.textContent).toContain('Das Abo davor läuft dann weiter.');
    await press('meals.withdraw.yes');
    expect(taken).toEqual(['two']);
    expect(at('meals.end.error')!.textContent!.trim()).not.toBe('');
  });

  it('says in the form what a guardian can change in a running period, and until when the change holds', async () => {
    const api = { quote: () => Promise.resolve({ lines: [], meals: 0, totalRappen: 0n }) };
    const running = abo('one', [2, 4]);
    const planned = { ...abo('two', [2]), firstDay: day(1, 12) };
    const student = StudentMeals.fromPartial({ ...leo(), subscriptions: [running, planned] });
    const { at, type } = await render(MealForm, MealsApi, api, { student, rules: rules(10), subscription: running });
    expect(at('meals.form.rule')!.textContent).toContain('Tauschen geht ab einem Montag.');
    expect((at('meals.form.first') as HTMLInputElement).value).toBe('10.11.2026');
    expect(at('meals.form.until')!.textContent).toContain('Gilt bis 30.11.2026.');
    await type('meals.form.first', '07.12.2026');
    expect(at('meals.form.until')).toBeNull();
    TestBed.resetTestingModule();
    const second = await render(MealForm, MealsApi, api, { student, rules: rules(10), subscription: planned });
    expect(second.at('meals.form.rule')).toBeNull();
    expect((second.at('meals.form.first') as HTMLInputElement).value).toBe('01.12.2026');
  });

  it('counts quick taps of the kitchen, and waits with the arrows for the first list', async () => {
    const asked: string[] = [];
    const changes = signal(0);
    let today = 17;
    const waiting: (() => void)[] = [];
    const arrive = () => waiting.splice(0).forEach((answer) => answer());
    const kitchen = (d?: { day: number }) => {
      asked.push(d ? String(d.day) : 'today');
      return new Promise<GetKitchenDayResponse>((resolve) => {
        waiting.push(() =>
          resolve(
            GetKitchenDayResponse.fromPartial({
              day: d ? day(d.day) : day(today),
              currentDay: day(today),
              served: true,
            }),
          ),
        );
      });
    };
    const { at, press, settle } = await render(KitchenPage, MealsApi, { kitchen, changes });
    expect((at('kitchen.after') as HTMLButtonElement).disabled).toBe(true);
    arrive();
    await settle();
    for (let i = 0; i < 3; i++) await press('kitchen.after');
    expect(asked).toEqual(['today', '18', '19', '20']);
    arrive();
    await settle();
    expect(at('kitchen.day')!.textContent).toContain('20.11.2026');
    await press('kitchen.before');
    expect(asked.at(-1)).toBe('19');
    arrive();
    await settle();
    // Overnight the list was left on the 19th: the first answer of the new day brings it back to today.
    today = 18;
    changes.set(1);
    await settle();
    arrive();
    await settle();
    expect([asked.includes('19'), asked.at(-1)]).toEqual([true, 'today']);
    arrive();
    await settle();
    expect(at('kitchen.day')!.textContent).toContain('18.11.2026');
  });

  describe('the kitchen without a connection', () => {
    beforeEach(() => vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-11-17T10:12:00+01:00') }));
    afterEach(() => vi.useRealTimers());

    /** The server: how many eat on a day, and whose allergy it names; the 17th is today. */
    const setUp = async () => {
      const totals: Record<number, number> = { 16: 38, 17: 40, 18: 52 };
      const warned = new Set<number>();
      const asked: string[] = [];
      let down = false;
      const changes = signal(0);
      const kitchen = async (d?: { day: number }) => {
        asked.push(d ? String(d.day) : 'today');
        if (down) throw new GrpcError(GrpcStatus.UNAVAILABLE, 'gone');
        const n = d?.day ?? 17;
        return GetKitchenDayResponse.fromPartial({
          day: day(n),
          currentDay: day(17),
          served: true,
          totals: [{ menu: MealMenu.MEAL_MENU_VEGETARIAN, count: totals[n] ?? 0 }],
          guests: [
            {
              name: 'Leo Keller',
              menu: MealMenu.MEAL_MENU_VEGETARIAN,
              tags: warned.has(n) ? [{ allergen: 1, state: KitchenTagState.KITCHEN_TAG_STATE_ANAPHYLAXIS }] : [],
            },
          ],
        });
      };
      const first = await render(KitchenPage, MealsApi, { kitchen, changes });
      let fixture = first.fixture as ComponentFixture<KitchenPage>;
      const at = (id: string) =>
        (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${id}"]`);
      const settle = async () => {
        // The effect asks the vault, then the page is drawn.
        for (let i = 0; i < 3; i++) {
          await fixture.whenStable();
          for (let n = 0; n < 40; n++) await Promise.resolve();
        }
        await fixture.whenStable();
      };
      const press = async (id: string) => {
        at(id)!.click();
        await settle();
      };
      const connect = async (on: boolean) => {
        down = !on;
        first.connected.set(on);
        await settle();
      };
      await settle();
      return {
        totals,
        warned,
        asked,
        at,
        settle,
        press,
        connect,
        change: async () => {
          changes.update((n) => n + 1);
          await settle();
        },
        leave: async () => {
          fixture.destroy();
          for (let n = 0; n < 40; n++) await Promise.resolve();
        },
        enter: async () => {
          fixture = TestBed.createComponent(KitchenPage);
          await settle();
        },
        shows: () => [
          at('kitchen.day')!.textContent!.trim().slice(-10),
          at('kitchen.total')?.textContent,
          at('kitchen.alarm') !== null,
        ],
      };
    };

    it('has one list of a day, however it was asked for, and never an older one with a warning less', async () => {
      const k = await setUp();
      // Today by its name, tomorrow, and today again by its date: a warning has come meanwhile, without a word of the stream.
      await k.press('kitchen.after');
      k.totals[17] = 41;
      k.warned.add(17);
      await k.press('kitchen.before');
      expect(k.asked).toEqual(['today', '18', '17']);
      expect(k.shows()).toEqual(['17.11.2026', '41', true]);
      await k.connect(false);
      expect(k.shows()).toEqual(['17.11.2026', '41', true]);
      await k.press('kitchen.after');
      expect(k.shows()).toEqual(['18.11.2026', '52', false]);
      await k.press('kitchen.today');
      expect(k.shows()).toEqual(['17.11.2026', '41', true]);
      await k.press('kitchen.after');
      await k.press('kitchen.before');
      expect(k.shows()).toEqual(['17.11.2026', '41', true]);
      expect(k.at('kitchen.notKept')).toBeNull();
      expect(k.at('kitchen.asOf')!.textContent!.trim()).toBe(
        'Stand 10:12. Was seither geändert wurde, fehlt hier noch.',
      );
    });

    it('finds the list of today under its date too', async () => {
      const k = await setUp();
      await k.press('kitchen.after');
      await k.connect(false);
      await k.press('kitchen.before');
      expect(k.shows()).toEqual(['17.11.2026', '40', false]);
      expect(k.at('kitchen.notKept')).toBeNull();
      // Never looked at: the list on the screen stays, and the page says why.
      await k.press('kitchen.before');
      expect(k.shows()).toEqual(['17.11.2026', '40', false]);
      expect(k.at('kitchen.notKept')!.textContent).toContain('Diese Liste ist nicht auf dem Gerät.');
      await k.press('kitchen.today');
      expect(k.at('kitchen.notKept')).toBeNull();
    });

    it('takes a tag from every day when something changes, and reads today again', async () => {
      const k = await setUp();
      k.warned.add(16).add(17).add(18);
      await k.press('kitchen.before');
      await k.press('kitchen.after');
      await k.press('kitchen.after');
      expect(k.shows()).toEqual(['18.11.2026', '52', true]);
      // The consent is withdrawn.
      k.warned.clear();
      k.asked.length = 0;
      await k.change();
      expect(k.asked.sort()).toEqual(['17', '18']);
      await k.connect(false);
      expect(k.shows()).toEqual(['18.11.2026', '52', false]);
      await k.press('kitchen.before');
      expect(k.shows()).toEqual(['17.11.2026', '40', false]);
      await k.press('kitchen.before');
      expect(k.shows()).toEqual(['17.11.2026', '40', false]);
      expect(k.at('kitchen.notKept')).not.toBeNull();
    });

    it('hears of everything the list shows: a meal, a tag, the menu with its allergens, the sites', async () => {
      const heard = new Map<string, Subject<unknown>>();
      const snapshots = new Subject<unknown>();
      let total = 40;
      TestBed.configureTestingModule({
        providers: [
          provideRouter([]),
          provideNgGoRpc(),
          SessionStore,
          {
            provide: EventStream,
            useValue: { of: (type: string) => heard.get(type) ?? heard.set(type, new Subject()).get(type)!, snapshots },
          },
          MealsApi,
          KeptLists,
        ],
      });
      Object.defineProperty(TestBed.inject(SessionStore), 'connected', { value: signal(true) });
      const api = TestBed.inject(MealsApi);
      const asked = vi.spyOn(api, 'kitchen').mockImplementation(async () =>
        GetKitchenDayResponse.fromPartial({
          day: day(17),
          currentDay: day(17),
          served: true,
          totals: [{ menu: MealMenu.MEAL_MENU_VEGETARIAN, count: total }],
        }),
      );
      const i18n = TestBed.inject(I18n);
      await i18n.use('de-CH');
      await i18n.register('meals', mealsDictionary);
      const fixture = TestBed.createComponent(KitchenPage);
      const shown = () =>
        (fixture.nativeElement as HTMLElement).querySelector('[data-e2e="kitchen.total"]')?.textContent;
      await vi.waitUntil(() => shown() === '40');
      for (const type of [
        'schulkern.meals.v1.KitchenChanged',
        'schulkern.core.v1.KitchenListChanged',
        'schulkern.meals.v1.MenuChanged',
      ]) {
        total++;
        heard.get(type)!.next({});
        await vi.waitUntil(() => shown() === String(total));
      }
      expect(asked).toHaveBeenCalledTimes(4);
    });

    it('follows changes while another page is open, and keeps no list that it could not read again', async () => {
      const k = await setUp();
      k.warned.add(17).add(18);
      await k.press('kitchen.after');
      await k.leave();
      k.warned.clear();
      k.totals[18] = 53;
      await k.change();
      await k.connect(false);
      await k.enter();
      expect(k.shows()).toEqual(['17.11.2026', '40', false]);
      await k.press('kitchen.after');
      expect(k.shows()).toEqual(['18.11.2026', '53', false]);
      await k.connect(true);
      expect(k.at('kitchen.asOf')).toBeNull();
    });

    it('takes the lists away at midnight, and Heute says that there is none', async () => {
      const k = await setUp();
      await k.connect(false);
      // Midnight by the clock of the device, in whatever zone this browser runs.
      vi.setSystemTime(new Date(2026, 10, 18, 0, 0, 1));
      document.dispatchEvent(new Event('visibilitychange'));
      await k.settle();
      expect([k.at('kitchen.total'), k.at('kitchen.notKept') === null]).toEqual([null, false]);
      await k.press('kitchen.today');
      expect([k.at('kitchen.total'), k.at('kitchen.notKept') === null]).toEqual([null, false]);
    });
  });

  it('holds the kitchen back while typed dishes are not saved', async () => {
    const week = (d?: { day: number }) =>
      Promise.resolve(
        MenuWeek.fromPartial({ monday: day(d?.day ?? 16), days: [day((d?.day ?? 16) + 1)], version: 1n }),
      );
    const { fixture, at, press, type } = await render(MenuPage, MenuApi, fakeMenu({ week }));
    TestBed.inject(SessionStore).me.set({ roles: [Role.ROLE_KITCHEN_STAFF], features: [] } as never);
    await fixture.whenStable();
    expect(fixture.componentInstance.mayLeave()).toBe(true);
    await type('menu.dish-1', 'Curry');
    await press('menu.after');
    expect(at('menu.unsaved')!.textContent).toContain('noch nicht gespeichert');
    expect(at('menu.week')!.textContent).toContain('16.11.');
    await press('menu.unsaved.stay');
    expect((at('menu.dish-1') as HTMLTextAreaElement).value).toBe('Curry');
    // Another page waits for the answer.
    const leave = fixture.componentInstance.mayLeave();
    await fixture.whenStable();
    await press('menu.unsaved.stay');
    await expect(leave).resolves.toBe(false);
    await press('menu.after');
    await press('menu.unsaved.drop');
    expect(at('menu.week')!.textContent).toContain('23.11.');
    expect((at('menu.dish-1') as HTMLTextAreaElement).value).toBe('');
    // Signing out asks as well; a session that has ended is never held.
    await type('menu.dish-1', 'Suppe');
    const unsaved = TestBed.inject(Unsaved);
    const out = unsaved.mayLeave();
    await fixture.whenStable();
    await press('menu.unsaved.stay');
    await expect(out).resolves.toBe(false);
    const closing = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(closing);
    expect(closing.defaultPrevented).toBe(true);
    unsaved.release();
    expect(fixture.componentInstance.mayLeave()).toBe(true);
    const ended = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(ended);
    expect(ended.defaultPrevented).toBe(false);
  });

  it('counts two quick taps of the kitchen, and keeps what she types while a save runs', async () => {
    const week = () => Promise.resolve(MenuWeek.fromPartial({ monday: day(16), days: [day(17)], version: 1n }));
    const sent: { dishes: MenuDish[]; version: bigint }[] = [];
    let arrive = () => {};
    const saveWeek = (_: unknown, dishes: MenuDish[], published: boolean, version: bigint) => {
      sent.push({ dishes, version });
      return new Promise<MenuWeek>((resolve) => {
        arrive = () =>
          resolve(MenuWeek.fromPartial({ monday: day(16), days: [day(17)], dishes, published, version: version + 1n }));
      });
    };
    const { at, press, type, settle } = await render(MenuPage, MenuApi, fakeMenu({ week, saveWeek }));
    TestBed.inject(SessionStore).me.set({ roles: [Role.ROLE_KITCHEN_STAFF], features: [] } as never);
    await settle();
    await type('menu.dish-1', 'Curry');
    await press('menu.pick-1');
    // Both taps come before the page is drawn again.
    at('menu.allergen-5')!.click();
    at('menu.allergen-9')!.click();
    await settle();
    await press('menu.save');
    expect(sent[0].dishes.map((d) => [d.dish, d.allergens])).toEqual([['Curry', [5, 9]]]);
    await type('menu.dish-1', 'Curry mit Reis');
    arrive();
    await settle();
    expect((at('menu.dish-1') as HTMLTextAreaElement).value).toBe('Curry mit Reis');
    expect(at('menu.note')?.textContent ?? '').toBe('');
    await press('menu.save');
    expect(sent[1].version).toBe(2n);
    expect(sent[1].dishes.map((d) => d.dish)).toEqual(['Curry mit Reis']);
    arrive();
    await settle();
    expect(at('menu.note')!.textContent).toContain('Gespeichert');
  });

  it('stays on the week the kitchen went on to while a save was under way', async () => {
    const week = (d?: { day: number }) =>
      Promise.resolve(
        MenuWeek.fromPartial({ monday: day(d?.day ?? 16), days: [day((d?.day ?? 16) + 1)], version: 1n }),
      );
    let arrive = () => {};
    const saveWeek = () =>
      new Promise<MenuWeek>((resolve) => {
        arrive = () =>
          resolve(MenuWeek.fromPartial({ monday: day(16), days: [day(17)], published: true, version: 2n }));
      });
    const { at, press, settle } = await render(MenuPage, MenuApi, fakeMenu({ week, saveWeek }));
    TestBed.inject(SessionStore).me.set({ roles: [Role.ROLE_KITCHEN_STAFF], features: [] } as never);
    await settle();
    await press('menu.publish');
    await press('menu.after');
    expect(at('menu.week')!.textContent).toContain('23.11.');
    arrive();
    await settle();
    expect(at('menu.week')!.textContent).toContain('23.11.');
    expect(at('menu.note')?.textContent ?? '').toBe('');
  });

  it('never shows an older answer over a newer one', async () => {
    const waiting: ((d: GetFamilyMealsResponse) => void)[] = [];
    const changes = signal(0);
    const family = () => new Promise<GetFamilyMealsResponse>((resolve) => waiting.push(resolve));
    const { el, settle } = await render(FamilyMealsPage, MealsApi, { family, changes });
    changes.set(1);
    await settle();
    expect(waiting).toHaveLength(2);
    const answer = (name: string) =>
      GetFamilyMealsResponse.fromPartial({ rules: rules(), children: [{ ...leo(abo('a1', [2])), firstName: name }] });
    waiting[1](answer('Neu'));
    await settle();
    waiting[0](answer('Alt'));
    await settle();
    expect(el.textContent).toContain('Neu');
    expect(el.textContent).not.toContain('Alt');
  });

  it('reads the lunch settings again when the sites of the school change', async () => {
    let name = 'Lernwil';
    const settings = () =>
      Promise.resolve(
        MealSettings.fromPartial({ cutoff: '08:00', costCentre: 'x', sites: [{ ...sites[0], name }, sites[1]!] }),
      );
    const { fixture, el, events } = await render(MealSettingsCard, MenuApi, {});
    const api = fixture.debugElement.injector.get(MealsApi);
    vi.spyOn(api, 'settings').mockImplementation(settings);
    events.next({});
    await vi.waitFor(() => expect(el.textContent).toContain('Lernwil'));
    name = 'Seedorf';
    events.next({});
    await vi.waitFor(() => expect(el.textContent).toContain('Seedorf'));
  });

  it('opens an amount for every number of weekdays when the school chooses the flat rate', async () => {
    const { fixture, el, at, press, events } = await render(MealSettingsCard, MenuApi, {});
    const api = fixture.debugElement.injector.get(MealsApi);
    const settings = MealSettings.fromPartial({ sites, cutoff: '08:00', nextMonth: { year: 2026, month: 12, day: 1 } });
    vi.spyOn(api, 'settings').mockImplementation(() => Promise.resolve(settings));
    events.next({});
    await vi.waitFor(() => expect(el.textContent).toContain('Lernwil'));
    await press('settings.meals.edit');
    await press(`settings.meals.mode-${MealBillingMode.MEAL_BILLING_MODE_FLAT}`);
    for (const n of [0, 1, 2, 3, 4, 5]) {
      expect(at(`settings.meals.rate-${n}`)).not.toBeNull();
      expect(at(`settings.meals.staffRate-${n}`)).not.toBeNull();
    }
  });
});

/** The menu API with its live counter: the real one, whose answers come from the test. */
function fakeMenu(answers: Record<string, (...args: never[]) => unknown>): object {
  return {
    get changes() {
      return TestBed.runInInjectionContext(() => (counter ??= liveCounter()));
    },
    ...answers,
  };
}
let counter: (() => number) | undefined;
afterEach(() => (counter = undefined));

function liveCounter(): () => number {
  const api = new MealsApi();
  return api.changes;
}
