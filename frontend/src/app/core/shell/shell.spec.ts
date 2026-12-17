import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { AuthService } from '../auth/auth.service';
import { I18n } from '../i18n/i18n';
import { NotificationStore } from '../notifications/notifications.store';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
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
  gradeLabels: [],
};

describe('Shell', () => {
  async function render(roles: Role[]) {
    TestBed.configureTestingModule({
      providers: [provideRouter([{ path: 'login', children: [] }]), provideNgGoRpc(), SessionStore, NotificationStore],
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

  it('gives the office the core navigation without Start', async () => {
    const entries = (el: HTMLElement) =>
      [...el.querySelectorAll<HTMLElement>('nav a')].map((a) => a.getAttribute('data-e2e'));
    const admin = await render([Role.ROLE_SCHOOL_ADMIN]);
    expect(entries(admin.el)).toEqual(['shell.nav.overview', 'shell.nav.people', 'shell.nav.settings']);
    TestBed.resetTestingModule();
    const secretary = await render([Role.ROLE_SECRETARY]);
    expect(entries(secretary.el)).toEqual(['shell.nav.overview', 'shell.nav.people']);
    TestBed.resetTestingModule();
    const teacher = await render([Role.ROLE_TEACHER]);
    expect(entries(teacher.el)).toEqual(['shell.nav.start']);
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
      'shell.nav.enrolments',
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

  it('shows the Feedback button outside production only', async () => {
    const { at, fixture, store } = await render([Role.ROLE_GUARDIAN]);
    expect(at('shell.feedback.open')!.textContent!.trim()).toBe('Feedback');
    store.me.set({ ...mirjam, env: 'production' });
    await fixture.whenStable();
    expect(at('shell.feedback.open')).toBeNull();
  });

  it('lets a person with several roles switch the view', async () => {
    const { at, fixture, store, i18n } = await render([Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN]);
    expect(at('shell.account.view')!.textContent).toBe('Ansicht');
    const teacher = at(`shell.account.role-${Role.ROLE_TEACHER}`)!;
    const admin = at(`shell.account.role-${Role.ROLE_SCHOOL_ADMIN}`)!;
    expect(teacher.getAttribute('aria-current')).toBe('true');
    expect(admin.getAttribute('aria-current')).toBeNull();
    expect(admin.textContent!.trim()).toBe('Schulleitung');

    admin.click();
    await fixture.whenStable();
    expect(store.view()).toBe(Role.ROLE_SCHOOL_ADMIN);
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
});
