import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { familyDictionary } from '../family/family.i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { shellDictionary } from './shell.i18n';
import { StartPage } from './start.page';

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
  yearReports: false,
  weekPlans: false,
  chores: false,
  studyTimeName: '',
  roleNames: [],
};

describe('StartPage', () => {
  it('greets the person of WhoAmI with the server day, in the current language', async () => {
    // The real client, never connected: the page reads only the store.
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    await i18n.register('family', familyDictionary);
    TestBed.inject(School).name.set('Spiel-Schule');
    TestBed.inject(SessionStore).me.set(mirjam);

    const fixture = TestBed.createComponent(StartPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const text = (id: string) => el.querySelector(`[data-e2e="${id}"]`)!.textContent!.trim();

    expect(text('shell.start.today')).toBe('Montag, 11. Januar 2027');
    expect(text('shell.start.title')).toBe('Hallo Mirjam Keller');
    expect(text('shell.start.lead')).toBe('Du bist bei Spiel-Schule angemeldet.');
    expect(text('shell.start.email')).toBe('mirjam@example.ch');

    await i18n.use('fr-CH');
    await fixture.whenStable();
    expect(text('shell.start.title')).toBe('Bonjour Mirjam Keller');
    expect(text('shell.start.today')).toContain('janvier 2027');
  });

  it('shows the children of a teacher who is a guardian too only in her view as a guardian', async () => {
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
    const store = TestBed.inject(SessionStore);
    store.me.set({ ...mirjam, roles: [Role.ROLE_GUARDIAN, Role.ROLE_TEACHER] });
    const fixture = TestBed.createComponent(StartPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    expect(el.querySelector('[data-e2e="shell.start.card"]')).not.toBeNull();
    expect(el.querySelector('sk-my-children')).toBeNull();
    store.choose(Role.ROLE_GUARDIAN);
    await fixture.whenStable();
    expect(el.querySelector('sk-my-children')).not.toBeNull();
    sessionStorage.removeItem('schulkern.view');
  });

  it('has the place of her open fields for whoever writes in year reports, also care staff', async () => {
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
    const store = TestBed.inject(SessionStore);
    const fixture = TestBed.createComponent(StartPage);
    const place = async (yearReports: boolean) => {
      store.me.set({ ...mirjam, roles: [Role.ROLE_CARE_STAFF], yearReports });
      await fixture.whenStable();
      return (fixture.nativeElement as HTMLElement).querySelector('sk-report-slot') !== null;
    };
    expect(await place(true)).toBe(true);
    expect(await place(false)).toBe(false);
  });

  it('leads a student to her health data while the feature is on, and nobody else', async () => {
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
    const store = TestBed.inject(SessionStore);
    const fixture = TestBed.createComponent(StartPage);
    const link = async (role: Role, features: string[]) => {
      store.me.set({ ...mirjam, roles: [role], features });
      await fixture.whenStable();
      return (fixture.nativeElement as HTMLElement).querySelector('[data-e2e="shell.start.health"]') !== null;
    };
    expect(await link(Role.ROLE_STUDENT_OS, ['health'])).toBe(true);
    expect(await link(Role.ROLE_STUDENT_OS, [])).toBe(false);
    expect(await link(Role.ROLE_GUARDIAN, ['health'])).toBe(false);
    expect(await link(Role.ROLE_TEACHER, ['health'])).toBe(false);
  });
});
