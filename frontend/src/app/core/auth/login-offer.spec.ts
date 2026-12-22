import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { authDictionary } from './auth.i18n';
import { Person } from './auth.service';
import { LoginPage } from './login.page';
import { Passkeys, UseAnswer } from './passkeys';

/** The browser's waiting offer of passkeys on the login page (UJ-11.S18): there is always one the server still knows. */
describe('the offer of passkeys on the login page', () => {
  interface Prompt {
    conditional: boolean;
    signal: AbortSignal | undefined;
    answer: (a: UseAnswer) => void;
  }

  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  /** Lets everything that is due now run: promises only, the clock stands still. */
  const settle = () => vi.advanceTimersByTimeAsync(0);

  async function render() {
    const prompts: Prompt[] = [];
    const passkeys = {
      supported: true,
      conditional: async () => true,
      signIn: (conditional = false, signal?: AbortSignal) =>
        new Promise<UseAnswer>((answer) => {
          prompts.push({ conditional, signal, answer });
          signal?.addEventListener('abort', () => answer({ ok: false, problem: 'cancelled' }));
        }),
    };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: Passkeys, useValue: passkeys }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('auth', authDictionary);
    const fixture = TestBed.createComponent(LoginPage);
    fixture.autoDetectChanges();
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const wrong = () => el.querySelector('[data-e2e="auth.login.passkey.wrong"]')?.textContent?.trim();
    return { fixture, el, prompts, wrong };
  }

  it('begins a new one before the five minutes of the server are over', async () => {
    const { fixture, prompts } = await render();
    expect(prompts).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(4 * 60 * 1000 - 1);
    expect(prompts).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(prompts).toHaveLength(2);
    expect(prompts[0]!.signal!.aborted).toBe(true);
    expect(prompts[1]!.signal!.aborted).toBe(false);
    // The page is left: the last one ends, and none follows.
    fixture.destroy();
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    expect(prompts).toHaveLength(2);
    expect(prompts[1]!.signal!.aborted).toBe(true);
  });

  it('begins a new one after a refusal, and says neutrally that one ran out', async () => {
    const { prompts, wrong } = await render();
    prompts[0]!.answer({ ok: false, problem: 'refused' });
    await settle();
    expect(wrong()).toContain('Dieser Passkey gilt hier nicht');
    expect(prompts).toHaveLength(2);
    prompts[1]!.answer({ ok: false, problem: 'expired' });
    await settle();
    expect(wrong()).toContain('Die Anfrage ist abgelaufen. Versuche es nochmals.');
    expect(prompts).toHaveLength(3);
  });

  it('gives up when the browser closes every offer by itself', async () => {
    const { prompts } = await render();
    for (let i = 0; i < prompts.length; i++) {
      prompts[i]!.answer({ ok: false, problem: 'cancelled' });
      await settle();
    }
    expect(prompts).toHaveLength(4);
  });

  it('ends for the button, and comes back when that prompt was closed', async () => {
    const { el, prompts } = await render();
    const button = el.querySelector<HTMLButtonElement>('[data-e2e="auth.login.passkey"]')!;
    button.click();
    await settle();
    expect(prompts.map((p) => p.conditional)).toEqual([true, false]);
    expect(prompts[0]!.signal!.aborted).toBe(true);
    prompts[1]!.answer({ ok: false, problem: 'cancelled' });
    await settle();
    expect(prompts.map((p) => p.conditional)).toEqual([true, false, true]);
    // Signed in: the page goes on, and no offer follows.
    const router = TestBed.inject(Router);
    const go = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    const person: Person = { name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH', state: 'FULL' };
    prompts[2]!.answer({ ok: true, person });
    await settle();
    expect(go).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    expect(prompts).toHaveLength(3);
  });
});
