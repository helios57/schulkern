import { Provider, Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject } from 'rxjs';
import { vi } from 'vitest';
import { ListHead, PhoneListChild } from '../../../gen/schulkern/core/v1/lists';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  EmergencyListChild,
  GetEmergencyListSettingsResponse,
  GetEmergencyListTasksResponse,
  GetImportantInfoResponse,
  OutdatedEmergencyList,
} from '../../../gen/schulkern/health/v1/emergency_list';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { OfficeTodos } from '../../core/people/office-todos';
import { peopleDictionary } from '../../core/people/people.i18n';
import { EventStream } from '../../core/rpc/events';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { EmergencyListApi } from './emergency-list.api';
import { EmergencyListPage } from './emergency-list.page';
import { HealthApi } from './health.api';
import { healthDictionary } from './health.i18n';
import { ImportantCard } from './important-card';
import { ImportantFamily } from './important-family';
import { EmergencyListSettings } from './list-settings';
import { EmergencyListTasks } from './list-tasks.row';
import { HealthSummary } from './summary-card';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const STALE = () => refused(GrpcStatus.ABORTED, 'stale');
const NO_FACTOR = () => refused(GrpcStatus.FAILED_PRECONDITION, 'STEP_UP_REQUIRED');

/** Renders a component against the answers in api; the second factor is given at once unless `run` says otherwise. */
async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  view = Role.ROLE_SECRETARY,
  run?: unknown,
  more: Provider[] = [],
) {
  const changes = signal(0);
  const info = signal<{ studentId: string } | null>(null);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { view: () => view, me: () => null, features: () => ['health'] } },
      { provide: StepUp, useValue: { run: run ?? ((command: () => Promise<unknown>) => command()) } },
    ],
  });
  const useValue = {
    changes,
    prints: signal(0),
    info,
    tasks: () => Promise.resolve({ reports: [], outdated: [] }),
    ...api,
  };
  TestBed.overrideComponent(component, { set: { providers: [{ provide: EmergencyListApi, useValue }, ...more] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('health', healthDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('people', peopleDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  if (
    component === (HealthSummary as unknown) ||
    component === (ImportantCard as unknown) ||
    component === (ImportantFamily as unknown)
  )
    fixture.componentRef.setInput('studentId', 'leo');
  if (component === (ImportantFamily as unknown)) fixture.componentRef.setInput('name', 'Leo');
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const field = async (id: string, set: (e: HTMLInputElement) => void, event: string) => {
    const input = all(id)[0] as HTMLInputElement;
    set(input);
    input.dispatchEvent(new Event(event));
    await settle();
  };
  return {
    changes,
    info,
    settle,
    all,
    page: fixture.componentInstance,
    text: (id: string) => all(id).map((e) => e.textContent?.trim() ?? ''),
    click: async (id: string, i = 0) => {
      all(id)[i]!.click();
      await settle();
    },
    type: (id: string, text: string) => field(id, (e) => (e.value = text), 'input'),
    choose: (id: string, value: string) => field(id, (e) => (e.value = value), 'change'),
    input: async (id: string) => {
      fixture.componentRef.setInput('studentId', id);
      await settle();
    },
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const child = (id: string, firstName: string, lastName: string, more: Partial<PhoneListChild> = {}) =>
  PhoneListChild.fromPartial({
    studentId: id,
    firstName,
    lastName,
    className: '3a',
    siteId: 's',
    levelId: 'l1',
    ...more,
  });

describe('Notfallliste', () => {
  const list = () => ({
    head: ListHead.fromPartial({
      levels: [
        { id: 'l1', name: 'Mittelstufe' },
        { id: 'l2', name: 'Oberstufe' },
      ],
    }),
    children: [
      { child: child('a', 'Zoe', 'Aebi'), classId: 'k1', important: false, text: '' },
      {
        child: child('b', 'Leo', 'Keller', {
          mobile: '+41790001122',
          persons: [
            {
              id: 'm',
              guardian: true,
              roleId: '',
              role: 'Mutter',
              firstName: 'Mirjam',
              lastName: 'Keller',
              phones: [{ kind: PhoneKind.PHONE_KIND_WORK, number: '+41440003344' }],
              email: '',
              noCustody: true,
              forbidden: false,
            },
          ],
        }),
        classId: 'k2',
        important: true,
        text: 'Diabetes',
      },
      {
        child: child('c', 'Mael', 'Wyss', { className: '7b', levelId: 'l2', notTo: ['Reto Wyss'], ownChild: true }),
        classId: 'k3',
        important: true,
        text: '',
      },
    ] as EmergencyListChild[],
  });

  it('shows whom to call and what is important, filtered and sorted, and prints just that', async () => {
    const prints: unknown[] = [];
    const url = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const p = await render(EmergencyListPage, {
      list: () => Promise.resolve(list()),
      choose: () => Promise.resolve(),
      print: (r: unknown) => {
        prints.push(r);
        return Promise.resolve({ data: new Uint8Array(), contentType: 'application/pdf', fileName: 'x.pdf' });
      },
    });
    expect(p.text('emergencyList.name')).toEqual(['Aebi Zoe', 'Keller Leo', 'Wyss Mael']);
    expect(p.text('important.shown')).toEqual(['Diabetes']);
    expect(p.text('emergencyList.ask')).toEqual(['im Sekretariat nachfragen']);
    expect(p.text('emergencyList.notTo')).toEqual(['Nicht an Reto Wyss übergeben']);
    expect(p.text('emergencyList.noPhone')).toHaveLength(2);
    expect(p.text('emergencyList.person')[0]).toContain('+41 44 000 33 44');
    expect(p.all('emergencyList.name').map((e) => e.getAttribute('href'))).toEqual(['/people/a', '/people/b', null]);
    await p.choose('emergencyList.sort', 'first');
    expect(p.text('emergencyList.name')).toEqual(['Keller Leo', 'Wyss Mael', 'Aebi Zoe']);
    p.all('emergencyList.only')[0]!.click();
    await p.settle();
    expect(p.text('emergencyList.count')).toEqual(['2 Kinder']);
    await p.choose('emergencyList.class', 'k2');
    expect(p.text('emergencyList.name')).toEqual(['Keller Leo']);
    await p.click('emergencyList.pdf');
    expect(prints).toEqual([{ siteId: '', levelId: '', classId: 'k2', onlyImportant: true, byFirstName: true }]);
    expect(p.text('emergencyList.printed')[0]).toContain('nur das Team');
    // A part of the list is none to hang up.
    await p.type('search', 'keller');
    await p.click('emergencyList.pdf');
    expect(p.text('emergencyList.printed')).toEqual([
      'Der gesuchte Teil der Liste ist gespeichert. Er zählt nicht als Aushang.',
    ]);
    await p.type('search', '');
    // The class goes with the level that has it no more; nobody is left, and everything comes back with one click.
    await p.choose('lists.filter.level', 'l2');
    expect(p.text('emergencyList.name')).toEqual(['Wyss Mael']);
    expect(p.all('emergencyList.class')).toHaveLength(0);
    url.mockRestore();
  });

  it('asks for the second factor once, stays shut when she closes the question, and never asks out of the blue', async () => {
    let answers: (() => Promise<unknown>)[] = [() => Promise.reject(new StepUpCancelled())];
    const api = { list: vi.fn(() => Promise.resolve(list())) };
    const run = (command: () => Promise<unknown>) => (answers.shift() ?? command)();
    const p = await render(EmergencyListPage, api, Role.ROLE_CARE_STAFF, run);
    expect(p.all('emergencyList.shut')).toHaveLength(1);
    p.changes.update((n) => n + 1);
    await p.settle();
    expect(api.list).not.toHaveBeenCalled();
    await p.click('emergencyList.open');
    expect(p.text('emergencyList.name')).toHaveLength(3);
    // The care staff has no page of a child, and none of the office's hints.
    expect(p.all('emergencyList.name').every((e) => e.tagName === 'SPAN')).toBe(true);
    api.list.mockImplementation(NO_FACTOR as never);
    p.changes.update((n) => n + 1);
    await p.settle();
    expect(p.text('emergencyList.old')[0]).toContain('hat sich etwas geändert');
    expect(p.text('emergencyList.name')).toHaveLength(3);
    answers = [() => Promise.reject(new Error('x'))];
    await p.click('emergencyList.reload');
    expect(p.all('emergencyList.failed')).toHaveLength(1);
    api.list.mockImplementation(() => Promise.resolve({ ...list(), children: [] }));
    await p.click('emergencyList.retry');
    expect(p.all('emergencyList.old')).toHaveLength(0);
    expect(p.text('emergencyList.none')).toHaveLength(1);
  });

  it('keeps an older answer from replacing a newer one', async () => {
    const waiting: ((l: unknown) => void)[] = [];
    const p = await render(EmergencyListPage, { list: () => new Promise((done) => waiting.push(done)) });
    void (p.page as unknown as { open(): Promise<void> }).open();
    await p.settle();
    waiting[1]!({ ...list(), children: list().children.slice(0, 1) });
    await p.settle();
    waiting[0]!(list());
    await p.settle();
    expect(p.text('emergencyList.name')).toEqual(['Aebi Zoe']);
  });

  it('names the lists that are out of date, prints one anew or takes it down', async () => {
    const old = OutdatedEmergencyList.fromPartial({
      printId: 'p',
      siteId: 's',
      levelId: 'l1',
      places: ['Spielhausen', 'Mittelstufe'],
      onlyImportant: true,
      printedByName: 'Andrea Brunner',
    });
    const whole = OutdatedEmergencyList.fromPartial({ printId: 'q' });
    let outdated = [old, whole];
    let gone = () => refused(GrpcStatus.INTERNAL, 'x') as Promise<void>;
    const prints: unknown[] = [];
    const p = await render(EmergencyListPage, {
      list: () => Promise.resolve(list()),
      tasks: () => Promise.resolve({ reports: [], outdated }),
      takeDown: () => gone(),
      print: (r: unknown) => (prints.push(r), Promise.reject(new Error('x'))),
    });
    expect(p.text('emergencyList.outdated.text')).toEqual([
      'Notfallliste Spielhausen, Mittelstufe, nur mit wichtigen Infos ist nicht mehr aktuell: neu drucken',
      'Notfallliste der ganzen Schule ist nicht mehr aktuell: neu drucken',
    ]);
    await p.click('emergencyList.outdated.print');
    expect(prints[0]).toMatchObject({ siteId: 's', levelId: 'l1', onlyImportant: true });
    expect(p.all('emergencyList.notPrinted')).toHaveLength(1);
    await p.click('emergencyList.outdated.gone', 1);
    expect(p.all('emergencyList.outdated.failed')).toHaveLength(1);
    gone = () => {
      outdated = [old];
      return Promise.resolve();
    };
    await p.click('emergencyList.outdated.gone', 1);
    expect(p.all('emergencyList.outdated')).toHaveLength(1);
    expect(p.all('emergencyList.outdated.failed')).toHaveLength(0);
  });
});

it('says before the print that her own child stands on the paper by name alone, also among those with important information', async () => {
  const children = [
    { child: child('a', 'Zoe', 'Aebi'), classId: 'k1', important: true, text: 'Asthma' },
    { child: child('c', 'Mael', 'Wyss', { ownChild: true }), classId: 'k2', important: false, text: '' },
  ] as EmergencyListChild[];
  const outdated = [
    OutdatedEmergencyList.fromPartial({ printId: 'p', classId: 'k1' }),
    OutdatedEmergencyList.fromPartial({ printId: 'q', classId: 'k2' }),
  ];
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
  const p = await render(EmergencyListPage, {
    list: () => Promise.resolve({ head: ListHead.fromPartial({}), children }),
    tasks: () => Promise.resolve({ reports: [], outdated }),
    print: () => Promise.resolve({ data: new Uint8Array(), contentType: 'application/pdf', fileName: 'x.pdf' }),
  });
  expect(p.text('emergencyList.partly')[0]).toContain('Bitte eine Person aus dem Team');
  expect(p.all('emergencyList.outdated.partly')).toHaveLength(1);
  p.all('emergencyList.only')[0]!.click();
  await p.settle();
  expect(p.all('emergencyList.partly')).toHaveLength(1);
  await p.click('emergencyList.pdf');
  expect(p.text('emergencyList.printed')[0]).toContain('zählt nicht als Aushang');
  await p.choose('emergencyList.class', 'k1');
  expect(p.all('emergencyList.partly')).toHaveLength(0);
  await p.click('emergencyList.pdf');
  expect(p.text('emergencyList.printed')[0]).toContain('nur das Team');
  vi.restoreAllMocks();
});

it('says which sites a teacher finds here and on the paper while the school shows her only her own', async () => {
  const head = (ownSiteOnly: boolean) =>
    ListHead.fromPartial({
      ownSiteOnly,
      sites: [
        { id: 's', name: 'Lernwil' },
        { id: 't', name: 'Spielhausen' },
      ],
    });
  const children = [
    { child: child('a', 'Zoe', 'Aebi'), classId: 'k1', important: false, text: '' },
    { child: child('b', 'Leo', 'Keller', { siteId: 't' }), classId: 'k2', important: false, text: '' },
  ] as EmergencyListChild[];
  let own = true;
  const p = await render(
    EmergencyListPage,
    { list: () => Promise.resolve({ head: head(own), children }), choose: () => Promise.resolve() },
    Role.ROLE_TEACHER,
  );
  expect(p.text('emergencyList.sites')[0]).toContain('auf dem Ausdruck stehen: Lernwil, Spielhausen.');
  await p.choose('lists.filter.site', 't');
  expect(p.text('emergencyList.sites')).toEqual(['Deine Schule zeigt dir die Kinder deiner Standorte.']);
  own = false;
  p.changes.update((n) => n + 1);
  await p.settle();
  expect(p.all('emergencyList.sites')).toHaveLength(0);
});

it('hears of every change that a printed list shows, also the name of a class', () => {
  const heard = new Map<string, Subject<{ payload: Uint8Array }>>();
  const of = (type: string) => heard.set(type, new Subject()).get(type)!;
  TestBed.configureTestingModule({
    providers: [
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}) } },
      { provide: EventStream, useValue: { of, snapshots: new Subject() } },
      EmergencyListApi,
    ],
  });
  const api = TestBed.inject(EmergencyListApi);
  heard.get('schulkern.core.v1.SchoolSettingsChanged')!.next({ payload: new Uint8Array() });
  // The list itself is not read again for it: every look is an entry of the access log.
  expect([api.prints(), api.changes()]).toEqual([1, 0]);
  heard.get('schulkern.core.v1.ContactListsChanged')!.next({ payload: new Uint8Array() });
  expect([api.prints(), api.changes()]).toEqual([1, 1]);
});

describe('Wichtige Infos', () => {
  const answer = (more: Partial<GetImportantInfoResponse> = {}) =>
    GetImportantInfoResponse.fromPartial({
      text: { text: 'Diabetes' },
      rowVersion: 3n,
      changedAt: new Date('2027-01-11T07:00:00Z'),
      changedByName: 'Andrea Brunner',
      canChange: true,
      canDecide: true,
      ...more,
    });
  const report = {
    text: { text: 'Asthma', unreadable: false, givenUp: false },
    rowVersion: 7n,
    reportedAt: undefined,
    reportedByName: 'Mirjam Keller',
  };

  it('opens, is changed in place, and keeps what is typed when somebody else saved', async () => {
    let held = answer();
    const saves: unknown[][] = [];
    let save: () => Promise<unknown> = STALE;
    const p = await render(ImportantCard, {
      important: () => Promise.resolve(held),
      save: (...args: unknown[]) => (saves.push(args), save()),
    });
    expect(p.all('important.shown')).toHaveLength(0);
    await p.click('important.show');
    expect(p.text('important.shown')).toEqual(['Diabetes']);
    expect(p.text('important.meta')).toEqual(['Geändert am 11.01.2027 von Andrea Brunner']);
    await p.click('important.edit');
    await p.type('important.text', 'Diabetes, Traubenzucker');
    held = answer({ rowVersion: 4n, text: { text: 'Epilepsie', unreadable: false, givenUp: false } });
    p.info.set({ studentId: 'leo' });
    await p.settle();
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Diabetes, Traubenzucker');
    await p.click('important.save');
    expect(saves[0]!.slice(1)).toEqual(['leo', 3n, 'Diabetes, Traubenzucker']);
    expect(p.text('important.failed')[0]).toContain('Jemand anders');
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Diabetes, Traubenzucker');
    await p.click('important.failed.reload');
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Epilepsie');
    // It says who was told, and that nothing changed.
    for (const [changed, guardiansTold, coachTold, said] of [
      [true, true, true, 'Eltern und Coach haben'],
      [true, true, false, 'Die Eltern haben einen Hinweis'],
      [true, false, true, 'Der Coach hat'],
      [true, false, false, 'wissen nichts davon'],
      [false, false, false, 'Es hat sich nichts geändert'],
    ] as const) {
      save = () => Promise.resolve({ rowVersion: 5n, changed, guardiansTold, coachTold });
      if (p.all('important.text').length === 0) await p.click('important.edit');
      await p.click('important.save');
      expect(p.all('important.text')).toHaveLength(0);
      expect(p.text('important.saved')[0]).toContain(said);
    }
  });

  it('confirms a report or not, over the versions on the screen', async () => {
    let held = answer({ report });
    const decisions: unknown[] = [];
    let decide: () => Promise<void> = () => refused(GrpcStatus.INTERNAL, 'x') as Promise<void>;
    const p = await render(ImportantCard, {
      important: () => Promise.resolve(held),
      decide: (r: unknown) => (decisions.push(r), decide()),
    });
    await p.click('important.show');
    expect(p.text('important.report.text')).toEqual(['Asthma']);
    await p.click('important.confirm');
    expect(p.text('important.failed')[0]).not.toBe('');
    decide = () => {
      held = answer();
      return Promise.resolve();
    };
    await p.click('important.decline');
    expect(decisions[1]).toMatchObject({ studentId: 'leo', rowVersion: 3n, reportVersion: 7n, confirm: false });
    expect(p.all('important.report')).toHaveLength(0);
    expect(p.text('important.saved')[0]).toContain('Nicht übernommen');
  });

  it('closes instead of asking for the second factor by itself, and forgets the child it showed', async () => {
    let read: () => Promise<unknown> = () => Promise.resolve(answer());
    const p = await render(ImportantCard, { important: () => read() });
    await p.click('important.show');
    await p.input('nora');
    expect(p.all('important.shown')).toHaveLength(0);
    await p.click('important.show');
    read = NO_FACTOR;
    p.info.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('important.shown')).toHaveLength(1);
    p.info.set({ studentId: '' });
    await p.settle();
    expect(p.all('important.shown')).toHaveLength(0);
    read = () => refused(GrpcStatus.INTERNAL, 'x');
    await p.click('important.show');
    expect(p.text('important.failed')[0]).not.toBe('');
  });

  it('takes the report of a guardian and her consent to the list', async () => {
    let held = answer({ canChange: false, canDecide: false, canReport: true });
    let send: () => Promise<void> = STALE;
    const reports: unknown[] = [];
    let agree: () => Promise<void> = () => refused(GrpcStatus.INTERNAL, 'x') as Promise<void>;
    const p = await render(
      ImportantFamily,
      {
        important: () => Promise.resolve(held),
        report: (r: unknown) => (reports.push(r), send()),
        agree: () => agree(),
      },
      Role.ROLE_GUARDIAN,
    );
    const page = p.page as unknown as ImportantFamily;
    expect(p.text('important.agree.meta')[0]).toContain('Ohne deine Zustimmung');
    await p.click('important.edit');
    expect(page.typed()).toBe(false);
    await p.type('important.text', 'Asthma');
    expect(page.typed()).toBe(true);
    // The other parent reported something meanwhile: it stands there, and her words stay.
    held = { ...held, report: { ...report, reportedByName: 'Reto Wyss', text: { ...report.text, text: 'Bus' } } };
    await p.click('important.send');
    expect(reports[0]).toMatchObject({ rowVersion: 3n, reportVersion: 0n, text: 'Asthma' });
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Asthma');
    expect(p.text('important.waiting.text')).toEqual(['Bus']);
    send = () => {
      held = { ...held, report };
      return Promise.resolve();
    };
    await p.click('important.send');
    expect(p.text('important.saved')[0]).toContain('sobald das Sekretariat');
    expect(p.text('important.waiting.text')).toEqual(['Asthma']);
    expect(page.typed()).toBe(false);
    // Her open report is what she goes on writing.
    await p.click('important.edit');
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Asthma');
    await p.click('important.cancel');
    const box = () => p.all('important.agree')[0] as HTMLInputElement;
    await p.click('important.agree');
    expect(p.all('important.agree.failed')).toHaveLength(1);
    expect(box().checked).toBe(false);
    agree = () => {
      held = { ...held, onList: true, consentAt: new Date('2027-01-11T07:00:00Z'), consentByName: 'Mirjam Keller' };
      return Promise.resolve();
    };
    await p.click('important.agree');
    expect(box().checked).toBe(true);
    expect(p.text('important.agree.meta')[0]).toContain('Zugestimmt am 11.01.2027 von Mirjam Keller');
    // Somebody whom the server does not tell who else wrote reads the days alone.
    agree = () => {
      const reportedAt = new Date('2027-01-11T07:00:00Z');
      held = { ...held, consentByName: '', report: { ...report, reportedAt, reportedByName: '' } };
      return Promise.resolve();
    };
    await p.click('important.agree');
    expect(p.text('important.agree.meta')[0]).toContain('Zugestimmt am 11.01.2027. Du kannst');
    expect(p.text('important.waiting')[0]).toContain('Gemeldet am 11.01.2027, wartet');
  });

  it('marks a reported change on the closed card live, and no longer once it is decided', async () => {
    const info = signal<{ studentId: string } | null>(null);
    let reported = false;
    let held = answer();
    const list = {
      info,
      changes: signal(0),
      prints: signal(0),
      important: () => Promise.resolve(held),
      // No event comes in this test: the open card knows from its own answer that the report is gone.
      decide: () => {
        held = answer();
        return Promise.resolve();
      },
    };
    const health = {
      health: signal(null),
      summary: () => Promise.resolve({ allergies: [], canKeepImportantInfo: true, importantInfoReported: reported }),
    };
    TestBed.overrideComponent(ImportantCard, { set: { providers: [{ provide: EmergencyListApi, useValue: list }] } });
    const p = await render(HealthSummary, list, Role.ROLE_SECRETARY, undefined, [
      { provide: HealthApi, useValue: health },
    ]);
    await p.input('leo');
    await TestBed.inject(I18n).register('health', healthDictionary);
    await p.settle();
    expect(p.all('important')).toHaveLength(1);
    expect(p.all('important.reported')).toHaveLength(0);
    reported = true;
    held = answer({ report });
    info.set({ studentId: 'nora' });
    await p.settle();
    expect(p.all('important.reported')).toHaveLength(0);
    info.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('important.reported')).toHaveLength(1);
    await p.click('important.show');
    await p.click('important.confirm');
    expect(p.all('important.reported')).toHaveLength(0);
  });

  it('keeps what is typed when the second factor is too old for the new text', async () => {
    let read: () => Promise<unknown> = () => Promise.resolve(answer());
    let confirm = () => Promise.reject(new StepUpCancelled()) as Promise<unknown>;
    // The question for the second factor comes only when it is needed.
    const run = (command: () => Promise<unknown>) =>
      command().catch((error: unknown) =>
        String(error).includes('STEP_UP') ? confirm().then(command) : Promise.reject(error),
      );
    const p = await render(ImportantCard, { important: () => read(), save: STALE }, Role.ROLE_SECRETARY, run);
    const typed = () => (p.all('important.text')[0] as HTMLTextAreaElement).value;
    await p.click('important.show');
    await p.click('important.edit');
    await p.type('important.text', 'Diabetes, Traubenzucker');
    await p.click('important.save');
    read = NO_FACTOR;
    await p.click('important.failed.reload');
    expect(typed()).toBe('Diabetes, Traubenzucker');
    expect(p.text('important.failed')[0]).toContain('Jemand anders');
    confirm = () => {
      read = () =>
        Promise.resolve(answer({ rowVersion: 4n, text: { text: 'Epilepsie', unreadable: false, givenUp: false } }));
      return Promise.resolve();
    };
    await p.click('important.failed.reload');
    expect(typed()).toBe('Epilepsie');
  });

  it('writes nothing over a text that does not open, unless it was given up', async () => {
    const LOCKED = { text: '', unreadable: true, givenUp: false };
    const LOST = { text: '', unreadable: true, givenUp: true };
    let held = answer({ text: LOCKED, report });
    const p = await render(ImportantCard, { important: () => Promise.resolve(held) });
    const next = async (more: Partial<GetImportantInfoResponse>) => {
      held = answer(more);
      p.info.set({ studentId: 'leo' });
      await p.settle();
    };
    await p.click('important.show');
    expect(p.text('important.unreadable')[0]).toContain('lässt sich zurzeit nicht öffnen');
    expect(p.all('important.edit')).toHaveLength(0);
    expect(p.all('important.confirm')).toHaveLength(0);
    await next({ text: LOST, report });
    expect(p.text('important.unreadable')[0]).toContain('erfasst ihn neu');
    expect(p.all('important.edit')).toHaveLength(1);
    expect(p.all('important.confirm')).toHaveLength(1);
    await next({ report: { ...report, text: LOCKED } });
    expect(p.all('important.report.unreadable')).toHaveLength(1);
    // Its key may come back: the report is not thrown away either.
    expect(p.all('important.decline')).toHaveLength(0);
    await next({ report: { ...report, text: LOST } });
    expect(p.all('important.decline')).toHaveLength(1);
  });

  it('says to a guardian that a text or the open report does not open, and takes no change over it', async () => {
    const LOCKED = { text: '', unreadable: true, givenUp: false };
    let held = answer({ report: { ...report, text: LOCKED } });
    const p = await render(ImportantFamily, { important: () => Promise.resolve(held) }, Role.ROLE_GUARDIAN);
    const next = async (more: Partial<GetImportantInfoResponse>) => {
      held = answer(more);
      p.info.set({ studentId: 'leo' });
      await p.settle();
    };
    expect(p.text('important.waiting.unreadable')[0]).toContain('lässt sich zurzeit nicht öffnen');
    expect(p.all('important.waiting.text')).toHaveLength(0);
    expect(p.all('important.edit')).toHaveLength(0);
    await next({ text: LOCKED });
    expect(p.all('important.edit')).toHaveLength(0);
    // A report that was given up: she starts from what holds.
    await next({ report: { ...report, text: { ...LOCKED, givenUp: true } } });
    await p.click('important.edit');
    expect((p.all('important.text')[0] as HTMLTextAreaElement).value).toBe('Diabetes');
  });

  it('says when it did not load', async () => {
    const p = await render(ImportantFamily, { important: () => refused(GrpcStatus.INTERNAL, 'x') }, Role.ROLE_GUARDIAN);
    expect(p.all('important.notLoaded')).toHaveLength(1);
  });
});

