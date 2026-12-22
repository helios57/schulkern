import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, provideNgGoRpc } from 'nggorpc';
import { ApiAccess, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { SessionStore } from '../rpc/session.store';
import { ApiAccessCard } from './api-access-card';
import { LevelsCard } from './levels-card';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';
import { TimeWindowsPage } from './time-windows.page';

// Issue 359, UJ-17.E100: a refused save never costs what was typed, and never says something that is not true.
describe('a save of the settings that is refused', () => {
  const school = SchoolSettings.fromPartial({
    version: 4n,
    levels: [{ id: 'a', name: 'Primarschule', gradeFrom: 3, gradeTo: 8 }],
    timeGrids: [{ id: 'g', name: 'Standardraster', isDefault: true }],
  });
  const stale = () => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));

  async function render<T>(page: Type<T>, api: Record<string, unknown>) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        { provide: SettingsApi, useValue: { settings: signal(school), load: () => Promise.resolve(), ...api } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    await i18n.register('people', peopleDictionary);
    const fixture = TestBed.createComponent(page);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    return {
      at,
      text: (id: string) => at(id)?.textContent?.trim() ?? '',
      click: async (id: string) => {
        at(id)!.click();
        await fixture.whenStable();
      },
      type: async (id: string, text: string) => {
        const input = at(id) as HTMLInputElement;
        input.value = text;
        input.dispatchEvent(new Event('input'));
        await fixture.whenStable();
      },
      typed: (id: string) => (at(id) as HTMLInputElement | null)?.value,
    };
  }

  it('keeps the typed level until the new state is loaded, also when loading it fails', async () => {
    let online = false;
    const page = await render(LevelsCard, {
      save: stale,
      load: () => (online ? Promise.resolve() : Promise.reject(new Error('offline'))),
    });
    await page.click('settings.levels.edit');
    await page.type('settings.level.name', 'Unterstufe');
    await page.click('settings.levels.save');
    expect(page.text('settings.levels.failed')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('settings.level.name')).toBe('Unterstufe');

    await page.click('settings.levels.failed.reload');
    expect(page.text('settings.levels.failed')).toContain('Der neue Stand konnte nicht geladen werden.');
    expect(page.typed('settings.level.name')).toBe('Unterstufe');

    online = true;
    await page.click('settings.levels.failed.reload');
    expect(page.at('settings.levels.failed')).toBeNull();
    expect(page.typed('settings.level.name')).toBe('Primarschule');
  });

  it('says at the button of a new grid what went wrong, and keeps its form', async () => {
    const page = await render(TimeWindowsPage, {
      saveTimeGrid: () => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone')),
    });
    await page.click('tw.grid.add');
    await page.type('tw.grid.name', 'Oberstufe Lernwil');
    await page.click('tw.grid.save');
    expect(page.text('tw.grid.failed')).toBe(
      'Nicht gespeichert: Der Server hat nicht geantwortet. Bitte nochmals speichern.',
    );
    expect(page.at('tw.grid.error.scope')).toBeNull();
    expect(page.typed('tw.grid.name')).toBe('Oberstufe Lernwil');
  });

  it('sends the API access with the state of the first choice, also after a refusal and a live change', async () => {
    const settings = signal(SchoolSettings.fromPartial({ ...school, apiAccess: ApiAccess.API_ACCESS_OFF }));
    const versions: (bigint | undefined)[] = [];
    const page = await render(ApiAccessCard, {
      settings,
      save: (_: unknown, opened: SchoolSettings | null) => {
        versions.push(opened?.version);
        // Another admin was faster; her change is on the page now.
        settings.set(SchoolSettings.fromPartial({ ...school, version: 5n, apiAccess: ApiAccess.API_ACCESS_ALL }));
        return stale();
      },
    });
    await page.click('settings.api.staff');
    await page.click('settings.api.save');
    await page.click('settings.api.staff');
    await page.click('settings.api.save');
    expect(versions).toEqual([4n, 4n]);
    await page.click('settings.api.error.reload');
    await page.click('settings.api.staff');
    await page.click('settings.api.save');
    expect(versions[2]).toBe(5n);
  });

  it('keeps the typed windows of a refused save, and discards them to the new state', async () => {
    const window = { id: 'w', weekday: 1, position: 1, startsAt: '08:00', gridId: 'g', kind: 1 };
    const settings = signal(SchoolSettings.fromPartial({ ...school, timeWindows: [{ ...window, endsAt: '09:00' }] }));
    const page = await render(TimeWindowsPage, {
      settings,
      saveTimeWindows: () => {
        settings.set(
          SchoolSettings.fromPartial({ ...school, version: 5n, timeWindows: [{ ...window, endsAt: '09:30' }] }),
        );
        return stale();
      },
    });
    await page.type('tw.row.end', '09:15');
    await page.click('tw.save');
    expect(page.text('tw.error')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('tw.row.end')).toBe('09:15');
    await page.click('tw.discard');
    expect(page.typed('tw.row.end')).toBe('09:30');
    expect(page.at('tw.error')).toBeNull();
  });
});
