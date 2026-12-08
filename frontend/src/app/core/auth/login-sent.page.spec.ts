import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { authDictionary } from './auth.i18n';
import { AuthService, LinkAnswer } from './auth.service';
import { LoginSentPage, resendStatus } from './login-sent.page';

const answer = (part: Partial<LinkAnswer>): LinkAnswer => ({
  sent: true,
  at: '2027-01-11T14:03:00+01:00',
  remaining: 2,
  nextAt: null,
  ...part,
});

describe('resendStatus', () => {
  it('names the time a link was sent and how many remain', () => {
    expect(resendStatus(answer({ remaining: 1 }))).toEqual({ key: 'auth.sent.status.one', params: { time: '14:03' } });
    expect(resendStatus(answer({ remaining: 2 }))).toEqual({
      key: 'auth.sent.status.other',
      params: { time: '14:03', count: 2 },
    });
  });

  it('names from when there are more links once the hour is used up', () => {
    expect(
      resendStatus(answer({ at: '2027-01-11T14:05:00+01:00', remaining: 0, nextAt: '2027-01-11T15:02:00+01:00' })),
    ).toEqual({
      key: 'auth.sent.status.last',
      params: { time: '14:05', next: '15:02' },
    });
    expect(resendStatus(answer({ sent: false, remaining: 0, nextAt: '2027-01-11T15:02:00+01:00' }))).toEqual({
      key: 'auth.sent.status.limited',
      params: { next: '15:02' },
    });
  });
});

describe('LoginSentPage', () => {
  async function render(pending: { email: string; answer: LinkAnswer } | null) {
    TestBed.configureTestingModule({ providers: [provideRouter([{ path: 'login', children: [] }])] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('auth', authDictionary);
    TestBed.inject(AuthService).pending.set(pending);
    const fixture = TestBed.createComponent(LoginSentPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const text = (id: string) => el.querySelector(`[data-e2e="${id}"]`)!.textContent!.replace(/\s+/g, ' ').trim();
    return { fixture, el, i18n, text };
  }

  it('names the address, the ten minutes and the single use, the same for every address', async () => {
    const { fixture, el, i18n, text } = await render({ email: 'mirjam@example.ch', answer: answer({}) });
    expect(text('auth.sent.title')).toBe('Schau in dein Postfach');
    expect(text('auth.sent.lead')).toBe('Wenn es zu mirjam@example.ch ein Konto gibt, ist ein Anmeldelink unterwegs.');
    expect(el.querySelector('strong')!.textContent).toBe('mirjam@example.ch');
    expect(text('auth.sent.valid')).toBe('Der Link ist 10 Minuten gültig und funktioniert einmal.');
    expect(text('auth.sent.device')).toBe('Angemeldet wird das Gerät, auf dem du den Link öffnest.');
    expect(text('auth.sent.status')).toBe('');
    expect(el.querySelector('[data-e2e="auth.sent.other"]')!.getAttribute('href')).toBe('/login');

    await i18n.use('fr-CH');
    await fixture.whenStable();
    expect(text('auth.sent.lead')).toBe(
      'Si un compte existe pour mirjam@example.ch, un lien de connexion est en route.',
    );
  });

  it('says from when links are available again when the request itself was over the limit', async () => {
    const { text } = await render({
      email: 'mirjam@example.ch',
      answer: answer({ sent: false, remaining: 0, nextAt: '2027-01-11T09:00:00+01:00' }),
    });
    expect(text('auth.sent.status')).toBe('Weitere Links gibt es wieder ab 09:00.');
  });

  it('says so when sending again does not reach the server', async () => {
    const { el, text } = await render({ email: 'mirjam@example.ch', answer: answer({}) });
    // The Vitest server has no /auth/magic-link.
    el.querySelector<HTMLButtonElement>('[data-e2e="auth.sent.resend"]')!.click();
    await expect.poll(() => text('auth.sent.status')).toBe('Das hat nicht geklappt. Bitte versuche es noch einmal.');
  });

  it('goes back to the form when it is opened without a request', async () => {
    await render(null);
    await expect.poll(() => TestBed.inject(Router).url).toBe('/login');
  });
});
