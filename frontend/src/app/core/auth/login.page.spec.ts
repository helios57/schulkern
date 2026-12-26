import { Location } from '@angular/common';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { PageOwner } from '../page-owner';
import { School } from '../school';
import { Kept, SessionEnd } from '../session-end';
import { LossSheet } from '../shell/loss.sheet';
import { authDictionary } from './auth.i18n';
import { AuthService } from './auth.service';
import { LoginPage } from './login.page';

describe('LoginPage', () => {
  async function render(state?: object, kept?: Kept) {
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    if (kept) TestBed.inject(SessionEnd).keep(kept, LossSheet);
    if (state) TestBed.inject(Location).go('/login', '', state);
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('auth', authDictionary);
    TestBed.inject(School).apply({ name: 'Freie Spiel-Schule', shortName: 'Spiel-Schule', privacyUrl: '' });
    const fixture = TestBed.createComponent(LoginPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const type = async (value: string) => {
      const input = el.querySelector<HTMLInputElement>('[data-e2e="auth.login.email"]')!;
      input.value = value;
      input.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    };
    const submit = async () => {
      el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
      await fixture.whenStable();
    };
    return { fixture, el, i18n, type, submit };
  }

  it('shows the school, the form and its hint in the current language', async () => {
    const { fixture, el, i18n } = await render();
    // The short name heads the page (UJ-17.S19); without a privacy notice there is no Datenschutz link.
    expect(el.querySelector('h1')!.textContent).toBe('Spiel-Schule');
    expect(el.querySelector('[data-e2e="auth.login.privacy"]')).toBeNull();
    expect(el.querySelector('label')!.textContent).toBe('E-Mail');
    expect(el.querySelector('[data-e2e="auth.login.send"]')!.textContent!.trim()).toBe('Anmeldelink senden');
    expect(el.querySelector('[data-e2e="auth.login.hint"]')!.textContent).toBe(
      'Du erhältst einen Link per E-Mail. Er ist 10 Minuten gültig.',
    );
    const input = el.querySelector<HTMLInputElement>('input')!;
    expect(input.type).toBe('email');
    expect(input.getAttribute('autocomplete')).toBe('email webauthn');
    expect(input.placeholder).toBe('name@example.ch');

    await i18n.use('en');
    await fixture.whenStable();
    expect(el.querySelector('[data-e2e="auth.login.send"]')!.textContent!.trim()).toBe('Send sign-in link');
  });

  it('says how many entries wait here, for whoever signs in again', async () => {
    const waits = (el: HTMLElement) => el.querySelector('[data-e2e="auth.login.waiting"]')?.textContent?.trim();
    expect(waits((await render()).el)).toBeUndefined();
    TestBed.resetTestingModule();
    let entries = 2;
    const kept = { waiting: () => entries, end: async () => void (entries = 0) };
    const { el } = await render({ ended: true }, kept);
    expect(waits(el)).toMatch(/^2 Haken warten noch auf dieser Seite\. Melde dich hier mit Passwort oder Passkey an/);
    // They can be given up, after a question that names whose they are.
    TestBed.inject(PageOwner).claim('beat', 'Beat Zimmermann');
    el.querySelector<HTMLElement>('[data-e2e="auth.login.discard"]')!.click();
    const session = TestBed.inject(SessionEnd);
    await vi.waitUntil(() => session.question() !== undefined);
    expect(session.question()).toMatchObject({ entries: 2, whose: 'Beat Zimmermann' });
    session.question()!.answer(false);
    await Promise.resolve();
    expect(entries).toBe(2);
  });

  it('says why she is here when the server ended her session, and nothing otherwise', async () => {
    const ended = (el: HTMLElement) => el.querySelector('[data-e2e="auth.login.ended"]')?.textContent?.trim();
    expect(ended((await render()).el)).toBeUndefined();
    TestBed.resetTestingModule();
    expect(ended((await render({ ended: true })).el)).toBe('Deine Sitzung ist beendet. Melde dich neu an.');
  });

  it('asks for a valid address before it asks the server', async () => {
    const { el, type, submit } = await render();
    const auth = TestBed.inject(AuthService);
    const router = TestBed.inject(Router);
    for (const text of ['', 'mirjam', 'mirjam@', 'mirjam@example', 'mir jam@example.ch']) {
      await type(text);
      await submit();
      const error = el.querySelector('.sk-error')!;
      expect(error.textContent).toBe('Bitte gib eine gültige E-Mail-Adresse ein.');
      expect(el.querySelector('input')!.getAttribute('aria-invalid')).toBe('true');
    }
    expect(auth.pending()).toBeNull();
    expect(router.url).toBe('/');
  });

  it('switches to the address and a password and back (UJ-11.S14)', async () => {
    const { fixture, el } = await render();
    const click = async (id: string) => {
      el.querySelector<HTMLButtonElement>(`[data-e2e="${id}"]`)!.click();
      await fixture.whenStable();
    };
    expect(el.querySelector('[data-e2e="auth.login.password"]')).toBeNull();
    await click('auth.login.usePassword');
    const password = el.querySelector<HTMLInputElement>('[data-e2e="auth.login.password"]')!;
    expect(password.type).toBe('password');
    expect(password.autocomplete).toBe('current-password');
    expect(el.querySelector('[data-e2e="auth.login.signin"]')!.textContent!.trim()).toBe('Anmelden');
    expect(el.querySelector('[data-e2e="auth.login.send"]')).toBeNull();
    expect(el.querySelector('[data-e2e="auth.login.hint"]')).toBeNull();
    await click('auth.login.useLink');
    expect(el.querySelector('[data-e2e="auth.login.password"]')).toBeNull();
    expect(el.querySelector('[data-e2e="auth.login.send"]')!.textContent!.trim()).toBe('Anmeldelink senden');
  });

  it('says so when the server does not answer, and lets the person try again', async () => {
    const { el, type, submit } = await render();
    await type('mirjam@example.ch');
    await submit();
    // The Vitest server has no /auth/magic-link.
    await expect
      .poll(() => el.querySelector('[data-e2e="auth.login.failed"]')?.textContent?.trim())
      .toBe('Das hat nicht geklappt. Bitte versuche es noch einmal.');
    expect(el.querySelector('.sk-error[role="alert"]')).not.toBeNull();
    await expect.poll(() => el.querySelector<HTMLButtonElement>('[data-e2e="auth.login.send"]')!.disabled).toBe(false);
  });

  it('offers the providers the school offers, the school account first (slice 1C.4)', async () => {
    const { fixture, el } = await render();
    expect(el.querySelector('[data-e2e="auth.login.google"]')).toBeNull();
    TestBed.inject(School).providers.set(['MICROSOFT', 'GOOGLE']);
    await fixture.whenStable();
    const links = [
      ...el.querySelectorAll<HTMLAnchorElement>('a[data-e2e^="auth.login.m"], a[data-e2e="auth.login.google"]'),
    ];
    expect(links.map((a) => [a.textContent!.trim(), a.getAttribute('href')])).toEqual([
      ['Mit Schulkonto anmelden (Microsoft)', '/auth/oauth/microsoft/start'],
      ['Mit Google anmelden', '/auth/oauth/google/start'],
    ]);
  });
});
