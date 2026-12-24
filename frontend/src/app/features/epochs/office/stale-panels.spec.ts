import { Type } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, defer, of, throwError } from 'rxjs';
import {
  SaveCoachingSettingsRequest,
  SaveGridGradeRulesRequest,
  SaveLevelWorkloadBandsRequest,
  SaveOfferingTypesRequest,
} from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { EventStream } from '../../../core/rpc/events';
import { settingsDictionary } from '../../../core/settings/settings.i18n';
import { epochsDictionary } from '../epochs.i18n';
import { modulesDictionary } from '../teacher/modules.i18n';
import { CoachingPanel } from './coaching-panel';
import { GridRulesPanel } from './grid-rules-panel';
import { KindsPanel } from './kinds-panel';
import { LevelBandsPanel } from './level-bands-panel';

// Issue 364, UJ-17.E117 and E118: another admin saved the same card meanwhile. The save sends what the form was opened with,
// saving again overwrites nothing, and only *Neuen Stand laden* drops what was typed.
describe('a card of the settings that somebody else saved meanwhile', () => {
  /** A server that lists `state.now` and refuses every save as stale while `state.stale`. */
  async function render(page: Type<unknown>, list: string, save: string, state: { now: unknown; stale: boolean }) {
    const sent: unknown[] = [];
    const answer = (method: string, request: unknown) => {
      if (method === list) return of(state.now);
      // What the other cards on the page ask, such as the evaluation of the levels.
      if (method !== save) return of({ levels: [] });
      sent.push(request);
      return state.stale ? throwError(() => new GrpcError(GrpcStatus.ABORTED, 'stale')) : of(state.now);
    };
    const transport = {
      request: (_: unknown, method: { name: string }, request: unknown) => defer(() => answer(method.name, request)),
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport, connectionState$: NEVER } },
        { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('settings', settingsDictionary);
    await i18n.register('people', peopleDictionary);
    const texts = () =>
      Promise.all([i18n.register('epochs', epochsDictionary), i18n.register('modules', modulesDictionary)]);
    await texts();
    const fixture = TestBed.createComponent(page);
    if (page !== LevelBandsPanel) fixture.componentRef.setInput('gridId', 'g');
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    // The first list and the answers of a save arrive over a few turns.
    const settle = async () => {
      for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
    };
    // The panel registers the dictionaries of the feature itself and shows its content once they are there.
    await texts();
    await settle();
    return {
      sent,
      at,
      text: (id: string) => at(id)?.textContent?.trim() ?? '',
      typed: (id: string) => (at(id) as HTMLInputElement | null)?.value,
      click: async (id: string) => {
        // As a real click: the focus goes to the button first.
        at(id)!.focus();
        at(id)!.click();
        await settle();
      },
      type: async (id: string, text: string, event = 'input') => {
        const field = at(id) as HTMLInputElement;
        field.value = text;
        field.dispatchEvent(new Event(event));
        await settle();
      },
    };
  }

  it('keeps the typed Art and sends the one it was opened with, again at the second save', async () => {
    const art = (label: string) => ({ id: 'a', gridId: 'g', label, kind: ModuleKind.MODULE_KIND_GUIDED, colour: 8 });
    const state = { now: { types: [{ ...art('Input'), uses: 2 }] } as unknown, stale: true };
    const page = await render(KindsPanel, 'ListOfferingTypes', 'SaveOfferingTypes', state);
    await page.type('kinds.row.label', 'Impuls');
    state.now = { types: [{ ...art('Auftakt'), uses: 2 }] };
    await page.click('kinds.save');
    expect(page.text('kinds.error')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('kinds.row.label')).toBe('Impuls');
    await page.click('kinds.save');
    const opened = (page.sent as SaveOfferingTypesRequest[]).map((r) => r.opened.map((o) => o.label));
    expect(opened).toEqual([['Input'], ['Input']]);

    await page.click('kinds.error.reload');
    expect(page.at('kinds.error')).toBeNull();
    expect(page.typed('kinds.row.label')).toBe('Auftakt');
    // The button is gone: the focus is in the first field of the new state.
    expect(document.activeElement).toBe(page.at('kinds.row.label'));
    await page.type('kinds.row.label', 'Impuls');
    await page.click('kinds.save');
    expect((page.sent[2] as SaveOfferingTypesRequest).opened.map((o) => o.label)).toEqual(['Auftakt']);
  });

  it('sends a built-in row as the kind that had no Art', async () => {
    const state = { now: { types: [] } as unknown, stale: true };
    const page = await render(KindsPanel, 'ListOfferingTypes', 'SaveOfferingTypes', state);
    await page.type('kinds.row.label', 'Input');
    await page.click('kinds.save');
    expect(page.text('kinds.error')).toContain('Die Eingaben stehen noch da.');
    const { opened } = page.sent[0] as SaveOfferingTypesRequest;
    expect(opened.map((o) => [o.id, o.kind])).toEqual([['', ModuleKind.MODULE_KIND_GUIDED]]);
  });

  it('keeps the typed grades that also see a grid', async () => {
    const rule = (grade: number) => ({ grade, siteId: '', siteName: '', studentCount: 0, students: [] });
    const state = { now: { rules: [rule(5)] } as unknown, stale: true };
    const page = await render(GridRulesPanel, 'ListGridGradeRules', 'SaveGridGradeRules', state);
    await page.click('rules.add');
    state.now = { rules: [rule(5), rule(9)] };
    await page.click('rules.save');
    await page.click('rules.save');
    expect(page.text('rules.error')).toContain('Die Eingaben stehen noch da.');
    const opened = (page.sent as SaveGridGradeRulesRequest[]).map((r) => r.opened?.rules.map((x) => x.grade));
    expect(opened).toEqual([[5], [5]]);

    await page.click('rules.error.reload');
    expect(page.at('rules.error')).toBeNull();
    await page.click('rules.add');
    await page.click('rules.save');
    expect((page.sent[2] as SaveGridGradeRulesRequest).opened?.rules.map((x) => x.grade)).toEqual([5, 9]);
  });

  it('keeps the typed coaching settings', async () => {
    const settings = (maxPerWeek: number) => ({
      settings: [
        { gridId: 'g', enabled: true, windowIds: [], maxPerWeek, notifyGuardians: true, ownWindows: [], colour: 0 },
      ],
    });
    const state = { now: settings(2) as unknown, stale: true };
    const page = await render(CoachingPanel, 'ListCoachingSettings', 'SaveCoachingSettings', state);
    await page.type('coaching.max', '3');
    state.now = settings(5);
    await page.click('coaching.save');
    await page.click('coaching.save');
    expect(page.text('coaching.error')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('coaching.max')).toBe('3');
    expect((page.sent as SaveCoachingSettingsRequest[]).map((r) => r.opened?.maxPerWeek)).toEqual([2, 2]);

    await page.click('coaching.error.reload');
    expect(page.at('coaching.error')).toBeNull();
    expect(page.typed('coaching.max')).toBe('5');
    await page.type('coaching.max', '3');
    await page.click('coaching.save');
    expect((page.sent[2] as SaveCoachingSettingsRequest).opened?.maxPerWeek).toBe(5);
  });

  it('keeps the typed bands of a level, and opens the level again on the new state', async () => {
    const level = (fromTenths: number) => ({
      levels: [{ levelId: 'l', name: 'Orientierungsschule', own: true, bands: [{ fromTenths, toTenths: 240 }] }],
    });
    const state = { now: level(160) as unknown, stale: true };
    const page = await render(LevelBandsPanel, 'ListLevelWorkloadBands', 'SaveLevelWorkloadBands', state);
    await page.click('settings.bands.edit');
    await page.type('settings.bands.from', '18');
    state.now = level(200);
    await page.click('settings.bands.save');
    await page.click('settings.bands.save');
    expect(page.text('settings.bands.failed')).toContain('Die Eingaben stehen noch da.');
    expect(page.typed('settings.bands.from')).toBe('18');
    const from = (r: unknown) => (r as SaveLevelWorkloadBandsRequest).opened?.bands[0]?.fromTenths;
    expect(page.sent.map(from)).toEqual([160, 160]);

    await page.click('settings.bands.failed.reload');
    expect(page.at('settings.bands.failed')).toBeNull();
    expect(page.typed('settings.bands.from')).toBe('20');
    expect(document.activeElement).toBe(page.at('settings.bands.from'));
    await page.type('settings.bands.from', '18');
    await page.click('settings.bands.save');
    expect(from(page.sent[2])).toBe(200);
  });
});
