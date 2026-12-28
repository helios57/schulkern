import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { PushBrowser } from '../account/push-device';
import { knownPush, rememberPush } from '../account/push-known';
import { AuthError, AuthService } from '../auth/auth.service';
import { StepUp } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { NotificationStore } from '../notifications/notifications.store';
import { PageOwner } from '../page-owner';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { SessionEnd } from '../session-end';
import { LossSheet } from './loss.sheet';
import { Unsaved } from '../unsaved';
import { featureCatalog } from './features';
import { OfflineReady } from './offline-ready';
import { Shell } from './shell';
import { shellDictionary } from './shell.i18n';

/** WhoAmI as the server answers it for Mirjam (seed UP-01) on the fixtures' day. */
const mirjam: WhoAmIResponse = {
  userId: '0198',
  firstName: 'Mirjam',
  lastName: 'Keller',
  email: 'mirjam@example.ch',
  roles: [Role.ROLE_GUARDIAN],
  features: [],
  today: { year: 2027, month: 1, day: 11 },
  appearance: undefined,
  locale: 'de-CH',
  env: 'development',
  build: 'dev',
  appearanceVersion: 0n,
  device: '',
  gradeLabels: [],
  yearReports: true,
  weekPlans: false,
  chores: false,
  studyTimeName: '',
  roleNames: [],
};

