import { Injector } from '@angular/core';
import { toObservable } from '@angular/core/rxjs-interop';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, Subject, filter, firstValueFrom, of } from 'rxjs';
import {
  SaveTimeWindowsResponse,
  SchoolSettings,
  SchoolSettingsChanged,
  SettingsServiceDefinition,
  TimeWindowKind,
} from '../../../gen/schulkern/core/v1/settings';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { SETTINGS_CHANGED, SessionStore } from '../rpc/session.store';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';
import { TimeWindowsPage } from './time-windows.page';

/** Monday with a free window, one that `uses` offerings take, and before the save a third one (free). */
const monday = (version: bigint, uses: number, third = false): SchoolSettings =>
  SchoolSettings.fromPartial({
    version,
    timeGrids: [{ id: 'g', name: 'Standardraster', isDefault: true }],
    timeWindows: [
      { id: 'w1', startsAt: '08:30', endsAt: '09:30' },
      { id: 'w4', startsAt: '13:30', endsAt: '14:30', inUse: uses > 0, uses },
      ...(third ? [{ id: 'w5', startsAt: '14:45', endsAt: '15:45' }] : []),
    ].map((w, i) => ({ ...w, gridId: 'g', weekday: 1, position: i + 1, kind: TimeWindowKind.TIME_WINDOW_KIND_MODULE })),
  });

// UJ-17.E13: the live event of the admin's own save reaches her page after the answer. The test decides when the
// event and the reload it causes arrive.
describe('the time windows page and the live event of a save', () => {
  async function render() {
    const events = new Subject<{ type: string; payload: Uint8Array }>();
    const reloads: Subject<{ settings: SchoolSettings }>[] = [];
    let loaded = false;
    const request = (_: unknown, method: unknown): Observable<unknown> => {
      if (method === SettingsServiceDefinition.methods.saveTimeWindows)
        return of(
          SaveTimeWindowsResponse.fromPartial({ settings: monday(2n, 3), savedAt: new Date('2027-01-11T08:00:00Z') }),
        );
      if (!loaded) {
        loaded = true;
        return of({ settings: monday(1n, 3, true) });
      }
      const reload = new Subject<{ settings: SchoolSettings }>();
      reloads.push(reload);
      return reload;
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        SettingsApi,
        { provide: SessionStore, useValue: { features: () => [] } },
        { provide: EventStream, useValue: { of: () => events, snapshots: new Subject<void>() } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(TimeWindowsPage);
    document.body.append(fixture.nativeElement);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    // The settings as the page sees them; the effects of the page run before `whenStable` answers.
    const settings$ = toObservable(TestBed.inject(SettingsApi).settings, { injector: TestBed.inject(Injector) });
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const click = async (id: string, n = 0) => {
      all(id)[n]!.click();
      await fixture.whenStable();
    };
    return {
      all,
      text: (id: string) => all(id)[0]?.textContent?.trim(),
      click,
      /** The free third window goes, and *Speichern* is answered; its live event is still under way. */
      saveChange: async () => {
        await click('tw.row.remove', 2);
        await click('tw.save');
        expect(all('tw.note')[0]?.textContent?.trim()).toBe('Gespeichert um 09:00.');
        expect(all('tw.row')).toHaveLength(2);
      },
      /** The event of the save arrives, and then the settings the page asks for because of it. */
      live: async (settings: SchoolSettings) => {
        events.next({
          type: SETTINGS_CHANGED,
          payload: SchoolSettingsChanged.encode(SchoolSettingsChanged.fromPartial({ settings })).finish(),
        });
        expect(reloads).toHaveLength(1);
        const taken = firstValueFrom(settings$.pipe(filter((s) => s === settings)));
        reloads[0]!.next({ settings });
        await taken;
        await fixture.whenStable();
      },
    };
  }

  it('keeps why a window in use stays, and its link, when the event comes after the click on the bin', async () => {
    const page = await render();
    await page.saveChange();
    await page.click('tw.row.remove', 1);
    const link = page.all('tw.row.blocked.link')[0]!;

    await page.live(monday(2n, 3));
    expect(page.text('tw.row.blocked.text')).toBe('Zeitfenster 2 wird von 3 Angeboten genutzt.');
    // The very link of before: a click that is under way still reaches it.
    expect(page.all('tw.row.blocked.link')[0]).toBe(link);
  });

  it('keeps the focus in a field of a row when the event comes', async () => {
    const page = await render();
    await page.saveChange();
    const start = page.all('tw.row.start')[0]!;
    start.focus();
    await page.live(monday(2n, 3));
    expect(document.activeElement).toBe(start);
  });

  it('drops the message when nothing uses the window any more', async () => {
    const page = await render();
    await page.click('tw.row.remove', 1);
    expect(page.text('tw.row.blocked.text')).toBe('Zeitfenster 2 wird von 3 Angeboten genutzt.');
    await page.live(monday(2n, 0));
    expect(page.all('tw.row.blocked')).toHaveLength(0);
    expect(page.all('tw.row')).toHaveLength(2);
  });
});
