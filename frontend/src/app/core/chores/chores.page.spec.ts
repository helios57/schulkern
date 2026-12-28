import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { GrpcError } from 'nggorpc';
import {
  ChoreChecking,
  ChorePeriod,
  ChorePresence,
  ChoreState,
  GetChorePlanResponse,
  GetClassChoresResponse,
  ListChoreClassesResponse,
  ListChoreRulesResponse,
} from '../../../gen/schulkern/core/v1/chores';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { shellDictionary } from '../shell/shell.i18n';
import { ChoreRulesPage } from './chore-rules.page';
import { type Assign, ChoresApi } from './chores.api';
import { choresDictionary } from './chores.i18n';
import { ChoresPage } from './chores.page';
import { MyChoresPage } from './my-chores.page';

const today = { year: 2027, month: 1, day: 11 };
const { CHORE_PERIOD_DAY: DAY, CHORE_PERIOD_EPOCH: EPOCH, CHORE_PERIOD_WEEKS: WEEKS } = ChorePeriod;
const { CHORE_CHECKING_DAILY: DAILY, CHORE_CHECKING_NONE: NONE, CHORE_CHECKING_WEEKLY: WEEKLY } = ChoreChecking;
const HERE = ChorePresence.CHORE_PRESENCE_HERE;

/** A page over a server that answers with what the test says; more than one call may be refused by its message. */
async function open(page: Parameters<typeof TestBed.createComponent>[0], api: object, view = Role.ROLE_TEACHER) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ChoresApi, useValue: { changes: signal(0), choose: () => Promise.resolve(), ...api } },
      {
        provide: SessionStore,
        useValue: {
          view: signal(view),
          features: signal([]),
          chores: signal(false),
          connected: signal(true),
          me: signal({ today }),
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('chores', choresDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  await i18n.register('shell', shellDictionary);
  const fixture = TestBed.createComponent(page);
  fixture.autoDetectChanges();
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let i = 0; i < 6; i++) await fixture.whenStable();
  };
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const click = async (id: string, at = 0) => {
    all(id)[at]!.click();
    await settle();
  };
  const choose = async (id: string, value: string, at = 0) => {
    const box = all(id)[at] as HTMLSelectElement;
    box.value = value;
    box.dispatchEvent(new Event('change'));
    await settle();
  };
  const type = async (id: string, value: string) => {
    const box = all(id)[0] as HTMLInputElement;
    box.value = value;
    box.dispatchEvent(new Event('input'));
    await settle();
  };
  await settle();
  return { el, all, click, choose, type, settle, text: (id: string, at = 0) => all(id)[at]?.textContent?.trim() };
}

const lists = (period: ChorePeriod, checking: ChoreChecking, classId = '') =>
  ListChoreClassesResponse.fromPartial({
    classes: [
      { classId, name: 'Liste', editable: true, own: true, rules: { levelId: 'o', levelName: 'OS', period, checking } },
    ],
  });

