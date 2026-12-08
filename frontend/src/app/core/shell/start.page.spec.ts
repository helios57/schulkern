import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { AuthService } from '../auth/auth.service';
import { I18n } from '../i18n/i18n';
import { School } from '../school';
import { shellDictionary } from './shell.i18n';
import { StartPage } from './start.page';

describe('StartPage', () => {
  it('greets the signed-in person in the current language and offers the way out', async () => {
    TestBed.configureTestingModule({ providers: [provideRouter([{ path: 'login', children: [] }])] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    TestBed.inject(School).name.set('Spiel-Schule');
    const auth = TestBed.inject(AuthService);
    auth.person.set({ name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH' });

    const fixture = TestBed.createComponent(StartPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const text = (id: string) => el.querySelector(`[data-e2e="${id}"]`)!.textContent!.trim();

    expect(text('shell.start.title')).toBe('Hallo Mirjam Keller');
    expect(text('shell.start.lead')).toBe('Du bist bei Spiel-Schule angemeldet.');
    expect(text('shell.start.email')).toBe('mirjam@example.ch');
    expect(text('shell.start.signout')).toBe('Abmelden');

    await i18n.use('fr-CH');
    await fixture.whenStable();
    expect(text('shell.start.title')).toBe('Bonjour Mirjam Keller');
    expect(text('shell.start.signout')).toBe('Se déconnecter');

    // The Vitest server has no /auth/logout: the request fails, and the page forgets the person anyway.
    el.querySelector<HTMLButtonElement>('[data-e2e="shell.start.signout"]')!.click();
    await expect.poll(() => auth.person()).toBeNull();
  });
});
