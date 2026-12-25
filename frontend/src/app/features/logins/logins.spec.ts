import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { vi } from 'vitest';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  GetStudentLoginsResponse,
  ListLoginLogResponse,
  ListLoginServicesResponse,
  ListLoginsResponse,
  LoginAction,
  LoginEntryRow,
  LoginReason,
  LoginServiceSettings,
  LoginState,
  LoginValue,
  LoginsChanged,
  NewLogin,
} from '../../../gen/schulkern/logins/v1/logins';
import { Subject } from 'rxjs';
import { AuthService } from '../../core/auth/auth.service';
import { StepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { loginServiceChange } from '../../core/people/login-audit';
import { SessionStore } from '../../core/rpc/session.store';
import { School } from '../../core/school';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { peopleDictionary } from '../../core/people/people.i18n';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { ChildLogins } from './child-logins';
import { LoginEntryPage } from './entry.page';
import { FamilyLoginsPage } from './family.page';
import { LoginLogPage } from './log.page';
import { LoginsApi } from './logins.api';
import { loginsDictionary } from './logins.i18n';
import { LoginsPage } from './overview.page';
import { LoginServicesPage, wrongIn } from './services.page';
import { SHOWN_MS } from './uncovered';
import { cells, madeUp, printable } from './words';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));

/** Renders a page or part of the feature against the answers in api; changes is the live change. */
async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  inputs: Record<string, unknown> = {},
  view = Role.ROLE_SCHOOL_ADMIN,
  demo = false,
) {
  const changes = signal(0);
  const live = new Subject<LoginsChanged>();
  const steps: string[] = [];
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: 'login', children: [] }]),
      { provide: LoginsApi, useValue: { changes, live, choose: () => Promise.resolve(), ...api } },
      { provide: SessionStore, useValue: { view: () => view } },
      { provide: School, useValue: { testing: () => ({ build: 'x', demo, videosUrl: '' }) } },
      { provide: AuthService, useValue: { signOut: () => Promise.resolve(steps.push('signed out')) } },
      {
        provide: StepUp,
        useValue: {
          run: (command: () => Promise<unknown>, action: string) => {
            steps.push(action);
            return command();
          },
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('shell', shellDictionary);
  await i18n.register('logins', loginsDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(component);
  for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
  const el: HTMLElement = fixture.nativeElement;
  const at = (id: string, nth = 0) => el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)[nth] ?? null;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  const shown = (e: Element) => (e.textContent ?? '').replace(/\s+/g, ' ').trim();
  await settle();
  return {
    at,
    settle,
    steps,
    fixture,
    /** A live change; without a word about it, a reconnect. */
    change: async (about?: Partial<LoginsChanged>) => {
      if (about) live.next(LoginsChanged.fromPartial(about));
      changes.update((n) => n + 1);
      await settle();
    },
    html: () => el.innerHTML,
    all: (id: string) => [...el.querySelectorAll(`[data-e2e="${id}"]`)].map(shown),
    text: (id: string) => (at(id) ? shown(at(id)!) : ''),
    click: async (id: string, nth = 0) => {
      at(id, nth)!.click();
      await settle();
    },
    type: async (id: string, text: string, nth = 0) => {
      const input = at(id, nth) as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event(input.tagName === 'SELECT' ? 'change' : 'input'));
      await settle();
    },
    values: (id: string) => [...el.querySelectorAll<HTMLInputElement>(`[data-e2e="${id}"]`)].map((i) => i.value),
  };
}

const hide = (state: 'hidden' | 'visible') => {
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(state);
  document.dispatchEvent(new Event('visibilitychange'));
};

const field = (fieldId: string, name: string, secret: boolean, text = '', filled = true) =>
  LoginValue.fromPartial({ fieldId, name, secret, filled, text });

const nora = (canPrint = true, writable = true) =>
  GetStudentLoginsResponse.fromPartial({
    student: { id: 'nora', firstName: 'Nora', lastName: 'Keller', className: 'OS 7/8', readable: true, writable },
    canPrint,
    forSchool: canPrint,
    birthDate: canPrint ? { year: 2012, month: 3, day: 14 } : undefined,
    email: canPrint ? 'nora@example.ch' : '',
    logins: [
      {
        service: { id: 'a', name: 'Lernplattform', address: 'https://lernen.example.ch' },
        rowVersion: 1n,
        values: [field('u', 'Benutzername', false, 'nora.keller'), field('p', 'Passwort', true)],
      },
      {
        service: { id: 't', name: 'Tipptrainer' },
        rowVersion: 4n,
        outsideLevel: true,
        values: [field('q', 'Passwort', true)],
      },
    ],
  });

