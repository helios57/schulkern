import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import {
  GetLunchListRequest,
  GetLunchListResponse,
  LunchDay,
  LunchGroupKind,
  LunchListView,
  LunchNote,
} from '../../../gen/schulkern/meals/v1/lunch_list';
import { KitchenTagState, MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { LunchApi } from './lunch.api';
import { LunchPage } from './lunch.page';
import { mealsDictionary } from './meals.i18n';

// The lunch list (slice 7B.7; UJ-03.S88, S89) while answers arrive, fail or hold no numbers.

const day = (d: number) => ({ year: 2027, month: 1, day: d });
const places = {
  sites: [
    { id: 'l', name: 'Lernwil' },
    { id: 's', name: 'Spielhausen' },
  ],
  levels: [
    { id: 'p', name: 'Primarschule' },
    { id: 'o', name: 'Orientierungsschule' },
  ],
  pairs: [
    { siteId: 'l', levelId: 'p' },
    { siteId: 'l', levelId: 'o' },
    { siteId: 's', levelId: 'p' },
  ],
  today: day(12),
  day: day(12),
};
const tuesday = LunchDay.fromPartial({
  day: day(12),
  served: true,
  portions: 4,
  groups: [
    {
      kind: LunchGroupKind.LUNCH_GROUP_KIND_LEVEL,
      levelId: 'p',
      name: 'Primarschule',
      people: [
        { name: 'Emma V.', menu: MealMenu.MEAL_MENU_VEGETARIAN, note: LunchNote.LUNCH_NOTE_PARTLY, from: '10:00' },
        {
          name: 'Finn G.',
          noMidday: true,
          note: LunchNote.LUNCH_NOTE_GONE,
          from: '09:00',
          until: '10:00',
          tags: [
            { allergen: 5, state: KitchenTagState.KITCHEN_TAG_STATE_IN_MENU },
            { state: KitchenTagState.KITCHEN_TAG_STATE_ASK_PARENTS },
          ],
        },
      ],
    },
    { kind: LunchGroupKind.LUNCH_GROUP_KIND_LEVEL, people: [{ name: 'Mia R.', note: LunchNote.LUNCH_NOTE_AWAY }] },
    { kind: LunchGroupKind.LUNCH_GROUP_KIND_VISITS, people: [{ name: 'Sara W.' }] },
  ],
  ownFood: [{ name: 'Kevin I.' }],
});

async function setup(answer: (r: GetLunchListRequest) => Partial<GetLunchListResponse> | Error) {
  const asked: GetLunchListRequest[] = [];
  const kept: unknown[] = [];
  const printed: unknown[] = [];
  const changes = signal(0);
  const api = {
    changes,
    list: (r: GetLunchListRequest) => {
      asked.push(r);
      const a = answer(r);
      return a instanceof Error
        ? Promise.reject(a)
        : Promise.resolve(GetLunchListResponse.fromPartial({ ...places, ...a }));
    },
    choose: (c: unknown) => {
      kept.push(c);
      return Promise.resolve();
    },
    week: (...of: unknown[]) => {
      printed.push(of);
      return Promise.reject(new Error('gone'));
    },
  };
  const session = {
    view: signal(Role.ROLE_TEACHER),
    features: signal(['meals']),
    chores: signal(false),
    connected: signal(true),
    me: signal({ today: day(12) }),
  };
  TestBed.configureTestingModule({
    providers: [provideRouter([]), { provide: LunchApi, useValue: api }, { provide: SessionStore, useValue: session }],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('meals', mealsDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('shell', shellDictionary);
  const fixture = TestBed.createComponent(LunchPage);
  const el = fixture.nativeElement as HTMLElement;
  const all = (id: string) => [...el.querySelectorAll(`[data-e2e="${id}"]`)];
  const text = (id: string) => all(id).map((x) => x.textContent.replace(/\s+/g, ' ').trim());
  await fixture.whenStable();
  const press = async (id: string) => {
    (all(id)[0] as HTMLElement).click();
    await fixture.whenStable();
  };
  const type = async (id: string, v: string, event = 'input') => {
    const field = all(id)[0] as HTMLInputElement;
    field.value = v;
    field.dispatchEvent(new Event(event, { bubbles: true }));
    await fixture.whenStable();
  };
  return { asked, kept, printed, changes, fixture, el, text, all, press, type };
}

describe('LunchPage', () => {
  it('opens the week with the kept choice, asks once, and keeps what somebody chooses', async () => {
    const x = await setup((r) => ({ siteId: r.kept ? 'l' : r.siteId, levelId: r.levelId, days: [tuesday] }));
    expect(x.asked).toHaveLength(1);
    expect(x.asked[0]).toMatchObject({ view: LunchListView.LUNCH_LIST_VIEW_WEEK, kept: true });
    expect(x.text('lunch.title')).toEqual(['Anmeldungen Mittagessen Lernwil']);
    await x.type('lists.filter.site', '', 'change');
    expect(x.kept).toEqual([{ siteId: '', levelId: '' }]);
    expect(x.asked).toHaveLength(2);
    expect(x.asked[1]).toMatchObject({ kept: false, siteId: '' });
    expect(x.text('lunch.title')).toEqual(['Anmeldungen Mittagessen']);
    x.changes.set(1);
    await x.fixture.whenStable();
    expect(x.asked).toHaveLength(3);
  });

  it('shows the groups with their numbers, what stands beside a name, and who brings her own food', async () => {
    const x = await setup(() => ({ days: [tuesday], hints: true }));
    expect(x.text('lunch.total')).toEqual(['4 Portionen']);
    expect(x.all('lunch.group').map((g) => g.querySelector('h3')!.textContent)).toEqual([
      'Primarschule (2)',
      'Ohne Stufe (1)',
      'Besuch (1)',
    ]);
    const people = x.text('lunch.person');
    expect(people[0]).toMatch(/^Emma V\. ?ab 10:00 ?Vegetarisch$/);
    expect(people[1]).toContain('nicht da 09:00–10:00');
    expect(people[1]).toContain('Erdnüsse im Menü');
    expect(people[1]).toContain('Lebensbedrohliche Allergie: Eltern fragen');
    expect(people[1]).toContain('Mittag nicht in der Belegung');
    expect(people[2]).toContain('unterwegs mit der Schule');
    expect(x.all('lunch.own')[0]!.querySelector('h3')!.textContent).toBe('Eigenes Essen (1)');
  });

  it('says beside the children of one level that the number is that of everybody', async () => {
    const x = await setup((r) => ({ days: [tuesday], levelId: 'p', siteId: r.kept ? 'l' : r.siteId }));
    expect(x.text('lunch.total')).toEqual(['4 Portionen (ganzer Standort)']);
    await x.type('lists.filter.site', '', 'change');
    expect(x.text('lunch.total')).toEqual(['4 Portionen (ganze Schule)']);
  });

  it('has no numbers for whoever does not see every child, and says who knows them', async () => {
    const x = await setup(() => ({ days: [{ ...tuesday, portions: 0 }], noNumbers: true, askName: 'Karin Tobler' }));
    expect(x.text('lunch.ask')[0]).toContain('Die Zahlen kennt Karin Tobler.');
    expect(x.all('lunch.total')).toHaveLength(0);
    expect(x.el.querySelector('[data-e2e="lunch.days"]')!.textContent).not.toMatch(/\(\d|Portion/);
  });

  it('asks for a typed day only when it is one, and says when nobody is registered', async () => {
    const x = await setup((r) => ({ days: [LunchDay.fromPartial({ day: r.day ?? day(12), served: !!r.day })] }));
    expect(x.text('lunch.none')).toEqual(['Kein Mittagessen']);
    await x.press('lunch.view.day');
    expect(x.text('lunch.none')).toEqual(['An diesem Tag ist niemand angemeldet.']);
    const before = x.asked.length;
    await x.type('lunch.date', '31.02.2027');
    expect(x.asked).toHaveLength(before);
    expect(x.el.textContent).toContain('Bitte');
    await x.type('lunch.date', '19.01.2027');
    expect(x.asked.at(-1)).toMatchObject({ view: LunchListView.LUNCH_LIST_VIEW_DAY, day: day(19) });
  });

  it('loads again on demand when it failed, and says when the week could not be printed', async () => {
    let gone = true;
    const x = await setup(() => (gone ? new Error('gone') : { days: [tuesday], siteId: 'l' }));
    expect(x.all('lunch.failed')).toHaveLength(1);
    gone = false;
    await x.press('lunch.retry');
    expect(x.all('lunch.failed')).toHaveLength(0);
    await x.press('lunch.pdf');
    expect(x.printed).toEqual([[day(12), { siteId: 'l', levelId: '' }, undefined]]);
    expect(x.all('lunch.notPrinted')).toHaveLength(1);
  });

  it('says at the button that the week holds everybody while the day is searched', async () => {
    const x = await setup(() => ({ days: [tuesday], siteId: 'l' }));
    await x.press('lunch.view.day');
    expect(x.all('lunch.pdf.all')).toHaveLength(0);
    await x.type('search', 'emma');
    expect(x.text('lunch.pdf.all')).toEqual([
      'Das PDF enthält die ganze Woche mit allen, nicht nur, wen die Suche findet.',
    ]);
    await x.press('lunch.view.week');
    expect(x.all('lunch.pdf.all')).toHaveLength(0);
  });
});
