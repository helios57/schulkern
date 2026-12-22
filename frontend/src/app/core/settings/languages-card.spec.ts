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
    const sent: bigint[] = [];
    const api = {
      settings,
      save: (request: { expectedVersion: bigint }) => {
        sent.push(request.expectedVersion);
        return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
      load: () => {
        settings.set(languages(2n, 'de-CH', 'fr-CH', 'it-CH'));
        return Promise.resolve();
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
    // Saved again it goes out with the version of the opening, so the server refuses it again.
    await click('save');
    expect(sent).toEqual([1n, 1n]);
    expect(ticked()).toEqual([false, true]);
    await click('loadNew');
    expect(find('stale')).toBeNull();
    expect(ticked()).toEqual([true, false]);
  });

  it('is no collision when another card of the settings was saved meanwhile', async () => {
    const all = { offered: ['de-CH', 'fr-CH', 'it-CH', 'en'], defaultLanguage: 'de-CH' };
    const settings = signal<unknown>({ version: 1n, languages: all });
    const sent: bigint[] = [];
    const api = {
      settings,
      save: (request: { expectedVersion: bigint }) => {
        sent.push(request.expectedVersion);
        return request.expectedVersion === 2n
          ? Promise.resolve({ savedAt: new Date('2027-01-11T07:00:00Z') })
          : Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      },
      load: () => {
        settings.set({ version: 2n, languages: { ...all } });
        return Promise.resolve();
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: SettingsApi, useValue: api }] });
    const fixture = TestBed.createComponent(LanguagesCard);
    const host = fixture.nativeElement as HTMLElement;
    const find = (id: string) => host.querySelector<HTMLElement>(`[data-e2e="settings.languages.${id}"]`);
    await fixture.whenStable();
    for (const id of ['edit', 'check.it-CH', 'save']) {
      find(id)!.click();
      await fixture.whenStable();
      fixture.detectChanges();
    }
    expect(sent).toEqual([1n, 2n]);
    expect(find('stale')).toBeNull();
    expect(find('saved')!.textContent).toContain('settings.saved');
    expect(find('edit')).not.toBeNull();
  });
});