const SECRET = 'Bamo-tige-47';
const revealed = [LoginValue.fromPartial({ fieldId: 'p', name: 'Passwort', secret: true, filled: true, text: SECRET })];

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('the logins of a child', () => {
  const child = (api: Record<string, unknown> = {}) =>
    render(
      ChildLogins,
      { student: () => Promise.resolve(nora()), reveal: () => Promise.resolve(revealed), ...api },
      {
        studentId: 'nora',
      },
    );

  // UJ-17.S132: covered at first, one call for one service, covered again after a minute.
  it('uncovers one service for a minute', async () => {
    const calls: string[] = [];
    const page = await child({
      reveal: (student: string, service: string) => {
        calls.push(`${student} ${service}`);
        return Promise.resolve(revealed);
      },
    });
    expect(page.all('login.text')).toEqual([
      'nora.keller',
      '••••••••Passwort ist verdeckt',
      '••••••••Passwort ist verdeckt',
    ]);
    expect(page.text('login.control')).toBe(
      'Geburtsdatum14.03.2012KlasseOS 7/8Natelnicht eingetragenE-Mailnora@example.ch',
    );
    await page.click('login.reveal');
    expect(calls).toEqual(['nora a']);
    expect(page.steps).toEqual(['logins.stepUp.reveal']);
    expect(page.all('login.text')).toEqual(['nora.keller', SECRET, '••••••••Passwort ist verdeckt']);
    vi.advanceTimersByTime(SHOWN_MS - 1);
    await page.settle();
    expect(page.html()).toContain(SECRET);
    vi.advanceTimersByTime(1);
    await page.settle();
    expect(page.html()).not.toContain(SECRET);
  });

  it('covers it at once when the page is hidden, left or changed, and never shows an answer nobody looks at', async () => {
    let answer: (values: LoginValue[]) => void = () => undefined;
    const page = await child({ reveal: () => new Promise<LoginValue[]>((resolve) => (answer = resolve)) });
    const uncover = async () => {
      await page.click('login.reveal');
      answer(revealed);
      await page.settle();
    };
    for (const act of [
      () => hide('hidden'),
      () => window.dispatchEvent(new Event('pagehide')),
      () => page.change({ studentId: 'nora', serviceId: 'a', fieldIds: ['p'] }),
      () => page.click('login.cover'),
    ]) {
      hide('visible');
      await page.settle();
      await uncover();
      expect(page.html()).toContain(SECRET);
      await act();
      await page.settle();
      expect(page.html()).not.toContain(SECRET);
    }
    hide('visible');
    await page.settle();
    await page.click('login.reveal');
    hide('hidden');
    answer(revealed);
    hide('visible');
    await page.settle();
    expect(page.html()).toContain(SECRET); // she came back before the answer was drawn
    hide('hidden');
    await page.settle();
    await page.click('login.reveal');
    answer(revealed);
    await page.settle();
    hide('visible');
    await page.settle();
    expect(page.html()).not.toContain(SECRET);
  });

  // UJ-17.S133: what another change says leaves a password in sight; one that nobody heard of covers it when the login is another one.
  it('stays uncovered while something else changes, and is covered when its login is another one after a reconnect', async () => {
    let stored = nora();
    const again = () => {
      const [first, ...rest] = stored.logins;
      stored = GetStudentLoginsResponse.fromPartial({
        ...stored,
        logins: [{ ...first!, rowVersion: first!.rowVersion + 1n }, ...rest],
      });
    };
    const page = await child({ student: () => Promise.resolve(stored) });
    await page.click('login.reveal');
    await page.change({ studentId: 'leo', serviceId: 'a', fieldIds: ['p'] });
    await page.change({ studentId: 'nora', serviceId: 't', fieldIds: ['q'] });
    await page.change({ serviceId: 't' });
    expect(page.html()).toContain(SECRET);
    again(); // somebody corrected the user name
    await page.change({ studentId: 'nora', serviceId: 'a', fieldIds: ['u'] });
    expect(page.html()).toContain(SECRET);
    await page.change();
    expect(page.html()).toContain(SECRET);
    again();
    await page.change();
    expect(page.html()).not.toContain(SECRET);
  });

  it('keeps the focus on the one button, and hands a late answer to nobody after the child was closed', async () => {
    let answer: (values: LoginValue[]) => void = () => undefined;
    const page = await child({ reveal: () => new Promise<LoginValue[]>((resolve) => (answer = resolve)) });
    document.body.append(page.fixture.nativeElement);
    page.at('login.reveal')!.focus();
    await page.click('login.reveal');
    answer(revealed);
    await page.settle();
    expect(document.activeElement).toBe(page.at('login.cover'));
    await page.click('login.cover');
    expect(document.activeElement).toBe(page.at('login.reveal'));
    await page.click('login.reveal');
    const timers = vi.getTimerCount();
    page.fixture.destroy();
    answer(revealed);
    await Promise.resolve();
    expect(vi.getTimerCount()).toBeLessThanOrEqual(timers);
    expect(page.html()).not.toContain(SECRET);
  });

  // UJ-17.E133, E134.
  it('drops everything about the child when the right has ended, and asks for a new sign-in where there is no second factor', async () => {
    let why = () => refused(GrpcStatus.FAILED_PRECONDITION, 'SIGN_IN_AGAIN');
    const page = await child({ reveal: () => why() });
    await page.click('login.reveal');
    expect(page.text('login.again')).toContain('Melde dich neu an');
    expect(page.at('login.failed')).toBeNull();
    await page.click('login.again.go');
    expect(page.steps).toContain('signed out');
    why = () => refused(GrpcStatus.UNAVAILABLE, '');
    await page.click('login.reveal');
    expect(page.at('login.failed')).not.toBeNull();
    why = () => refused(GrpcStatus.PERMISSION_DENIED, 'student');
    let gone = 0;
    page.fixture.componentInstance.gone.subscribe(() => gone++);
    await page.click('login.reveal');
    expect(page.all('login.service')).toEqual([]);
    expect(gone).toBe(1);
  });

  // UJ-17.E132: what is typed survives the save of somebody else until she takes the new state.
  it('sends the version it was opened with, keeps the typed text and leaves an empty password alone', async () => {
    const sent: NewLogin[] = [];
    let answer: () => Promise<unknown> = () => refused(GrpcStatus.ABORTED, 'stale');
    let stored = nora();
    const page = await child({
      student: () => Promise.resolve(stored),
      save: (_service: string, rows: NewLogin[]) => {
        sent.push(...rows);
        return answer();
      },
    });
    await page.click('login.edit');
    expect(page.values('login.input')).toEqual(['nora.keller', '']);
    await page.type('login.input', 'nora.k');
    stored = GetStudentLoginsResponse.fromPartial({ ...stored, logins: [{ ...stored.logins[0]!, rowVersion: 2n }] });
    await page.change();
    expect(page.values('login.input')).toEqual(['nora.k', '']);
    await page.click('login.save');
    expect(sent).toEqual([
      {
        studentId: 'nora',
        rowVersion: 1n,
        values: [
          { fieldId: 'u', text: 'nora.k', clear: false },
          { fieldId: 'p', text: '', clear: false },
        ],
      },
    ]);
    expect(page.text('login.notSaved')).toContain('Inzwischen hat jemand anderes');
    await page.click('login.notSaved.reload');
    expect(page.values('login.input')).toEqual(['nora.keller', '']);
    answer = () => Promise.resolve();
    // A made-up password after *Feld leeren* is what is saved, not the wish to empty the field.
    await page.click('login.clear', 1);
    await page.click('login.makeUp');
    expect((page.at('login.clear', 1) as HTMLInputElement).checked).toBe(false);
    const made = page.values('login.input')[1];
    expect(made).toMatch(/^[A-Z][a-z]{3}-[a-z]{4}-\d\d$/);
    await page.click('login.save');
    expect(sent.at(-1)!.values[1]).toEqual({ fieldId: 'p', text: made, clear: false });
    expect(page.steps).toContain('logins.stepUp.save');
    expect(sent.at(-1)!.rowVersion).toBe(2n);
    expect(page.text('login.saved')).toBe('Zugangsdaten für Lernplattform gespeichert');
    await page.click('login.edit');
    await page.type('login.input', 'Łucja');
    await page.click('login.clear', 1);
    await page.click('login.save');
    expect(sent).toHaveLength(2); // a character no slip can show
    await page.type('login.input', ' '); // nothing and a space leave the user name as it is
    await page.click('login.save');
    expect(sent.at(-1)!.values).toEqual([
      { fieldId: 'u', text: '', clear: false },
      { fieldId: 'p', text: '', clear: true },
    ]);
  });

  // UJ-17.S133: a family only looks.
  it('shows a family neither what identifies the child nor a way to change or print', async () => {
    const page = await child({ student: () => Promise.resolve(nora(false, false)) });
    for (const id of ['login.control', 'login.edit', 'login.print']) expect(page.at(id), id).toBeNull();
    expect(page.at('login.reveal')).not.toBeNull();
  });
});