describe('ChoresPage by the day', () => {
  const plan = GetChorePlanResponse.fromPartial({
    rules: { levelId: 'o', period: DAY, checking: DAILY },
    editable: true,
    day: today,
    chores: [{ id: 'oben', name: 'Oben', weekdays: [1, 2, 3, 4, 5], seats: 2 }],
    days: [
      {
        day: today,
        school: true,
        duties: [
          {
            choreId: 'oben',
            free: 1,
            doers: [
              { assignmentId: 'a', studentId: 'finn', name: 'Finn G.', state: ChoreState.CHORE_STATE_DONE },
              { studentId: 'lara', name: 'Lara W.', proposed: true, againOf: 'z', extra: true },
            ],
          },
        ],
      },
    ],
    pupils: [
      { studentId: 'nora', firstName: 'Nora', lastName: 'Keller', presence: HERE, leaves: '12:00' },
      { studentId: 'finn', firstName: 'Finn', lastName: 'Gerber', presence: HERE, count: 1, today: ['Oben'] },
      { studentId: 'lia', firstName: 'Lia', lastName: 'Bach', presence: HERE, today: ['Küche'] },
      { studentId: 'mine', firstName: 'Eigenes', lastName: 'Kind', presence: HERE, ownChild: true },
      { studentId: 'tim', firstName: 'Tim', lastName: 'Aebi', presence: ChorePresence.CHORE_PRESENCE_AWAY },
    ],
  });

  it('offers who is there and has it not yet, never an own child, and gives a chore at once', async () => {
    const asked: Assign[] = [];
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(DAY, DAILY)),
      plan: () => Promise.resolve(plan),
      assign: (r: Assign) => (asked.push(r), Promise.resolve({})),
    });
    const options = [...page.el.querySelectorAll('[data-e2e="chores.give"] option')].map((o) => o.textContent?.trim());
    expect(options).toEqual(['Kind wählen', 'Nora Keller (0) geht um 12:00', 'Lia Bach (0) heute: Küche']);
    expect(page.text('chores.pupil', 1)).toContain('heute: Oben');
    expect(page.all('chores.ownLeftOut')).toHaveLength(0);
    await page.choose('chores.give', 'nora');
    await page.click('chores.confirm');
    expect(asked).toEqual([
      { choreId: 'oben', studentId: 'nora', day: today },
      { choreId: 'oben', studentId: 'lara', day: today, againOf: 'z', extra: true },
    ]);
    expect(page.text('chores.absent')).toBe('Nicht da: Tim Aebi');
    // An own child has no number.
    expect(page.all('chores.count')).toHaveLength(3);
  });

  it('says why a mark was refused, and sends none for what already holds', async () => {
    const marked: ChoreState[] = [];
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(DAY, DAILY)),
      plan: () => Promise.resolve(plan),
      mark: (_: string, state: ChoreState) => (marked.push(state), Promise.reject(new GrpcError(9, 'week_over'))),
    });
    await page.click('chores.done');
    expect(marked).toEqual([]);
    await page.click('chores.skipped');
    expect(marked).toEqual([ChoreState.CHORE_STATE_SKIPPED]);
    expect(page.text('chores.refused')).toContain('Die Woche ist vorbei.');
    await page.click('chores.view.week');
    expect(page.all('chores.refused')).toHaveLength(0);
    expect(page.text('chores.week.day')).toContain('Finn G.');
  });
});

describe('a day that is over', () => {
  it('shows a chore nobody has said anything about as done, and an open day as neither', async () => {
    const at = (d: number) => {
      const day = { ...today, day: d };
      return GetChorePlanResponse.fromPartial({
        rules: { levelId: 'o', period: DAY, checking: DAILY },
        editable: true,
        day,
        chores: [{ id: 'oben', name: 'Oben', weekdays: [1, 2, 3, 4, 5] }],
        days: [
          {
            day,
            school: true,
            duties: [{ choreId: 'oben', doers: [{ assignmentId: 'a', studentId: 'f', name: 'Finn G.' }] }],
          },
        ],
        pupils: [{ studentId: 'f', firstName: 'Finn', lastName: 'Gerber', presence: HERE }],
      });
    };
    let shown = 8;
    const marked: ChoreState[] = [];
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(DAY, DAILY)),
      plan: () => Promise.resolve(at(shown)),
      mark: (_: string, state: ChoreState) => (marked.push(state), Promise.resolve()),
    });
    const done = () => page.all('chores.done')[0]!.getAttribute('aria-pressed');
    expect(done()).toBe('true');
    await page.click('chores.done');
    expect(marked).toEqual([]);
    shown = 11;
    await page.click('chores.day.after');
    expect(done()).toBe('false');
    await page.click('chores.done');
    expect(marked).toEqual([ChoreState.CHORE_STATE_DONE]);
  });
});

describe('ChoresPage by the epoch', () => {
  it('gives a chore, or none on purpose, and counts who is open', async () => {
    const asked: Assign[] = [];
    const plan = GetChorePlanResponse.fromPartial({
      rules: { levelId: 'o', period: EPOCH, checking: NONE },
      editable: true,
      day: today,
      termId: 't3',
      terms: [{ id: 't3', number: 3, lastDay: { year: 2027, month: 2, day: 19 } }],
      chores: [{ id: 'g', name: 'Garderobe', seats: 1, missing: -1, uncovered: [3], weekdays: [3] }],
      pupils: [
        { studentId: 'leo', firstName: 'Leo', lastName: 'Keller', previousChore: 'Abfall' },
        { studentId: 'mael', firstName: 'Mael', lastName: 'Wyss', assignmentId: 'x', choreId: 'g' },
        { studentId: 'anna', firstName: 'Anna', lastName: 'Nussbaum', assignmentId: 'y', choreId: 'g' },
      ],
    });
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(EPOCH, NONE)),
      plan: () => Promise.resolve(plan),
      assign: (r: Assign) => (asked.push(r), Promise.resolve({})),
    });
    await page.click('chores.view.people');
    expect(page.text('chores.open')).toBe('Noch offen: 1');
    expect(page.text('chores.missing')).toBe('1 zu viel');
    expect(page.text('chores.uncovered')).toBe('Niemand da am Mittwoch');
    expect(page.text('chores.person')).toContain('Vorher: Abfall');
    await page.choose('chores.person.chore', 'g');
    await page.choose('chores.person.chore', '-', 1);
    expect(asked).toEqual([
      { studentId: 'leo', termId: 't3', choreId: 'g' },
      { studentId: 'mael', termId: 't3', classId: '', siteId: '', levelId: 'o' },
    ]);
  });
});

