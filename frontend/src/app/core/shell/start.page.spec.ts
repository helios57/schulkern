import { TestBed } from '@angular/core/testing';
import { I18n } from '../i18n/i18n';
import { shellDictionary } from './shell.i18n';
import { StartPage } from './start.page';

// The test page is served by the Vitest server, which has no /readyz: the real request fails, so
// this covers the "not ready" state. The ready state is covered against the real server by the
// Playwright smoke test (e2e/smoke).
describe('StartPage', () => {
  it('shows that the installation is not ready, with the way forward', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);

    const fixture = TestBed.createComponent(StartPage);
    const el: HTMLElement = fixture.nativeElement;
    const status = () => el.querySelector<HTMLElement>('[data-e2e="shell.start.status"]')!;

    await expect.poll(() => (fixture.detectChanges(), status().dataset['state'])).toBe('unavailable');
    expect(status().textContent!.trim()).toBe('Nicht bereit');
    expect(status().className).toBe('sk-chip sk-chip--warn');
    expect(el.querySelector('[data-e2e="shell.start.hint"]')!.textContent).toContain('später erneut prüfen');
    expect(el.querySelector('h1')!.textContent).toBe('Schulkern');
    expect(el.querySelector('button')!.textContent!.trim()).toBe('Erneut prüfen');

    await i18n.use('fr-CH');
    await fixture.whenStable();
    expect(status().textContent!.trim()).toBe('Pas prêt');
  });
});