const student = (id: string, firstName: string, lastName: string, more = {}) => ({
  id,
  firstName,
  lastName,
  classId: 'c1',
  className: 'OS 7/8',
  siteId: 's1',
  levelId: 'l1',
  readable: true,
  writable: true,
  logins: [{ serviceId: 'a', state: LoginState.LOGIN_STATE_FULL }],
  ...more,
});

const list = (more = {}) =>
  ListLoginsResponse.fromPartial({
    services: [{ id: 'a', name: 'Lernplattform' }],
    students: [
      student('jonas', 'Jonas', 'Flury', { writable: false }),
      student('nora', 'Nora', 'Keller', {
        logins: [
          { serviceId: 'a', state: LoginState.LOGIN_STATE_FULL },
          { serviceId: 't', state: LoginState.LOGIN_STATE_PARTLY },
        ],
      }),
      student('leo', 'Leo', 'Keller', { readable: false, writable: false, classId: 'c2', className: '3a', logins: [] }),
    ],
    canPrintClass: true,
    ...more,
  });

describe('the overview', () => {
  // UJ-17.S132, E130.
  it('lists whom she may open, and names another child only for a search, with who helps', async () => {
    const page = await render(LoginsPage, { list: () => Promise.resolve(list()) });
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas', 'Keller Nora']);
    expect(page.all('logins.row.state')).toEqual(['1 von 1 vollständig', '1 von 2 vollständig']);
    await page.type('logins.search', 'k');
    expect(page.all('logins.row.name')).toEqual(['Keller Nora']);
    await page.type('logins.search', 'kel');
    expect(page.all('logins.row.name')).toEqual(['Keller Nora', 'Keller Leo']);
    expect(page.all('logins.row.other')).toEqual(['Das Sekretariat oder der Coach kann weiterhelfen.']);
    expect(page.all('logins.open')).toHaveLength(1);
    await page.type('logins.search', 'niemand');
    expect(page.text('search.none')).toContain('Niemand gefunden.');
    expect(page.at('logins.demo')).toBeNull();
  });

  it('closes a child the filter hides or the server takes away', async () => {
    let answer = list();
    const page = await render(LoginsPage, {
      list: () => Promise.resolve(answer),
      student: () => Promise.resolve(nora()),
    });
    await page.click('logins.open', 1);
    expect(page.all('login.name')).toEqual(['Lernplattform', 'Tipptrainer']);
    await page.type('logins.search', 'jon');
    await page.type('logins.search', '');
    expect(page.all('login.name')).toEqual([]);
    await page.click('logins.open', 1);
    answer = ListLoginsResponse.fromPartial({ ...answer, students: [answer.students[0]!] });
    hide('visible'); // she comes back to an old tab
    await page.settle();
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas']);
    expect(page.all('login.name')).toEqual([]);
    // The sentence stays, whatever is loaded, until she opens another child.
    await page.change();
    expect(page.text('login.lost')).toContain('Du kannst die Zugangsdaten dieses Kindes nicht mehr sehen.');
    await page.click('logins.open');
    expect(page.at('login.lost')).toBeNull();
  });

  // What somebody typed for a child is asked about before another one opens, and no filter takes it away.
  it('asks before what is typed for a child is lost', async () => {
    const page = await render(LoginsPage, {
      list: () => Promise.resolve(list()),
      student: () => Promise.resolve(nora()),
    });
    await page.click('logins.open', 1);
    await page.click('login.edit');
    await page.type('login.input', 'Neu-1', 1);
    await page.type('logins.search', 'jon');
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas', 'Keller Nora']);
    await page.click('logins.open');
    await page.click('shell.leave.stay');
    expect(page.values('login.input')).toEqual(['nora.keller', 'Neu-1']);
    await page.click('logins.open');
    await page.click('shell.leave.go');
    expect(page.all('login.form')).toEqual([]);
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas']);
  });

  // UJ-17.S132: REQ-CUST-GOV-050.
  it('opens on the level she chose last and keeps the next one', async () => {
    const chosen: unknown[] = [];
    const levels = [
      { id: 'l1', name: 'Oberstufe' },
      { id: 'l2', name: 'Mittelstufe' },
    ];
    const all = list({ levels, scope: { siteId: '', levelId: 'l2' } });
    all.students[0]!.levelId = 'l2';
    all.students[0]!.logins = [];
    const page = await render(LoginsPage, {
      list: () => Promise.resolve(all),
      choose: (c: unknown) => Promise.resolve(chosen.push(c)),
    });
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas']);
    expect(page.all('logins.row.state')).toEqual(['kein Dienst']); // never "0 von 0"
    await page.type('lists.filter.level', '');
    expect(page.all('logins.row.name')).toEqual(['Flury Jonas', 'Keller Nora']);
    expect(chosen).toEqual([{ siteId: '', levelId: '' }]);
  });

  // UJ-17.S134.
  it('prints a class for the office alone and names who has no page', async () => {
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    URL.createObjectURL = vi.fn(() => 'blob:x');
    URL.revokeObjectURL = vi.fn();
    const asked: unknown[] = [];
    let answer: () => Promise<unknown> = () =>
      Promise.resolve({
        data: new Uint8Array(),
        without: ['Tim Aebi'],
        barred: ['Mia Roth'],
        fileName: 'x.pdf',
      });
    const page = await render(
      LoginsPage,
      {
        list: () => Promise.resolve(list()),
        print: (whom: unknown) => {
          asked.push(whom);
          return answer();
        },
      },
      {},
      Role.ROLE_SCHOOL_ADMIN,
      true,
    );
    expect(page.at('logins.demo')).not.toBeNull();
    expect(page.at('logins.printClass')).toBeNull();
    await page.type('logins.filter.class', 'c1');
    await page.click('logins.printClass');
    expect(asked).toEqual([{ classId: 'c1' }]);
    expect(page.text('logins.without')).toBe('Noch ohne Zugangsdaten, darum ohne Seite: Tim Aebi.');
    expect(page.text('logins.barred')).toContain('Mia Roth');
    answer = () => refused(GrpcStatus.NOT_FOUND, 'login');
    await page.click('logins.printClass');
    expect(page.text('logins.nothing')).toBe('In dieser Klasse hat noch niemand Zugangsdaten.');
  });

  it('shows a family its children, and an empty page to whoever has none', async () => {
    const page = await render(FamilyLoginsPage, {
      list: () => Promise.resolve(list({ students: [student('nora', 'Nora', 'Keller')] })),
      student: () => Promise.resolve(nora(false, false)),
    });
    expect(page.all('logins.child.name')).toEqual(['Nora Keller']);
    TestBed.resetTestingModule();
    const empty = await render(FamilyLoginsPage, { list: () => Promise.resolve(list({ students: [] })) });
    expect(empty.text('logins.empty')).toBe('Hier sind keine Zugangsdaten für dich.');
  });
});

