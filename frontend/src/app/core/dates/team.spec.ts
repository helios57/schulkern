import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, provideRouter } from '@angular/router';
import { describe, expect, it } from 'vitest';
import { ListSchoolDatesResponse, SchoolDate } from '../../../gen/schulkern/core/v1/dates';
import { GetYearPartResponse, SaveYearPartRequest, YearPartAudience } from '../../../gen/schulkern/core/v1/year_parts';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { CalendarApi } from '../account/calendar.api';
import { Leave } from '../leave';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { DateTeam } from './date-team';
import { DatesApi } from './dates.api';
import { DatesPage } from './dates.page';
import { datesDictionary } from './dates.i18n';
import { EarlyPart } from './early-part';
import { YearPartApi } from './parts.api';
import { PartPage } from './part.page';
import { MAX_LINE, changeText } from './words';

// REQ-CUST-COMM-030, REQ-CUST-GOV-079, -080 (UJ-17.S183, S184; UJ-07.S37 to S40).

const day = (month: number, d: number) => ({ year: 2027, month, day: d });
const evening = SchoolDate.fromPartial({
  id: 'd',
  title: 'Elternabend',
  kindId: 'k',
  firstDay: day(9, 14),
  lastDay: day(9, 14),
  startsAt: '19:00',
});