it('tells the office on the dashboard what the emergency list asks of it', async () => {
  const p = await render(EmergencyListTasks, {
    tasks: () =>
      Promise.resolve(
        GetEmergencyListTasksResponse.fromPartial({
          reports: [{ studentId: 'leo', studentName: 'Leo Keller', reportedAt: new Date('2027-01-11T07:00:00Z') }],
          outdated: [{ printId: 'p', places: ['Oberstufe'] }],
        }),
      ),
  });
  await TestBed.inject(I18n).register('health', healthDictionary);
  await p.settle();
  expect(p.text('people.dashboard.importantInfo')[0]).toContain(
    'Änderung der wichtigen Infos von Leo Keller bestätigen',
  );
  expect(p.all('people.dashboard.importantInfo')[0]!.getAttribute('href')).toBe('/people/leo');
  expect(p.text('people.dashboard.emergencyList')[0]).toContain('Notfallliste Oberstufe ist nicht mehr aktuell');
  expect(TestBed.inject(OfficeTodos).any()).toBe(true);
});

it('changes the foot of the printed list, and keeps what is typed when it is refused', async () => {
  let held = GetEmergencyListSettingsResponse.fromPartial({ numbers: '144', sentence: 'Vertraulich', rowVersion: 1n });
  let save: () => Promise<Date | undefined> = () =>
    refused(GrpcStatus.INVALID_ARGUMENT, 'school_phone') as Promise<undefined>;
  const saves: unknown[] = [];
  const p = await render(EmergencyListSettings, {
    settings: () => Promise.resolve(held),
    saveSettings: (r: unknown) => (saves.push(r), save()),
  });
  expect(p.text('settings.emergencyList.phone.value')).toEqual(['noch nicht erfasst']);
  await p.click('settings.emergencyList.edit');
  await p.type('settings.emergencyList.phone', 'abc');
  await p.click('settings.emergencyList.save');
  expect(p.text('settings.emergencyList.failed')[0]).toContain('Telefonnummer der Schule');
  save = STALE;
  await p.type('settings.emergencyList.phone', '044 000 33 00');
  await p.click('settings.emergencyList.save');
  expect((p.all('settings.emergencyList.phone')[0] as HTMLInputElement).value).toBe('044 000 33 00');
  save = () => {
    held = { ...held, schoolPhone: '+41440003300' };
    return Promise.resolve(new Date('2027-01-11T07:00:00Z'));
  };
  await p.click('settings.emergencyList.save');
  expect(saves[2]).toMatchObject({
    rowVersion: 1n,
    schoolPhone: '044 000 33 00',
    numbers: '144',
    sentence: 'Vertraulich',
  });
  expect(p.text('settings.emergencyList.phone.value')).toEqual(['+41 44 000 33 00']);
  expect(p.text('settings.emergencyList.saved')[0]).toContain('08:00');
});