// UJ-17.S133: an answer that comes later never moves a button that is already there.
describe('the logins of several children', () => {
  async function family() {
    const answers = new Map<string, { resolve: (r: GetStudentLoginsResponse) => void; reject: (e: Error) => void }>();
    const page = await render(FamilyLoginsPage, {
      list: () =>
        Promise.resolve(
          ListLoginsResponse.fromPartial({
            students: ['Leo', 'Nora'].map((firstName) => ({
              id: firstName.toLowerCase(),
              firstName,
              lastName: 'Keller',
            })),
          }),
        ),
      student: (id: string) => new Promise((resolve, reject) => answers.set(id, { resolve, reject })),
    });
    return { page, answers };
  }

  it('appear together, whichever answer comes first, and stay while they are read again', async () => {
    const { page, answers } = await family();
    expect(page.all('logins.child.name')).toEqual(['Leo Keller', 'Nora Keller']);
    answers.get('nora')!.resolve(nora(false, false));
    await page.settle();
    expect(page.all('login.reveal')).toEqual([]);
    answers.get('leo')!.resolve(nora(false, false));
    await page.settle();
    expect(page.all('login.reveal')).toHaveLength(4);
    await page.change();
    expect(page.all('login.reveal')).toHaveLength(4);
  });

  it('do not wait for a child whose logins could not be read', async () => {
    const { page, answers } = await family();
    answers.get('nora')!.resolve(nora(false, false));
    answers.get('leo')!.reject(new Error('down'));
    await page.settle();
    expect(page.all('login.failed')).toHaveLength(1);
    expect(page.all('login.reveal')).toHaveLength(2);
  });
});