describe('a teacher whose own child is not shown', () => {
  it('says that the list is not complete, and calls nothing empty', async () => {
    const plan = GetChorePlanResponse.fromPartial({
      rules: { levelId: 'o', period: EPOCH, checking: NONE },
      editable: true,
      ownLeftOut: true,
      day: today,
      termId: 't3',
      terms: [{ id: 't3', number: 3, lastDay: { year: 2027, month: 2, day: 19 } }],
      chores: [{ id: 'g', name: 'Garderobe', seats: 1 }],
      days: [{ day: today, school: true, duties: [{ choreId: 'g' }] }],
    });
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(EPOCH, NONE)),
      plan: () => Promise.resolve(plan),
    });
    expect(page.text('chores.ownLeftOut')).toContain('Dein eigenes Kind steht nicht auf dieser Liste');
    expect(page.text('chores.duty')).toContain('Kein Kind, das du hier siehst');
    await page.click('chores.view.people');
    expect(page.text('chores.open')).toBe('Noch offen: 0, ohne dein eigenes Kind');
    // Her child has it: it lacks nobody, and it is not said to be empty.
    expect(page.all('chores.missing')).toHaveLength(0);
    expect(page.text('chores.overview')).toContain('Kein Kind, das du hier siehst');
    expect(page.text('chores.overview')).not.toContain('Niemand');
  });
});

describe('the address of the page', () => {
  it('holds what is shown, and an epoch that is none of the list opens the list as without', async () => {
    const asked: (string | undefined)[] = [];
    const page = await open(ChoresPage, {
      lists: () => Promise.resolve(lists(EPOCH, NONE)),
      plan: (_l: unknown, _d: unknown, term: string) => {
        asked.push(term);
        if (term === 'other') return Promise.reject(new GrpcError(3, 'term_id'));
        return Promise.resolve(
          GetChorePlanResponse.fromPartial({
            rules: { levelId: 'o', period: EPOCH, checking: NONE },
            day: today,
            termId: term || 't3',
            chores: [{ id: 'g', name: 'Garderobe' }],
            terms: ['t3', 'other'].map((id, i) => ({ id, number: i + 3, lastDay: { year: 2027, month: 2, day: 19 } })),
          }),
        );
      },
    });
    await page.click('chores.view.people');
    const address = () => TestBed.inject(Router).url;
    expect(address()).toBe('/?view=people');
    await page.choose('chores.term', 'other');
    expect(asked).toEqual(['', 'other', '']);
    expect(page.all('chores.failed')).toHaveLength(0);
    await page.choose('chores.term', 't3');
    expect(address()).toBe('/?view=people&epoch=t3');
  });
});

