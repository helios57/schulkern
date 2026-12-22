import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { LanguagesCard } from './languages-card';
import { SettingsApi } from './settings.api';

/** Two admins: a refused save keeps what was ticked, and only *Neuen Stand laden* drops it. */
describe('LanguagesCard', () => {
  it('keeps the choice of a stale save until the new state is asked for', async () => {
    const languages = (version: bigint, ...offered: string[]) => ({
      version,
      languages: { offered, defaultLanguage: 'de-CH' },
    });
    const settings = signal<unknown>(languages(1n, 'de-CH', 'fr-CH', 'it-CH', 'en'));
    const sent: unknown[] = [];
    const api = {
      settings,
      save: (_request: unknown, opened: unknown) => {
        sent.push((opened as { version: bigint }).version);
        // The API reads the settings again before it says that the save is stale.
        settings.set(languages(2n, 'de-CH', 'fr-CH', 'it-CH'));
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: SettingsApi, useValue: api }] });
    const fixture = TestBed.createComponent(LanguagesCard);
    const host = fixture.nativeElement as HTMLElement;
    const find = (id: string) => host.querySelector<HTMLElement>(`[data-e2e="settings.languages.${id}"]`);
    const ticked = () => ['it-CH', 'en'].map((l) => (find(`check.${l}`) as HTMLInputElement).checked);
    const click = async (id: string) => {
      find(id)!.click();
      await fixture.whenStable();
      fixture.detectChanges();
    };
    await fixture.whenStable();
    await click('edit');
    await click('check.it-CH');
    await click('save');
    expect(find('stale')).not.toBeNull();
    expect(ticked()).toEqual([false, true]);
    // Saved again it is compared with the state of the opening, so it is refused again.
    await click('save');
    expect(sent).toEqual([1n, 1n]);
    expect(ticked()).toEqual([false, true]);
    await click('loadNew');
    expect(find('stale')).toBeNull();
    expect(ticked()).toEqual([true, false]);
  });
});