describe('entering for a class', () => {
  const row = (studentId: string, rowVersion: bigint, user: string, filled: boolean) =>
    LoginEntryRow.fromPartial({
      studentId,
      rowVersion,
      values: [field('u', 'Benutzername', false, user, user !== ''), field('p', 'Passwort', true, '', filled)],
    });
  let rows: LoginEntryRow[];
  let sent: NewLogin[][];
  let saving: () => Promise<unknown>;
  const open = async () => {
    const all = list();
    const page = await render(LoginEntryPage, {
      list: () =>
        Promise.resolve(
          ListLoginsResponse.fromPartial({
            ...all,
            students: [
              student('a', 'Anna', 'Aebi'),
              student('b', 'Beat', 'Bieri', { classId: 'c2', className: 'OS 8/9' }),
              student('c', 'Cla', 'Caduff'),
            ],
          }),
        ),
      entry: () => Promise.resolve(rows),
      save: (_service: string, list: NewLogin[]) => {
        sent.push(list);
        return saving();
      },
    });
    await page.type('entry.service', 'a');
    return page;
  };
  const paste = async (page: Awaited<ReturnType<typeof open>>, text: string, nth: number) => {
    const event = new Event('paste', { cancelable: true, bubbles: true });
    Object.assign(event, { clipboardData: { getData: () => text } });
    page.at('entry.input', nth)!.dispatchEvent(event);
    await page.settle();
    return event.defaultPrevented;
  };
  beforeEach(() => {
    rows = [row('a', 1n, 'anna.aebi', true), row('b', 0n, '', false), row('c', 0n, '', false)];
    sent = [];
    saving = () => Promise.resolve({ rows: [{}, {}] });
  });

  // UJ-17.S131.
  it('takes a column from a spreadsheet, makes up what is missing and saves all at once', async () => {
    const page = await open();
    expect(page.text('entry.count')).toBe('Noch nichts Neues eingetragen.');
    expect(await paste(page, 'ein Wort', 2)).toBe(false); // the browser pastes it itself
    expect(await paste(page, 'beat.bieri\r\ncla.caduff\r\nzu.viel\r\n', 2)).toBe(true);
    expect(page.values('entry.input')).toEqual(['anna.aebi', '', 'beat.bieri', '', 'cla.caduff', '']);
    expect(page.text('entry.note')).toBe('2 Zeilen eingefügt, ab Bieri Beat. Ohne Platz und nicht eingefügt: 1.');
    expect(page.text('entry.makeUp')).toBe('Fehlende Passwörter erfinden (2)');
    await page.click('entry.makeUp');
    const made = page.values('entry.input');
    expect(made[1]).toBe(''); // Anna's is stored
    expect(made[3]).toMatch(/^[A-Z][a-z]{3}-[a-z]{4}-\d\d$/);
    // A filter hides a row and loses nothing.
    await page.type('entry.class', 'c1');
    expect(page.all('entry.row.name')).toEqual(['Aebi Anna', 'Caduff Cla']);
    expect(page.text('entry.count')).toBe(
      'Neu: 4. Geändert: 0. Unverändert: 2. Davon durch die Auswahl verborgen: 1. Sie werden mitgespeichert.',
    );
    expect((page.at('entry.service') as HTMLSelectElement).disabled).toBe(true);
    await page.click('entry.save');
    expect(sent).toEqual([
      [
        {
          studentId: 'b',
          rowVersion: 0n,
          values: [
            { fieldId: 'u', text: 'beat.bieri', clear: false },
            { fieldId: 'p', text: made[3], clear: false },
          ],
        },
        {
          studentId: 'c',
          rowVersion: 0n,
          values: [
            { fieldId: 'u', text: 'cla.caduff', clear: false },
            { fieldId: 'p', text: made[5], clear: false },
          ],
        },
      ],
    ]);
    expect(page.text('entry.saved')).toBe('Bei 2 Kindern gespeichert');
  });

  it('keeps a row in which something is typed in its place whatever is searched for', async () => {
    const page = await open();
    await page.type('entry.input', 'beat', 2);
    await page.type('search', 'caduff');
    expect(page.all('entry.row.name')).toEqual(['Bieri Beat', 'Caduff Cla']);
    expect(page.text('search.found')).toBe('1 von 3');
  });

  // Nothing typed, a space and an empty cell of a pasted column leave what is stored; the count says what is new and what is changed.
  it('takes nothing for a wish to delete', async () => {
    const page = await open();
    await page.type('entry.input', '');
    await page.type('entry.input', ' ', 1);
    page.at('entry.input')!.dispatchEvent(new Event('change'));
    expect(page.values('entry.input').slice(0, 1)).toEqual(['anna.aebi']);
    expect(page.text('entry.count')).toBe('Noch nichts Neues eingetragen.');
    await paste(page, '\nbeat\n', 0);
    await page.type('entry.input', 'Neu-1', 1);
    expect(page.values('entry.input').slice(0, 4)).toEqual(['anna.aebi', 'Neu-1', 'beat', '']);
    expect(page.text('entry.count')).toBe('Neu: 1. Geändert: 1. Unverändert: 4.');
    let done: (answer: unknown) => void = () => undefined;
    saving = () => new Promise((resolve) => (done = resolve));
    await page.click('entry.save');
    // Whoever leaves or types while it is being saved loses nothing without a word.
    expect((page.at('entry.input') as HTMLInputElement).readOnly).toBe(true);
    expect(page.fixture.componentInstance.mayLeave()).toBeInstanceOf(Promise);
    await page.settle();
    await page.click('shell.leave.stay');
    done({ rows: [{}, {}] });
    await page.settle();
    expect(sent.flat().flatMap((r) => r.values)).toEqual([
      { fieldId: 'u', text: 'beat', clear: false },
      { fieldId: 'p', text: 'Neu-1', clear: false },
    ]);
  });

  // UJ-17.E132.
  it('keeps what others did not touch when somebody was faster', async () => {
    const page = await open();
    await paste(page, 'beat\tNeu-1\ncla\tNeu-2', 2);
    saving = () => refused(GrpcStatus.ABORTED, 'stale');
    rows = [rows[0]!, row('b', 1n, 'b.bieri', true), rows[2]!];
    await page.change(); // the live change of the other save touches nothing that is typed
    expect(page.values('entry.input').slice(2)).toEqual(['beat', 'Neu-1', 'cla', 'Neu-2']);
    await page.click('entry.save');
    expect(page.text('entry.notSaved')).toContain('Inzwischen hat jemand anderes');
    await page.click('entry.notSaved.reload');
    expect(page.values('entry.input').slice(2)).toEqual(['b.bieri', '', 'cla', 'Neu-2']);
    expect(page.all('entry.row.changed')).toEqual(['inzwischen geändert']);
    expect(page.text('entry.count')).toBe('Neu: 2. Geändert: 0. Unverändert: 4.');
  });

  it('drops the one child she may not enter any more, names it and keeps the rest', async () => {
    const page = await open();
    await paste(page, 'beat\tNeu-1\ncla\tNeu-2', 2);
    saving = () => refused(GrpcStatus.PERMISSION_DENIED, 'student');
    await page.click('entry.save');
    expect(page.text('entry.notSaved')).toContain('Mindestens ein Kind darfst du nicht mehr eintragen');
    rows = [rows[0]!, rows[2]!];
    await page.click('entry.notSaved.reload');
    expect(page.text('entry.note')).toBe('Nicht mehr in deiner Liste und nicht gespeichert: Beat Bieri.');
    expect(page.values('entry.input')).toEqual(['anna.aebi', '', 'cla', 'Neu-2']);
    expect(page.all('entry.row.changed')).toEqual([]);
    saving = () => Promise.resolve({ rows: [{}] });
    await page.click('entry.save');
    expect(sent.at(-1)!.map((r) => r.studentId)).toEqual(['c']);
  });

  it('asks before typed logins are lost', async () => {
    const page = await open();
    expect(page.fixture.componentInstance.mayLeave()).toBe(true);
    await page.type('entry.input', 'Neu', 3);
    const answers: boolean[] = [];
    const ask = async (button: string) => {
      const left = Promise.resolve(page.fixture.componentInstance.mayLeave()).then((l) => answers.push(l));
      await page.settle();
      await page.click(button);
      await left;
    };
    await ask('shell.leave.stay');
    expect(page.values('entry.input')[3]).toBe('Neu');
    await ask('shell.leave.go');
    expect(answers).toEqual([false, true]);
    expect(page.values('entry.input')[3]).toBe('');
  });

  it('marks a text no slip can print', async () => {
    const page = await open();
    await page.type('entry.input', 'Łukasz', 2);
    expect(page.at('entry.input', 2)!.getAttribute('aria-invalid')).toBe('true');
    expect((page.at('entry.save') as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('the services of the school', () => {
  const stored = () =>
    ListLoginServicesResponse.fromPartial({
      levels: [
        { id: 'l1', name: 'Mittelstufe' },
        { id: 'l2', name: 'Oberstufe' },
      ],
      services: [
        {
          id: 't',
          rowVersion: 3n,
          name: 'Tipptrainer',
          levelIds: ['l2'],
          children: 12,
          fields: [
            { id: 'u', name: 'Benutzername', filled: 12 },
            { id: 'p', name: 'Passwort', secret: true, filled: 12 },
            { id: 'x', name: 'Ohne Umlaute', filled: 1 },
          ],
        },
      ],
    });

  // UJ-17.S130, S136.
  it('asks with the number of children before anything stored goes', async () => {
    const saved: [LoginServiceSettings, number][] = [];
    const removed: unknown[] = [];
    let answer: () => Promise<unknown> = () => Promise.resolve();
    const page = await render(LoginServicesPage, {
      services: () => Promise.resolve(stored()),
      saveService: (s: LoginServiceSettings, n: number) => {
        saved.push([s, n]);
        return answer();
      },
      removeService: (id: string, n: number) => {
        removed.push([id, n]);
        return answer();
      },
    });
    expect(page.text('service.levels')).toBe('Oberstufe');
    expect(page.text('service.fields')).toBe('Benutzername, Passwort (verdeckt), Ohne Umlaute');
    await page.click('service.edit');
    // A covered field that holds something stays covered.
    expect((page.at('service.field.secret', 1) as HTMLInputElement).disabled).toBe(true);
    // An open field with values may be covered, and opened again as long as that is not saved.
    await page.click('service.field.secret', 2);
    expect((page.at('service.field.secret', 2) as HTMLInputElement).disabled).toBe(false);
    await page.click('service.field.remove', 2);
    await page.click('service.save');
    expect(saved).toEqual([]);
    expect(page.text('service.ask')).toBe(
      'Das Feld «Ohne Umlaute» ist bei 1 Kind ausgefüllt. Beim Speichern wird dieser Eintrag gelöscht.',
    );
    await page.click('service.save');
    expect(saved[0]![1]).toBe(1);
    expect(saved[0]![0].rowVersion).toBe(3n);
    document.body.append(page.fixture.nativeElement);
    await page.click('service.remove');
    expect(document.activeElement).toBe(page.at('service.remove.cancel'));
    await page.click('service.remove.cancel');
    expect(document.activeElement).toBe(page.at('service.remove'));
    await page.click('service.remove');
    expect(page.text('service.removing')).toContain('die Zugangsdaten von 12 Kindern');
    expect(removed).toEqual([]);
    answer = () => refused(GrpcStatus.ABORTED, 'stale');
    await page.click('service.remove.go');
    expect(removed).toEqual([['t', 12]]);
    expect(page.at('service.notSaved.reload')).not.toBeNull();
  });

  it('starts a new service with the usual two fields and says what is missing', async () => {
    let answer: () => Promise<unknown> = () => refused(GrpcStatus.ALREADY_EXISTS, 'name');
    const page = await render(LoginServicesPage, {
      services: () => Promise.resolve(stored()),
      saveService: () => answer(),
    });
    await page.click('service.add');
    expect(page.values('service.field.name')).toEqual(['Benutzername', 'Passwort']);
    await page.click('service.save');
    expect(page.html()).toContain('Gib dem Dienst einen Namen.');
    await page.type('service.name', 'Tipptrainer');
    await page.click('service.save');
    expect(page.text('service.refused')).toBe('Es gibt schon einen Dienst mit diesem Namen.');
    answer = () => Promise.resolve();
    await page.click('service.field.up', 1);
    expect(page.values('service.field.name')).toEqual(['Passwort', 'Benutzername']);
    await page.click('service.save');
    expect(page.text('service.saved')).toBe('Tipptrainer gespeichert');
  });

  it('knows a wrong service', () => {
    const ok = LoginServiceSettings.fromPartial({ name: 'x', allLevels: true, fields: [{ name: 'PIN' }] });
    expect(wrongIn(ok)).toEqual({});
    expect(
      Object.keys(wrongIn({ ...ok, name: ' ', address: 'javascript:x', allLevels: false, fields: [] })).sort(),
    ).toEqual(['address', 'fields', 'levels', 'name']);
    expect(wrongIn({ ...ok, address: 'https://a@b.ch' }).address).toBeDefined();
  });
});

describe('the log', () => {
  // UJ-17.S135.
  it('names who, what and of how many children that day', async () => {
    const asked: unknown[] = [];
    const page = await render(
      LoginLogPage,
      {
        log: (request: unknown) => {
          asked.push(request);
          return Promise.resolve(
            ListLoginLogResponse.fromPartial({
              actors: [{ id: 'l', name: 'Lukas Meier' }],
              students: [{ id: 'n', name: 'Nora Keller' }],
              more: true,
              entries: [
                {
                  id: 'e1',
                  at: new Date('2027-01-11T07:05:00Z'),
                  actorName: 'Lukas Meier',
                  actorUserId: 'l',
                  actorRole: 'TEACHER',
                  action: LoginAction.LOGIN_ACTION_VIEWED,
                  studentName: 'Nora Keller',
                  services: ['Lernplattform'],
                  childrenThatDay: 12,
                  reason: LoginReason.LOGIN_REASON_TEACHES,
                  since: { year: 2027, month: 1, day: 11 },
                  enteredByName: 'Lukas Meier',
                  enteredHerself: true,
                },
                { id: 'e2', action: LoginAction.LOGIN_ACTION_DELETED, studentName: '', services: ['Tipptrainer'] },
              ],
            }),
          );
        },
      },
      {},
      Role.ROLE_DPO_AUDITOR,
    );
    expect(page.at('log.back')).toBeNull(); // the overview is the office's
    expect(page.all('log.row.action')).toEqual(['Angesehen', 'Gelöscht']);
    expect(page.all('log.row.person')).toEqual(['Lukas Meier', 'automatisch']);
    expect(page.all('log.row.role')).toEqual(['Lehrperson']);
    expect(page.all('log.row.why')).toEqual(['unterrichtet seit 11.01.2027, eingeschrieben von Lukas Meier']);
    expect(page.all('log.row.herself')).toEqual(['selbst eingeschrieben']);
    expect(page.all('log.row.day')).toEqual(['an diesem Tag bei 12 Kindern']);
    expect(page.all('log.row.child')).toEqual(['Nora Keller', 'nicht mehr erfasst']);
    await page.click('log.more');
    await page.type('log.person', 'l');
    expect(asked).toEqual([
      { studentId: '', actorUserId: '', after: '' },
      { studentId: '', actorUserId: '', after: 'e2' },
      { studentId: '', actorUserId: 'l', after: '' },
    ]);
  });

  it('puts a changed service of the audit trail into words', () => {
    const i18n = { t: (key: string, p?: object) => `${key} ${JSON.stringify(p)}` };
    const change = (before: string, after: string) =>
      loginServiceChange(i18n as never, { action: 'LOGIN_SERVICE_CHANGED', before, after });
    expect(change('', 'A')).toContain('loginServiceAdded');
    expect(change('A', '')).toContain('loginServiceRemoved');
    expect(change('A', 'B')).toContain('loginServiceChanged');
    expect(loginServiceChange(i18n as never, { action: 'MEAL_WAIVED', before: '', after: '' })).toBeUndefined();
  });
});

describe('words', () => {
  it('makes up a password a child can type, never twice the same in a class', () => {
    const made = Array.from({ length: 200 }, madeUp);
    expect(made.every((w) => /^[BDFGMNRST][aeio][bdfgmnrst][aeio]-([bdfgmnrst][aeio]){2}-[2-9]{2}$/.test(w))).toBe(
      true,
    );
    expect(new Set(made).size).toBeGreaterThan(195);
  });

  it('reads a pasted column and what a slip can print', () => {
    expect(cells('a\r\nb\r\n')).toEqual([['a'], ['b']]);
    expect(cells(' a \tb\n\nc')).toEqual([['a', 'b'], [''], ['c']]);
    expect(['Zoë–€ «1»', 'Łucja', 'a\u0001', '密'].map(printable)).toEqual([true, false, false, false]);
  });
});