describe('Shell', () => {
  afterEach(() => vi.restoreAllMocks());

  async function render(roles: Role[]) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'login', children: [] },
          { path: 'overview', children: [] },
        ]),
        provideNgGoRpc(),
        SessionStore,
        NotificationStore,
        OfflineReady,
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    TestBed.inject(School).name.set('Freie Spiel-Schule');
    TestBed.inject(School).shortName.set('Spiel-Schule');
    const store = TestBed.inject(SessionStore);
    store.me.set({ ...mirjam, roles });
    const fixture = TestBed.createComponent(Shell);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    return { fixture, el, at, store, i18n };
  }

  it('shows the school, the person, the role and the navigation', async () => {
    const { at, el } = await render([Role.ROLE_GUARDIAN]);
    expect(at('shell.brand.school')!.textContent).toBe('Spiel-Schule');
    expect(at('shell.account.open')!.querySelector('.sk-vh')!.textContent).toBe('Konto von Mirjam Keller');
    expect(at('shell.account.name')!.textContent).toBe('Mirjam Keller');
    expect(at('shell.account.role')!.textContent).toBe('Elternteil');
    expect(at('shell.account.signout')!.textContent!.trim()).toBe('Abmelden');
    expect(el.querySelector('.sk-avatar')!.textContent).toBe('MK');
    expect(el.querySelector('nav')!.getAttribute('aria-label')).toBe('Hauptnavigation');
    expect(at('shell.nav.start')!.textContent!.trim()).toBe('Start');
    // One role: no role switcher; the connection is not being restored: no banner.
    expect(at('shell.account.view')).toBeNull();
    expect(at('shell.connection.lost')).toBeNull();
    // The settings are the school admin's (slice 1B.1).
    expect(at('shell.nav.settings')).toBeNull();
  });

  it('a part that arrives after she has signed out has no place any more', async () => {
    const lost: unknown[] = [];
    const note = (event: PromiseRejectionEvent) => {
      event.preventDefault();
      lost.push(event.reason);
    };
    addEventListener('unhandledrejection', note);
    try {
      const { fixture, store } = await render([Role.ROLE_TEACHER]);
      store.me.set({ ...mirjam, roles: [Role.ROLE_TEACHER, Role.ROLE_GUARDIAN], features: ['safety', 'comm'] });
      fixture.detectChanges();
      fixture.destroy();
      await Promise.all([import('../../features/safety/alarm-strip'), import('../../features/comm/phone-hint')]);
      await new Promise((done) => {
        const { port1, port2 } = new MessageChannel();
        port1.onmessage = done;
        port2.postMessage('');
      });
      expect(lost).toEqual([]);
    } finally {
      removeEventListener('unhandledrejection', note);
    }
  });

  it('gives the office the core navigation without Start', async () => {
    const entries = (el: HTMLElement) =>
      [...el.querySelectorAll<HTMLElement>('nav a')].map((a) => a.getAttribute('data-e2e'));
    const admin = await render([Role.ROLE_SCHOOL_ADMIN]);
    expect(entries(admin.el)).toEqual([
      'shell.nav.overview',
      'shell.nav.people',
      'shell.nav.daily',
      'shell.nav.dates',
      'shell.nav.settings',
    ]);
    TestBed.resetTestingModule();
    const secretary = await render([Role.ROLE_SECRETARY]);
    expect(entries(secretary.el)).toEqual([
      'shell.nav.overview',
      'shell.nav.people',
      'shell.nav.daily',
      'shell.nav.dates',
    ]);
    TestBed.resetTestingModule();
    const teacher = await render([Role.ROLE_TEACHER]);
    expect(entries(teacher.el)).toEqual(['shell.nav.start', 'shell.nav.daily', 'shell.nav.lists', 'shell.nav.dates']);
  });

  it('gives a teacher the enrolments entry with the epochs feature, and a family no such entry (slice 2D.12)', async () => {
    const entries = (el: HTMLElement) =>
      [...el.querySelectorAll<HTMLElement>('nav a')].map((a) => a.getAttribute('data-e2e'));
    const teacher = await render([Role.ROLE_TEACHER]);
    teacher.store.me.set({ ...mirjam, roles: [Role.ROLE_TEACHER], features: ['epochs'] });
    await teacher.fixture.whenStable();
    expect(entries(teacher.el)).toEqual([
      'shell.nav.start',
      'shell.nav.modules',
      'shell.nav.daysheet',
      'shell.nav.coachees',
      'shell.nav.lists',
      'shell.nav.enrolments',
      'shell.nav.dates',
    ]);
    expect(teacher.at('shell.nav.enrolments')!.getAttribute('href')).toBe('/modules/enrolments');
    TestBed.resetTestingModule();
    for (const role of [Role.ROLE_GUARDIAN, Role.ROLE_STUDENT_OS]) {
      const family = await render([role]);
      family.store.me.set({ ...mirjam, roles: [role], features: ['epochs'] });
      await family.fixture.whenStable();
      expect(entries(family.el)).not.toContain('shell.nav.enrolments');
      TestBed.resetTestingModule();
    }
  });

  it('keeps four entries and puts the others behind Mehr when there are more than five (design/AUTHORING §4)', async () => {
    const { at, el, fixture, store } = await render([Role.ROLE_SCHOOL_ADMIN]);
    const ids = (root: Element) =>
      [...root.querySelectorAll(':scope > a')].map((a) => a.getAttribute('data-e2e')!.replace('shell.nav.', ''));
    const nav = el.querySelector('nav')!;
    // Five entries fill the five places: no Mehr.
    store.me.set({ ...mirjam, roles: [Role.ROLE_GUARDIAN], features: ['epochs', 'comm', 'meals'] });
    await fixture.whenStable();
    expect(ids(nav)).toEqual(['start', 'meals', 'plan', 'post', 'dates']);
    expect(at('shell.more')).toBeNull();

    store.me.set({ ...mirjam, roles: [Role.ROLE_SCHOOL_ADMIN], features: ['epochs', 'meals'] });
    await fixture.whenStable();
    expect(ids(nav)).toEqual(['overview', 'people', 'modules', 'meals']);
    const more = at('shell.more')!;
    expect(more.textContent!.trim()).toBe('Mehr');
    expect(ids(at('shell.more.list')!)).toEqual(['exports', 'daily', 'weekPlans', 'dates', 'settings']);
    // The full label in the panel, not the short one of the bar.
    expect(at('shell.nav.settings')!.textContent!.trim()).toBe('Einstellungen');
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(more.getAttribute('aria-current')).toBeNull();

    const click = async (target: HTMLElement) => {
      target.click();
      await fixture.whenStable();
      return more.getAttribute('aria-expanded');
    };
    expect(await click(more)).toBe('true');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await fixture.whenStable();
    expect(more.getAttribute('aria-expanded')).toBe('false');
    expect(await click(more)).toBe('true');
    expect(await click(document.body)).toBe('false');
    expect(await click(more)).toBe('true');
    expect(await click(more)).toBe('false');
    // Another entry of the bar leads away: the list does not stay open over its page.
    TestBed.inject(Router).resetConfig([{ path: '**', children: [] }]);
    expect(await click(more)).toBe('true');
    expect(await click(at('shell.nav.people')!)).toBe('false');
  });

  it('gives every view all its entries with every feature on, at most five places in the bar of the phone', async () => {
    const { el, fixture, store } = await render([Role.ROLE_GUARDIAN]);
    const ids = (root: Element | null) =>
      [...(root?.querySelectorAll(':scope > a') ?? [])].map((a) =>
        a.getAttribute('data-e2e')!.replace('shell.nav.', ''),
      );
    const features = [...new Set(Object.values(featureCatalog).map((entry) => entry.feature))];
    const views: [Role, string[], string[]][] = [
      [Role.ROLE_GUARDIAN, ['start', 'daily', 'plan', 'weekTasks'], ['documents', 'post', 'dates', 'logins']],
      [Role.ROLE_STUDENT_OS, ['start', 'plan', 'weekTasks', 'documents'], ['post', 'dates', 'logins']],
      [
        Role.ROLE_TEACHER,
        ['start', 'emergency', 'modules', 'meals'],
        ['daily', 'coachees', 'lists', 'enrolments', 'reports', 'weekTasks', 'post', 'dates', 'logins'],
      ],
      [
        Role.ROLE_SECRETARY,
        ['overview', 'people', 'modules', 'meals'],
        ['exports', 'daily', 'weekPlans', 'post', 'dates', 'logins'],
      ],
      [
        Role.ROLE_SCHOOL_ADMIN,
        ['overview', 'people', 'modules', 'meals'],
        ['exports', 'daily', 'weekPlans', 'weekTasks', 'post', 'dates', 'logins', 'settings'],
      ],
      [Role.ROLE_KITCHEN_STAFF, ['kitchen', 'menu', 'lunch', 'daysheet', 'dates'], []],
      [Role.ROLE_CARE_STAFF, ['pickup', 'daily', 'lists', 'reports'], ['weekTasks', 'post', 'dates']],
      [Role.ROLE_FINANCE_ADMIN, ['start', 'meals', 'exports', 'daysheet'], ['post', 'dates']],
      [Role.ROLE_DPO_AUDITOR, ['start', 'dates', 'logins', 'access', 'audit'], []],
    ];
    for (const [role, bar, more] of views) {
      store.me.set({ ...mirjam, roles: [role], features, weekPlans: true });
      await fixture.whenStable();
      expect(ids(el.querySelector('nav')), Role[role]).toEqual(bar);
      expect(ids(el.querySelector('[data-e2e="shell.more.list"]')), Role[role]).toEqual(more);
      expect(bar.length + (more.length > 0 ? 1 : 0)).toBeLessThanOrEqual(5);
    }
  });

  it('marks the one entry whose page is open, in every view with every feature on (issue 431)', async () => {
    const { el, fixture, store } = await render([Role.ROLE_GUARDIAN]);
    const router = TestBed.inject(Router);
    router.resetConfig([{ path: '**', children: [] }]);
    const marked = async (url: string) => {
      await router.navigateByUrl(url);
      await fixture.whenStable();
      return [...el.querySelectorAll('nav a[aria-current="page"]')].map((a) => a.getAttribute('data-e2e'));
    };
    const features = [...new Set(Object.values(featureCatalog).map((entry) => entry.feature))];
    for (const role of Object.values(Role).filter((r): r is Role => typeof r === 'number' && r > 0)) {
      store.me.set({ ...mirjam, roles: [role], features });
      await fixture.whenStable();
      for (const a of [...el.querySelectorAll('nav a')]) {
        expect(await marked(a.getAttribute('href')!), Role[role]).toEqual([a.getAttribute('data-e2e')]);
      }
    }
    store.me.set({ ...mirjam, roles: [Role.ROLE_TEACHER], features });
    await fixture.whenStable();
    expect(await marked('/modules/catalog?view=timetable')).toEqual(['shell.nav.modules']);
    expect(await marked('/modules/enrolments/history')).toEqual(['shell.nav.enrolments']);
    expect(await marked('/lists/classes')).toEqual(['shell.nav.lists']);
    expect(await marked('/account')).toEqual([]);
  });

  it('marks Mehr as current while one of its pages is open', async () => {
    const { at, fixture, store } = await render([Role.ROLE_SCHOOL_ADMIN]);
    store.me.set({ ...mirjam, roles: [Role.ROLE_SCHOOL_ADMIN], features: ['epochs', 'meals'] });
    const router = TestBed.inject(Router);
    router.resetConfig([{ path: '**', children: [] }]);
    await router.navigateByUrl('/settings/lists?tab=rooms');
    await fixture.whenStable();
    expect(at('shell.more')!.getAttribute('aria-current')).toBe('true');
    await router.navigateByUrl('/people');
    await fixture.whenStable();
    expect(at('shell.more')!.getAttribute('aria-current')).toBeNull();
    // One entry for the daily pages: it is current on each of them.
    store.me.set({ ...mirjam, roles: [Role.ROLE_SCHOOL_ADMIN], features: ['epochs', 'absences', 'bus'] });
    for (const [page, current] of [
      ['/bus', 'page'],
      ['/modules/daysheet', 'page'],
      ['/people', null],
    ] as const) {
      await router.navigateByUrl(page);
      await fixture.whenStable();
      expect(at('shell.nav.daily')!.getAttribute('aria-current'), page).toBe(current);
    }
  });

  it('shows the Feedback button outside production only', async () => {
    const { at, fixture, store } = await render([Role.ROLE_GUARDIAN]);
    expect(at('shell.feedback.open')!.textContent!.trim()).toBe('Feedback');
    store.me.set({ ...mirjam, env: 'production' });
    await fixture.whenStable();
    expect(at('shell.feedback.open')).toBeNull();
  });

  it('leaves the page usable until the sheet of the feedback is there', async () => {
    const { at, fixture } = await render([Role.ROLE_GUARDIAN]);
    at('shell.feedback.open')!.click();
    fixture.detectChanges();
    expect(at('shell.app')!.hasAttribute('inert')).toBe(false);
    expect(at('shell.feedback.open')!.textContent!.trim()).toBe('Feedback lädt …');
  });

  it('lets a person with several roles switch the view', async () => {
    const { at, fixture, store, i18n } = await render([Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN]);
    expect(at('shell.account.view')!.textContent).toBe('Ansicht');
    const teacher = at(`shell.account.role-${Role.ROLE_TEACHER}`)!;
    const admin = at(`shell.account.role-${Role.ROLE_SCHOOL_ADMIN}`)!;
    expect(teacher.getAttribute('aria-current')).toBe('true');
    // The header names the view under the school's name.
    expect(at('shell.brand.view')!.textContent!.trim()).toBe('Ansicht: Lehrperson');
    expect(admin.getAttribute('aria-current')).toBeNull();
    expect(admin.textContent!.trim()).toBe('Schulleitung');

    admin.click();
    await fixture.whenStable();
    expect(store.view()).toBe(Role.ROLE_SCHOOL_ADMIN);
    expect(at('shell.brand.view')!.textContent!.trim()).toBe('Ansicht: Schulleitung');
    expect(at('shell.account.role')!.textContent).toBe('Schulleitung');
    expect(at(`shell.account.role-${Role.ROLE_SCHOOL_ADMIN}`)!.getAttribute('aria-current')).toBe('true');
    // The school admin's view has the settings: "Einstellungen" on wide screens, "Schule" on phones.
    expect(at('shell.nav.settings')!.getAttribute('href')).toBe('/settings');
    expect(at('shell.nav.settings')!.textContent!.trim()).toBe('EinstellungenSchule');

    await i18n.use('it-CH');
    await fixture.whenStable();
    expect(at('shell.account.role')!.textContent).toBe('Direzione');
    expect(at('shell.account.signout')!.textContent!.trim()).toBe('Esci');
  });

  it('opens the page of the new view when the same address holds another one, and keeps the page a person is typing on', async () => {
    const { at, fixture, store } = await render([Role.ROLE_TEACHER, Role.ROLE_GUARDIAN]);
    const router = TestBed.inject(Router);
    @Component({ template: 'teacher' })
    class Teacher {}
    @Component({ template: 'guardian' })
    class Guardian {}
    const lunch = (role: Role) => [() => store.view() === role];
    router.resetConfig([
      { path: 'meals', canMatch: lunch(Role.ROLE_TEACHER), component: Teacher },
      { path: 'meals', canMatch: lunch(Role.ROLE_GUARDIAN), component: Guardian },
      { path: 'coachees', canMatch: lunch(Role.ROLE_TEACHER), component: Teacher },
      { path: 'start', component: Guardian },
      { path: '**', redirectTo: 'start' },
    ]);
    const page = () => router.routerState.snapshot.root.firstChild?.component;
    const press = async (role: Role) => {
      at(`shell.account.role-${role}`)!.click();
      for (let i = 0; i < 20; i++) await Promise.resolve();
      await fixture.whenStable();
    };

    await router.navigateByUrl('/meals');
    expect(page()).toBe(Teacher);
    await press(Role.ROLE_GUARDIAN);
    expect(page()).toBe(Guardian);
    expect(router.url).toBe('/meals');
    // An address the new view does not have ends at the start page.
    await press(Role.ROLE_TEACHER);
    await router.navigateByUrl('/coachees');
    await press(Role.ROLE_GUARDIAN);
    expect(router.url).toBe('/start');
    // Typed text that is not saved is asked for first: "stay" keeps the view too.
    TestBed.inject(Unsaved).watch(() => false);
    await press(Role.ROLE_TEACHER);
    expect(store.view()).toBe(Role.ROLE_GUARDIAN);
  });

  it('signs out and opens the login page, also when the server does not answer', async () => {
    const { at, fixture } = await render([Role.ROLE_GUARDIAN]);
    const auth = TestBed.inject(AuthService);
    auth.person.set({ name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH' });
    // The Vitest server has no /auth/logout: the request fails, and the page forgets the person anyway.
    at('shell.account.signout')!.click();
    await expect.poll(() => TestBed.inject(Router).url).toBe('/login');
    expect(auth.person()).toBeNull();
    await fixture.whenStable();
  });

  it.each([
    ['ends the pushes to this device with the sign-out', 'mirjam', true, true],
    ['ends them without a network too', 'mirjam', false, true],
    ['leaves those of whoever has signed in beside this tab alone', 'sandra', true, false],
    ['leaves them alone without a network too', 'sandra', false, false],
  ])('%s', async (_, account, online, ends) => {
    const { at } = await render([Role.ROLE_GUARDIAN]);
    TestBed.inject(PageOwner).claim('mirjam');
    const unsubscribe = vi.spyOn(TestBed.inject(PushBrowser), 'unsubscribe').mockResolvedValue();
    const sent = vi.spyOn(TestBed.inject(AuthService), 'signOut');
    if (online) sent.mockResolvedValue(false);
    else sent.mockRejectedValue(new TypeError('Failed to fetch'));
    rememberPush('https://push.example/a', account);
    at('shell.account.signout')!.click();
    await expect.poll(() => TestBed.inject(Router).url).toBe('/login');
    expect(sent).toHaveBeenCalledOnce();
    expect(unsubscribe).toHaveBeenCalledTimes(ends ? 1 : 0);
    expect(knownPush().account).toBe(ends ? '' : account);
    rememberPush('', '');
  });

  it('shows nothing of hers once her session has ended, also when the sign-in page cannot be loaded', async () => {
    const { at, el, fixture } = await render([Role.ROLE_GUARDIAN]);
    const router = TestBed.inject(Router);
    router.resetConfig([{ path: 'login', loadComponent: () => Promise.reject(new Error('gone')) }]);
    vi.spyOn(TestBed.inject(AuthService), 'signOut').mockResolvedValue(false);
    vi.spyOn(router, 'navigateByUrl').mockImplementation(async () => {
      TestBed.inject(NavigationNote).note.set({ why: 'offline', to: '/login' });
      return false;
    });
    expect(el.textContent).toContain('Mirjam');
    at('shell.account.signout')!.click();
    await vi.waitUntil(() => TestBed.inject(NavigationNote).note() !== null);
    await fixture.whenStable();
    expect(at('shell.app')).toBeNull();
    expect(el.textContent).not.toContain('Mirjam');
    expect(at('shell.signedOut')!.textContent).toContain('Du bist abgemeldet');
    expect(at('shell.notOpened.why')!.textContent).toContain('Diese Seite braucht eine Verbindung.');
    expect(at('shell.signedOut.login')).not.toBeNull();
  });

  it('takes nobody back who has gone on while the page of another view was loading', async () => {
    const { at, store } = await render([Role.ROLE_GUARDIAN, Role.ROLE_TEACHER]);
    const before = store.view();
    const target = before === Role.ROLE_TEACHER ? Role.ROLE_GUARDIAN : Role.ROLE_TEACHER;
    let there: () => void = () => undefined;
    vi.spyOn(TestBed.inject(OfflineReady), 'loadPage').mockReturnValue(new Promise((resolve) => (there = resolve)));
    at(`shell.account.role-${target}`)!.click();
    await TestBed.inject(Router).navigateByUrl('/overview');
    there();
    for (let i = 0; i < 20; i++) await Promise.resolve();
    expect([store.view(), TestBed.inject(Router).url]).toEqual([before, '/overview']);
  });

  it('gives up nothing typed for another view whose page does not come', async () => {
    const { at, store, fixture } = await render([Role.ROLE_GUARDIAN, Role.ROLE_TEACHER]);
    const before = store.view();
    const ready = vi.spyOn(TestBed.inject(OfflineReady), 'loadPage');
    let asked = 0;
    TestBed.inject(Unsaved).watch(() => ++asked > 0);
    const target = before === Role.ROLE_TEACHER ? Role.ROLE_GUARDIAN : Role.ROLE_TEACHER;
    const other = () => at(`shell.account.role-${target}`)!;
    const gone = new TypeError('Failed to fetch dynamically imported module: http://localhost/chunk-A.js');
    const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    ready.mockRejectedValueOnce(gone);
    other().click();
    await vi.waitUntil(() => TestBed.inject(NavigationNote).note() !== null);
    expect([asked, store.view(), TestBed.inject(NavigationNote).note()?.why]).toEqual([0, before, 'offline']);
    online.mockRestore();
    ready.mockResolvedValueOnce(undefined);
    other().click();
    await vi.waitUntil(() => store.view() !== before);
    await fixture.whenStable();
    expect(asked).toBe(1);
  });

  it('brings the sheet for the second factor with its texts, and keeps the page usable until it is there', async () => {
    const { at, fixture, i18n } = await render([Role.ROLE_SCHOOL_ADMIN]);
    const inert = () => at('shell.app')!.hasAttribute('inert');
    const register = i18n.register.bind(i18n);
    let come: () => void = () => undefined;
    const texts = new Promise<void>((resolve) => (come = resolve));
    vi.spyOn(i18n, 'register').mockImplementation((...part) => texts.then(() => register(...part)));
    const action = TestBed.inject(StepUp).run(
      () => Promise.reject(new AuthError('STEP_UP_REQUIRED', 'asked again')),
      'stepUp.action.roles',
    );
    const ended = action.catch((error: Error) => error.name);
    await vi.waitUntil(() => TestBed.inject(StepUp).prompt() !== null);
    // The sheet itself is there by then: without its texts it does not stand there, and the page is in reach.
    await import('./step-up.sheet');
    await fixture.whenStable();
    expect([at('shell.stepUp'), inert()]).toEqual([null, false]);
    come();
    await vi.waitUntil(() => at('shell.stepUp.title') !== null);
    expect(at('shell.stepUp.title')!.textContent).toBe('Bestätige, dass du es bist');
    expect(at('shell.stepUp.action')!.textContent).toContain('Rollen ändern');
    expect(inert()).toBe(true);
    at('shell.stepUp.cancel')!.click();
    expect(await ended).toBe('StepUpCancelled');
    await fixture.whenStable();
    expect([at('shell.stepUp'), inert()]).toEqual([null, false]);
  });

  it.each([
    [
      'is gone after a roll-out',
      'main-2.js',
      'Es gibt eine neue Version. Lade neu und versuch es dann noch einmal.',
      true,
    ],
    ['does not come', 'main-1.js', 'Das hat nicht geklappt. Versuch es noch einmal.', false],
    [
      'does not come, and the server is away',
      null,
      'Keine Verbindung. Versuch es noch einmal, sobald sie wieder da ist.',
      false,
    ],
  ])('ends the action with a message when the sheet for the second factor %s', async (_, served, text, reload) => {
    const { at, fixture, i18n } = await render([Role.ROLE_SCHOOL_ADMIN]);
    const module = document.createElement('script');
    module.type = 'module';
    module.setAttribute('src', 'main-1.js');
    const found = document.querySelector.bind(document);
    vi.spyOn(document, 'querySelector').mockImplementation((selector: string) =>
      selector.startsWith('script') ? module : found(selector),
    );
    vi.spyOn(TestBed.inject(PageOwner), 'fetch').mockImplementation(async () => {
      if (served === null) throw new TypeError('Failed to fetch');
      return new Response(`<script src="${served}" type="module"></script>`);
    });
    const register = vi
      .spyOn(i18n, 'register')
      .mockRejectedValueOnce(new TypeError('Failed to fetch dynamically imported module: http://localhost/chunk-A.js'));
    const change = () =>
      TestBed.inject(StepUp)
        .run(() => Promise.reject(new AuthError('STEP_UP_REQUIRED', 'asked again')), 'stepUp.action.roles')
        .catch((error: Error) => error.name);
    expect(await change()).toBe('StepUpCancelled');
    await vi.waitUntil(() => at('shell.notOpened.why')?.textContent === text);
    await fixture.whenStable();
    expect([at('shell.stepUp'), at('shell.app')!.hasAttribute('inert')]).toEqual([null, false]);
    expect(at('shell.notOpened.again')?.textContent?.trim()).toBe(reload ? 'Neu laden' : undefined);

    // The next try finds it, and nothing is said any more.
    register.mockRestore();
    const next = change();
    await vi.waitUntil(() => at('shell.stepUp') !== null);
    expect(at('shell.notOpened')).toBeNull();
    at('shell.stepUp.cancel')!.click();
    expect(await next).toBe('StepUpCancelled');
  });

  it('asks before a sign-out loses entries that nobody else has, and wipes them before the request', async () => {
    const { at, fixture } = await render([Role.ROLE_BUS_DRIVER]);
    const session = TestBed.inject(SessionEnd);
    const ends: string[] = [];
    session.keep({ waiting: () => (ends.length ? 0 : 3), end: async (reason) => void ends.push(reason) }, LossSheet);
    let endedBefore = 0;
    // No network: what is hers goes all the same.
    const sent = vi.spyOn(TestBed.inject(AuthService), 'signOut').mockImplementation(async () => {
      endedBefore = ends.length;
      throw new TypeError('Failed to fetch');
    });
    at('shell.account.signout')!.click();
    await fixture.whenStable();
    expect(session.question()).toMatchObject({ entries: 3, whose: '' });
    session.question()!.answer(false);
    await fixture.whenStable();
    expect(sent).not.toHaveBeenCalled();
    expect(ends).toEqual([]);

    at('shell.account.signout')!.click();
    await fixture.whenStable();
    session.question()!.answer(true);
    await vi.waitFor(() => expect(sent).toHaveBeenCalledOnce());
    expect(endedBefore).toBe(1);
    expect(ends).toEqual(['left']);
  });
});