async function open<T>(
  type: Type<T>,
  inputs: Record<string, unknown>,
  api: object,
  own = false,
  view = signal(Role.ROLE_SCHOOL_ADMIN),
  params: Record<string, string> = {},
) {
  const session = { me: () => ({ userId: 'me', today: day(1, 11) }), view };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: session },
      { provide: DatesApi, useValue: api },
      { provide: YearPartApi, useValue: api },
      { provide: CalendarApi, useValue: { list: () => new Promise(() => undefined) } },
      Leave,
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: new Map(Object.entries(params)), queryParamMap: new Map([['year', 'y']]) } },
      },
    ],
  });
  if (own) TestBed.overrideComponent(type, { remove: { providers: [YearPartApi] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('dates', datesDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(type);
  for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
  const settled = async () => {
    // The effect of a page asks when it runs; the answer is drawn in the round after it.
    await fixture.whenStable();
    for (let i = 0; i < 10; i++) await Promise.resolve();
    await fixture.whenStable();
  };
  await settled();
  const el: HTMLElement = fixture.nativeElement;
  const all = <E extends HTMLElement>(id: string) => [...el.querySelectorAll<E>(`[data-e2e="${id}"]`)];
  return {
    fixture,
    all,
    text: (id: string) => all(id).map((e) => e.textContent.replace(/\s+/g, ' ').trim()),
    async click(id: string, i = 0) {
      all(id)[i]!.click();
      await settled();
    },
    async type(id: string, value: string, i = 0) {
      const field = all<HTMLInputElement>(id)[i]!;
      field.value = value;
      field.dispatchEvent(new Event('input'));
      await settled();
    },
    settled,
  };
}

describe('the line of a changed date', () => {
  const i18n = {
    locale: signal('de-CH' as const),
    t: (key: string, p?: Record<string, string | number>) => (p ? `${key} ${Object.values(p).join(' | ')}` : key),
  };
  const names = {
    sites: [],
    levels: [{ id: 'm', name: 'Mittelstufe' }],
    kinds: [
      { id: 'k', name: 'Abend' },
      { id: 'x', name: 'Anlass' },
    ],
  };
  it('says what is new, gone or another one, and nothing else', () => {
    expect(changeText(i18n, undefined, evening, names)).toContain('dates.news.new Elternabend | Di, 14.09.2027, ');
    expect(changeText(i18n, evening, undefined, names)).toContain('dates.news.gone Elternabend | Di, 14.09.2027, ');
    const moved = { ...evening, firstDay: day(9, 21), lastDay: day(9, 21), place: 'Aula' };
    expect(changeText(i18n, evening, moved, names)).toBe('Elternabend: Di, 14.09.2027 → Di, 21.09.2027; – → Aula');
    const other = { ...evening, kindId: 'x', teamOnly: true, places: [{ siteId: '', levelId: 'm' }] };
    expect(changeText(i18n, evening, other, names)).toBe(
      'Elternabend: dates.where.all → Mittelstufe; Abend → Anlass; dates.news.teamOnly',
    );
    expect(changeText(i18n, evening, { ...evening, note: 'x'.repeat(500) }, names)).toHaveLength(MAX_LINE);
  });
});

describe('who of the team is there', () => {
  const calls: unknown[] = [];
  const api = {
    team: async (...args: unknown[]) => {
      calls.push(args);
      if (args[0] === 'broken') throw new Error('away');
      const add = args[1] as string[];
      return { told: 1, leftOutUserIds: add.filter((id) => id === 'gone') };
    },
  };
  const staff = [
    { userId: 'a', name: 'Andrea', places: [] },
    { userId: 'b', name: 'Beat', places: [] },
  ];

  it('is changed by herself with one click, and the office is offered to nobody else', async () => {
    calls.length = 0;
    const p = await open(DateTeam, { date: evening, staff: [], open: true }, api);
    expect(p.all('date.there.edit')).toHaveLength(0);
    expect(p.all('date.me')[0]!.getAttribute('aria-pressed')).toBe('false');
    await p.click('date.me');
    p.fixture.componentRef.setInput('date', { ...evening, team: [{ userId: 'me', name: 'Mia Muster' }] });
    await p.settled();
    expect(p.text('date.there')).toEqual(['Vom Team dabei: Mia Muster']);
    await p.click('date.me');
    expect(calls).toEqual([
      ['d', ['me'], []],
      ['d', [], ['me']],
    ]);
  });

  it('is chosen by the office: only what changed is sent, and nothing when nothing did', async () => {
    calls.length = 0;
    const p = await open(DateTeam, { date: { ...evening, team: [staff[0]!] }, staff, open: true }, api);
    await p.click('date.there.edit');
    await p.click('date.there.save');
    expect(calls).toEqual([]);
    expect(p.all('date.there.form')).toHaveLength(0);
    await p.click('date.there.edit');
    await p.click('staff.person', 0);
    await p.click('staff.person', 1);
    await p.click('date.there.save');
    expect(calls).toEqual([['d', ['b'], ['a']]]);
  });

  it('leaves whoever came or went while the form was open as she is', async () => {
    calls.length = 0;
    const [andrea, beat] = [staff[0]!, staff[1]!];
    const three = [...staff, { userId: 'c', name: 'Carla', places: [] }];
    const p = await open(DateTeam, { date: { ...evening, team: [andrea] }, staff: three, open: true }, api);
    await p.click('date.there.edit');
    // Beat enters himself and Andrea leaves while the office ticks Carla.
    p.fixture.componentRef.setInput('date', { ...evening, team: [beat] });
    await p.settled();
    await p.click('staff.person', 2);
    await p.click('date.there.save');
    expect(calls).toEqual([['d', ['c'], []]]);
  });

  it('keeps the open form with its ticks when she enters herself, and takes none of them as saved', async () => {
    calls.length = 0;
    const p = await open(DateTeam, { date: { ...evening, team: [staff[0]!] }, staff, open: true }, api);
    await p.click('date.there.edit');
    await p.click('staff.person', 1);
    await p.click('date.me');
    expect(p.all('date.there.form')).toHaveLength(1);
    await p.click('date.there.save');
    expect(calls).toEqual([
      ['d', ['me'], []],
      ['d', ['b'], []],
    ]);
    expect(p.all('date.there.form')).toHaveLength(0);
  });

  it('keeps what she ticks while herself is being entered', async () => {
    const sent: unknown[][] = [];
    let answer: () => void = () => undefined;
    const slow = {
      team: async (...args: unknown[]) => {
        sent.push(args);
        if (sent.length === 1) await new Promise<void>((resolve) => (answer = resolve));
        return { told: 0, leftOutUserIds: [] };
      },
    };
    const p = await open(DateTeam, { date: evening, staff, open: true }, slow);
    await p.click('date.there.edit');
    await p.click('date.me');
    await p.click('staff.person', 1);
    answer();
    await p.settled();
    await p.click('date.there.save');
    expect(sent).toEqual([
      ['d', ['me'], []],
      ['d', ['b'], []],
    ]);
  });

  it('names whoever left meanwhile and is not entered', async () => {
    const p = await open(
      DateTeam,
      { date: evening, staff: [...staff, { userId: 'gone', name: 'Gina', places: [] }], open: true },
      api,
    );
    const said: unknown[] = [];
    p.fixture.componentInstance.changed.subscribe((x) => said.push(x));
    await p.click('date.there.edit');
    await p.click('staff.person', 1);
    await p.click('staff.person', 2);
    await p.click('date.there.save');
    expect(said).toEqual([{ told: 1, left: 'Gina' }]);
  });

  it('stays as it is and says so when it was not saved; a year that is over has no buttons', async () => {
    const p = await open(DateTeam, { date: { ...evening, id: 'broken' }, staff: [], open: true }, api);
    await p.click('date.me');
    expect(p.all('date.there.failed')).toHaveLength(1);
    p.fixture.componentRef.setInput('open', false);
    await p.settled();
    expect(p.all('date.me')).toHaveLength(0);
  });
});

describe('the page of the dates', () => {
  it('says who was not entered because she left', async () => {
    const list = async () =>
      ListSchoolDatesResponse.fromPartial({
        yearId: 'y',
        years: [{ id: 'y', name: '2027/28' }],
        dates: [evening],
        staff: [{ userId: 'b', name: 'Beat' }],
      });
    const team = async () => ({ told: 0, leftOutUserIds: ['b'] });
    const p = await open(DatesPage, {}, { changes: signal(0), list, team });
    await p.click('date.there.edit');
    await p.click('staff.person');
    await p.click('date.there.save');
    expect((p.fixture.nativeElement as HTMLElement).textContent).toContain(
      'Nicht eingetragen, weil nicht mehr im Team: Beat.',
    );
  });

  it('narrows to her own dates in the view of the staff, and never in the one of her family', async () => {
    const other = { ...evening, id: 'o', title: 'Theater' };
    const view = signal(Role.ROLE_TEACHER);
    const list = async () =>
      ListSchoolDatesResponse.fromPartial({
        yearId: 'y',
        years: [{ id: 'y', name: '2027/28' }],
        dates: [
          { ...evening, team: view() === Role.ROLE_TEACHER ? [{ userId: 'me', name: 'Mia Muster' }] : [] },
          other,
        ],
      });
    const p = await open(DatesPage, {}, { changes: signal(0), list }, false, view);
    expect(p.text('date.title')).toEqual(['Elternabend', 'Theater']);
    await p.click('dates.onlyMine');
    expect(p.text('date.title')).toEqual(['Elternabend']);
    view.set(Role.ROLE_GUARDIAN);
    await p.settled();
    expect(p.all('dates.onlyMine')).toHaveLength(0);
    expect(p.text('date.title')).toEqual(['Elternabend', 'Theater']);
  });
});

describe('the dates of the next school year, early', () => {
  const entry = { id: 'd', about: 'Di, 14.09.2027: Elternabend', line: 'Elternabend, Di, 14.09.2027' };
  const inputs = { yearId: 'y', yearName: '2027/28', entries: [entry] };

  it('are nothing to confirm for the office without the part', async () => {
    const api = { changes: signal(0), get: async () => GetYearPartResponse.fromPartial({}) };
    const p = await open(EarlyPart, inputs, api, true);
    expect(p.all('early')).toHaveLength(0);
  });

  it('are confirmed as a whole, later only what changed, and she can write back about one date', async () => {
    const calls: unknown[] = [];
    let mine: object = { round: 3, open: true, deadline: day(4, 30) };
    const api = {
      changes: signal(0),
      get: async () => GetYearPartResponse.fromPartial({ mine }),
      confirm: async (...args: unknown[]) => {
        calls.push(args);
        mine = { round: 3 };
      },
      write: async (...args: unknown[]) => void calls.push(args),
    };
    const p = await open(EarlyPart, inputs, api, true);
    expect(p.text('early.deadline')).toEqual(['Bitte bestätige bis 30.04.2027.']);
    expect(p.all('early.changed')).toHaveLength(0);
    await p.click('early.confirm');
    expect(p.text('early.confirmed')[0]).toContain('Von dir bestätigt');
    mine = { round: 4, changedIds: ['d'] };
    api.changes.set(1);
    await p.settled();
    expect(p.text('early.changed')[0]).toContain('Elternabend, Di, 14.09.2027');
    await p.click('early.write');
    const about = p.all<HTMLSelectElement>('early.about')[0]!;
    about.value = 'd';
    about.dispatchEvent(new Event('change'));
    await p.type('early.text', 'Da bin ich im Lager.');
    await p.click('early.send');
    expect(calls).toEqual([
      ['y', 3],
      ['y', 'd', 'Da bin ich im Lager.'],
    ]);
    expect(p.all('early.sent')).toHaveLength(1);
  });
});

describe('the page of the early dates', () => {
  const state = ListSchoolDatesResponse.fromPartial({
    yearId: 'y',
    years: [{ id: 'y', name: '2027/28', inPreparation: true }],
    sites: [
      { id: 'l', name: 'Lernwil' },
      { id: 's', name: 'Spielhausen' },
    ],
    levels: [{ id: 'm', name: 'Mittelstufe' }],
    staff: [
      { userId: 'a', name: 'Andrea', places: [{ siteId: 'l' }] },
      { userId: 'b', name: 'Beat', places: [{ siteId: 's' }] },
      { userId: 'c', name: 'Carla' },
    ],
  });
  // Where they work as the server counts it: Beat by his children at the other site too, Carla nowhere.
  const eligible = [
    { userId: 'a', places: [{ siteId: 'l' }] },
    { userId: 'b', places: [{ siteId: 's' }, { siteId: 'l', levelId: 'm' }] },
    { userId: 'c' },
  ];
  const served = (kept: () => object, calls: unknown[]) => ({
    changes: signal(0),
    list: async () => state,
    get: async () => GetYearPartResponse.fromPartial({ kept: { eligible, ...kept() } }),
    save: async (r: SaveYearPartRequest) => {
      calls.push(r);
      return { told: 2, finished: 1 };
    },
    send: async (...args: unknown[]) => {
      calls.push(args);
      return 1;
    },
  });

  it('names who has them before the release, asks for somebody and a day to come, and finishes the drafts by default', async () => {
    const calls: SaveYearPartRequest[] = [];
    const p = await open(
      PartPage,
      {},
      served(() => ({ drafts: 2, finishable: 1 }), calls),
      true,
    );
    expect(p.text('preview.names')).toEqual(['Das sehen 3: Andrea, Beat, Carla']);
    expect(p.all<HTMLInputElement>('preview.finish')[0]!.checked).toBe(true);
    await p.click('preview.places');
    expect(p.text('preview.names')).toEqual(['Das sehen 0: –']);
    await p.click('preview.save');
    expect(p.all('places.wrong')).toHaveLength(1);
    await p.click('places.wholeSite', 0);
    expect(p.text('preview.names')).toEqual(['Das sehen 2: Andrea, Beat']);
    await p.type('preview.deadline', '10.01.2027');
    await p.click('preview.save');
    expect(calls).toHaveLength(0);
    await p.type('preview.deadline', '30.04.2027');
    await p.click('preview.save');
    expect(calls[0]).toMatchObject({
      yearId: 'y',
      audience: YearPartAudience.YEAR_PART_AUDIENCE_PLACES,
      places: [{ siteId: 'l', levelId: '' }],
      userIds: [],
      deadline: day(4, 30),
      finishDrafts: true,
    });
    expect(p.text('preview.saved')[0]).toContain('1 Entwurf fertiggestellt. 2 Personen');
  });

  it('collects the changes, sends them in her words and says who has confirmed', async () => {
    const calls: unknown[] = [];
    let changes: object[] = [
      { entryId: 'd', state: 's1', dateBefore: evening },
      { entryId: 'e', state: 's2', dateAfter: { ...evening, id: 'e', title: 'Konzert' } },
    ];
    const readers = [
      { userId: 'a', name: 'Andrea' },
      { userId: 'b', name: 'Beat', open: true },
      { userId: 'c', name: 'Carla', changed: 1 },
    ];
    const kept = () => ({ released: true, rowVersion: 1n, drafts: 2, changes, readers });
    const p = await open(PartPage, {}, served(kept, calls), true);
    expect(p.text('preview.drafts')[0]).toContain('2 Termine sind noch Entwürfe.');
    expect(p.text('preview.count')).toEqual(['1 von 3 haben bestätigt.']);
    expect(p.text('preview.missing')).toEqual(['Beat', 'Carla (geänderte Termine: 1)']);
    expect(p.all<HTMLInputElement>('preview.news.line')[0]!.value).toMatch(/^Entfällt: Elternabend, Di, 14\.09\.2027/);
    await p.type('preview.news.line', ' ', 1);
    await p.click('preview.news.send');
    expect(calls).toHaveLength(0);
    expect(p.text('preview.news.empty')).toEqual([
      'Die Zeile zur Änderung 2 ist leer. Schreib, was das Team wissen muss.',
    ]);
    await p.type('preview.news.line', 'Neu ein Konzert', 1);
    expect(p.all('preview.news.empty')).toHaveLength(0);
    changes = [];
    await p.click('preview.news.send');
    expect(calls).toEqual([
      [
        'y',
        '',
        [
          { state: 's1', text: expect.stringMatching(/^Entfällt/) },
          { state: 's2', text: 'Neu ein Konzert' },
        ],
      ],
    ]);
    expect(p.all('preview.news.none')).toHaveLength(1);
    expect(p.fixture.componentInstance.mayLeave()).toBe(true);
  });
});
