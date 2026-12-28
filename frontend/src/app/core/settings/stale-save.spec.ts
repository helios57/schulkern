import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, provideNgGoRpc } from 'nggorpc';
import { NEVER, Subject } from 'rxjs';
import { SaveClassRequest, SchoolClass } from '../../../gen/schulkern/core/v1/people';
import { ApiAccess, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { Turns } from '../rpc/turns';
import { ApiAccessCard } from './api-access-card';
import { ClassesCard } from './classes-card';
import { LevelsCard } from './levels-card';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';
import { SettingsPage } from './settings.page';
import { TimeWindowsPage } from './time-windows.page';

// Issue 359, UJ-17.E100: a refused save never costs what was typed, and never says something that is not true.
describe('a save of the settings that is refused', () => {
  const school = SchoolSettings.fromPartial({
    version: 4n,
    levels: [{ id: 'a', name: 'Primarschule', gradeFrom: 3, gradeTo: 8 }],
    timeGrids: [{ id: 'g', name: 'Standardraster', isDefault: true }],
  });
  /** The live event of a change to a class. */
  const people = new Subject<void>();
  const stale = () => Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));

  async function render<T>(page: Type<T>, api: Record<string, unknown>) {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        { provide: SettingsApi, useValue: { settings: signal(school), load: () => Promise.resolve(), ...api } },
        {
          provide: EventStream,
          useValue: { of: (type: string) => (type === PEOPLE_EVENT ? people : NEVER), snapshots: NEVER },
        },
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
      all: (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)],
      settle: async () => {
        for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
      },
      text: (id: string) => at(id)?.textContent?.trim() ?? '',
      click: async (id: string) => {
        // As a real click: the focus goes to the button first.
        at(id)!.focus();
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
    expect(document.activeElement).toBe(page.at('settings.levels.failed.reload'));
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

  it('says of the colours of two subjects which one is not saved, and nothing of a choice the next one replaced', async () => {
    const subjects = ['deu', 'mat'].map((id) => ({ id, name: id, prefix: id.toUpperCase(), colour: 1 }));
    const settings = signal(SchoolSettings.fromPartial({ ...school, subjects }));
    const answers: ((ok: boolean) => void)[] = [];
    const turns = new Turns();
    const setSubjectColour = () =>
      turns.run(
        () =>
          new Promise<void>((resolve, reject) => answers.push((ok) => (ok ? resolve() : reject(new Error('lost'))))),
      );
    const page = await render(SettingsPage, {
      settings,
      setSubjectColour,
      classes: () => Promise.resolve({ classes: [], archived: [] }),
    });
    const choose = (subject: number, colour: string) => {
      const select = page.all('settings.subjects.item.colour')[subject] as HTMLSelectElement;
      select.value = colour;
      select.dispatchEvent(new Event('change'));
    };
    const answer = async (...all: boolean[]) => {
      for (const ok of all) {
        await page.settle();
        answers.shift()!(ok);
      }
      await page.settle();
    };
    for (const colour of ['2', '3', '2']) choose(0, colour);
    await answer(false, true, true);
    expect(page.at('settings.subjects.colour.failed')).toBeNull();
    choose(0, '4');
    choose(1, '4');
    await answer(false, true);
    expect(page.at('settings.subjects.colour.failed')).not.toBeNull();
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

  // Issue 364, UJ-17.E116.
  const listed = (name: string, siteId = 'a') => ({
    classes: [SchoolClass.fromPartial({ id: 'k', name, siteId, classTeacherId: 't' })],
    archived: [],
    teachers: [],
    sites: [
      { id: 'a', name: 'Lernwil' },
      { id: 'b', name: 'Spielhausen' },
    ],
  });

  it('sends the class as its form was opened, again at the second save, until the new state is loaded', async () => {
    let now = listed('OS 7/8');
    const opened: (string | undefined)[] = [];
    const page = await render(ClassesCard, {
      classes: () => Promise.resolve(now),
      saveClass: (request: SaveClassRequest) => {
        opened.push(request.opened?.name);
        return stale();
      },
    });
    await page.click('settings.classes.item.edit');
    await page.type('settings.class.name', 'Oberstufe 1');
    now = listed('Oberstufe Lernwil');
    await page.click('settings.class.save');
    expect(page.text('settings.class.failed')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('settings.class.name')).toBe('Oberstufe 1');
    await page.click('settings.class.save');
    expect(opened).toEqual(['OS 7/8', 'OS 7/8']);

    await page.click('settings.class.failed.reload');
    expect(page.at('settings.class.failed')).toBeNull();
    expect(page.typed('settings.class.name')).toBe('Oberstufe Lernwil');
    expect(document.activeElement).toBe(page.at('settings.class.name'));
    await page.type('settings.class.name', 'Oberstufe 1');
    await page.click('settings.class.save');
    expect(opened[2]).toBe('Oberstufe Lernwil');
  });

  it('opens the sites with the place a class has now, after the card of the classes moved it', async () => {
    let now = listed('OS 7/8');
    const page = await render(SettingsPage, {
      settings: signal(SchoolSettings.fromPartial({ ...school, sites: now.sites })),
      classes: () => Promise.resolve(now),
    });
    now = listed('OS 7/8', 'b');
    people.next();
    await page.settle();
    await page.click('settings.sites.edit');
    expect(page.typed('settings.sites.class.site')).toBe('b');
  });

  it('discards the typed windows to the marks of now when a window came into use meanwhile', async () => {
    const window = { id: 'w', weekday: 1, position: 1, startsAt: '08:00', endsAt: '09:00', gridId: 'g', kind: 1 };
    const settings = signal(SchoolSettings.fromPartial({ ...school, timeWindows: [window] }));
    let refused = false;
    const page = await render(TimeWindowsPage, {
      settings,
      load: () => {
        settings.update((s) =>
          SchoolSettings.fromPartial({ ...s, timeWindows: [{ ...window, inUse: refused, uses: refused ? 2 : 0 }] }),
        );
        return Promise.resolve();
      },
      saveTimeWindows: () => {
        refused = true;
        return Promise.resolve({ warnings: [{}] });
      },
    });
    await page.type('tw.row.end', '09:15');
    await page.click('tw.save');
    expect(page.text('tw.error')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('tw.row.end')).toBe('09:15');
    await page.click('tw.discard');
    expect(page.typed('tw.row.end')).toBe('09:00');
    expect(page.text('tw.row.use')).toBe('2 Angebote');
  });

  it('has the focus in the windows of the day after the new state was loaded', async () => {
    const window = { id: 'w', weekday: 1, position: 1, startsAt: '08:00', endsAt: '09:00', gridId: 'g', kind: 1 };
    const settings = signal(SchoolSettings.fromPartial({ ...school, timeWindows: [window] }));
    const page = await render(TimeWindowsPage, { settings, saveTimeWindows: stale });
    await page.type('tw.row.end', '09:15');
    await page.click('tw.save');
    await page.click('tw.error.reload');
    await page.settle();
    expect(page.typed('tw.row.end')).toBe('09:00');
    expect(document.activeElement).toBe(page.at('tw.row.start'));
  });
});