describe('ChoresPage by weeks', () => {
  const answer = GetClassChoresResponse.fromPartial({
    rules: { levelId: 'o', period: WEEKS, checking: WEEKLY, parents: true },
    editable: true,
    weeks: [
      { year: 2027, month: 1, day: 4 },
      { year: 2027, month: 1, day: 11 },
      { year: 2027, month: 1, day: 25 },
    ],
    chores: [{ id: 'tafel', name: 'Tafel putzen' }],
    students: [{ studentId: 'leo', firstName: 'Leo', lastName: 'Keller' }],
  });
  const api = { lists: () => Promise.resolve(lists(WEEKS, WEEKLY, 'k')), weeks: () => Promise.resolve(answer) };

  it('asks for a reason when the weeks overlap, and saves with it', async () => {
    const asked: Assign[] = [];
    const page = await open(ChoresPage, {
      ...api,
      assign: (r: Assign) => (asked.push(r), Promise.resolve({ overlap: !r.overrideReason, assignmentId: '' })),
    });
    // It opens on the week of today.
    expect((page.all('chores.week')[0] as HTMLSelectElement).value).toBe('1');
    await page.click('chores.weeks.give');
    await page.click('chores.weeks.save');
    expect(asked).toEqual([]);
    await page.choose('chores.weeks.child', 'leo');
    await page.choose('chores.weeks.chore', 'tafel');
    await page.click('chores.weeks.save');
    expect(page.text('chores.weeks.note')).toContain('hat schon jemand dieses Ämtli');
    await page.click('chores.weeks.save');
    expect(asked).toHaveLength(1);
    await page.type('chores.reason', 'Leo möchte nochmals');
    await page.click('chores.weeks.save');
    expect(asked[1]).toMatchObject({
      studentId: 'leo',
      firstWeek: answer.weeks[1],
      overrideReason: 'Leo möchte nochmals',
    });
    expect(page.all('chores.giveForm')).toHaveLength(0);
  });

  it('waits for the answer of a save that is under way instead of asking', async () => {
    let answered: () => void = () => undefined;
    const page = await open(ChoresPage, {
      ...api,
      saveChore: () => new Promise<void>((resolve) => (answered = resolve)),
    });
    await page.click('chores.view.items');
    await page.click('chores.add');
    await page.type('chores.name', 'Tafel');
    await page.click('chores.save');
    await page.click('chores.view.people');
    expect(page.all('shell.leave.stay')).toHaveLength(0);
    answered();
    await page.settle();
    expect(page.all('shell.leave.stay')).toHaveLength(0);
    expect(page.all('chores.weeks.give')).toHaveLength(1);
  });

  it('keeps what is typed when a name is too long, and asks before leaving it', async () => {
    const saved: string[] = [];
    const page = await open(ChoresPage, {
      ...api,
      saveChore: (_k: string, _l: unknown, c: { name: string }) => (saved.push(c.name), Promise.resolve()),
    });
    await page.click('chores.view.items');
    await page.click('chores.add');
    await page.type('chores.name', 'a'.repeat(61));
    await page.type('chores.note', 'Freitag');
    await page.click('chores.save');
    expect(saved).toEqual([]);
    expect(page.el.textContent).toContain('Höchstens 60 Zeichen.');
    expect((page.all('chores.note')[0] as HTMLInputElement).value).toBe('Freitag');
    await page.click('chores.view.print');
    await page.click('shell.leave.stay');
    expect(page.all('chores.form')).toHaveLength(1);
    await page.type('chores.name', 'Tafel');
    await page.click('chores.save');
    expect(saved).toEqual(['Tafel']);
  });
});

describe('the other pages of the chores', () => {
  it('shows a family what is given, without a number for a chore of the day', async () => {
    const page = await open(
      MyChoresPage,
      {
        mine: () =>
          Promise.resolve([
            {
              studentId: 'f',
              firstName: 'Finn',
              assignments: [{ id: 'a', choreName: 'Oben', note: '', day: today, checks: [] }],
            },
          ]),
      },
      Role.ROLE_STUDENT_OS,
    );
    expect(page.text('chores.mine.item')?.replace(/\s+/g, ' ')).toBe('ObenMontag, 11.01.2027');
  });

  it('offers no epoch without the epochs, and saves the rules of a level', async () => {
    const saved: object[] = [];
    const page = await open(
      ChoreRulesPage,
      {
        rules: () =>
          Promise.resolve(
            ListChoreRulesResponse.fromPartial({
              rules: [{ levelId: 'o', levelName: 'OS', period: WEEKS, checking: WEEKLY, parents: true }],
            }),
          ),
        saveRules: (_: string, r: object) => (saved.push(r), Promise.resolve()),
      },
      Role.ROLE_SCHOOL_ADMIN,
    );
    expect(page.text('chores.rules.line')).toBe('Jede Klasse · Schulwochen · einmal pro Woche · Eltern informiert');
    await page.click('chores.rules.edit');
    const periods = [...page.el.querySelectorAll('[data-e2e="chores.rules.period"] option')];
    expect(periods.map((o) => o.textContent?.trim())).toEqual(['Schulwochen', 'jeden Tag neu']);
    await page.choose('chores.rules.period', String(DAY));
    await page.click('chores.rules.again');
    await page.click('chores.rules.save');
    expect(saved).toEqual([expect.objectContaining({ period: DAY, checking: DAILY, again: true, parents: true })]);
  });
});
