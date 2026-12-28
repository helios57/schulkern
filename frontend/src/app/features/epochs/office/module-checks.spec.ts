import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ModuleCheckIn, ModuleTickState } from '../../../../gen/schulkern/epochs/v1/daysheet';
import { I18n } from '../../../core/i18n/i18n';
import { ListSearch } from '../../../core/lists/search';
import { epochsDictionary } from '../epochs.i18n';
import { DaySheetApi } from './day-sheet.api';
import { ModuleChecks } from './module-checks';

const {
  MODULE_TICK_STATE_OPEN: OPEN,
  MODULE_TICK_STATE_HERE: HERE,
  MODULE_TICK_STATE_EXCUSED: EXCUSED,
} = ModuleTickState;

// UJ-09.S100: the modules of a window and what their teacher ticks.
describe('ModuleChecks', () => {
  async function show() {
    const here = new Set<string>();
    const calls: string[] = [];
    let refuse: string | undefined;
    const open: (() => void)[] = [];
    let slow = false;
    const maths = () =>
      ModuleCheckIn.fromPartial({
        offeringId: 'maths',
        title: 'Mathematik',
        teachers: ['Lukas Meier'],
        windowIds: ['w1'],
        mine: true,
        mayTick: true,
        children: ['Noah', 'Norah', 'Lara'].map((name) => ({
          studentId: name,
          name,
          state: name === 'Lara' ? EXCUSED : here.has(name) ? HERE : OPEN,
        })),
      });
    const chor = ModuleCheckIn.fromPartial({
      offeringId: 'chor',
      title: 'Chor',
      teachers: ['Petra Lang'],
      windowIds: ['w1'],
    });
    const other = ModuleCheckIn.fromPartial({ offeringId: 'x', title: 'Theater', windowIds: ['w2'] });
    const api = {
      changes: signal(0),
      modules: () => Promise.resolve([maths(), chor, other]),
      tickModule: (_: string, id: string, on: boolean) => {
        calls.push(`${id} ${on}`);
        if (refuse) return Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, refuse));
        if (on) here.add(id);
        else here.delete(id);
        return slow ? new Promise<void>((resolve) => open.push(resolve)) : Promise.resolve();
      },
      finishModule: (_: string, missing: string[]) => {
        calls.push(`finish ${missing.join()}`);
        return refuse ? Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, refuse)) : Promise.resolve();
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: DaySheetApi, useValue: api }] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(ModuleChecks);
    const search = new ListSearch();
    const inputs = { date: { year: 2026, month: 11, day: 2 }, gridId: '', windowId: 'w1', search };
    for (const [k, v] of Object.entries(inputs)) fixture.componentRef.setInput(k, v);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 8; i++) await fixture.whenStable();
    };
    await settle();
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    return {
      all,
      calls,
      settle,
      text: (id: string) => all(id)[0]?.textContent.trim(),
      refuse: (r?: string) => (refuse = r),
      /** From now on a tick waits until the test answers it. */
      slow: () => (slow = true),
      answer: async (nth: number) => {
        open[nth]!();
        await settle();
      },
    };
  }

  it('has her own module open and the others folded, and an e in place of the box of whoever is excused', async () => {
    const page = await show();
    const modules = page.all('mc.module') as HTMLDetailsElement[];
    expect(modules.map((m) => m.open)).toEqual([true, false]);
    expect(page.all('mc.tick')).toHaveLength(2);
    expect(page.text('mc.excused')).toBe('e');
  });

  it('saves quick ticks one after the other, and Fertig waits for them and names whoever is missing', async () => {
    const page = await show();
    const [noah, norah] = page.all('mc.tick');
    noah!.click();
    norah!.click();
    TestBed.tick();
    noah!.click();
    TestBed.tick();
    page.all('mc.finish')[0]!.click();
    await page.settle();
    expect(page.calls).toEqual(['Noah true', 'Norah true', 'Noah false']);
    expect(page.text('mc.ask')).toContain('Es fehlt: Noah');
    page.all('mc.ask.yes')[0]!.click();
    await page.settle();
    expect(page.calls.at(-1)).toBe('finish Noah');
  });

  it('shows the last of several quick clicks on one child, whatever is answered meanwhile', async () => {
    const page = await show();
    const box = () => page.all('mc.tick')[0]!;
    page.slow();
    for (let i = 0; i < 3; i++) {
      box().click();
      await page.settle();
    }
    for (let i = 0; i < 3; i++) {
      await page.answer(i);
      expect(box().getAttribute('aria-checked')).toBe('true');
    }
    expect(page.calls).toEqual(['Noah true', 'Noah false', 'Noah true']);
  });

  it('takes a tick back that was not saved and says so, and that somebody has changed the list meanwhile', async () => {
    const page = await show();
    page.refuse('gone');
    page.all('mc.tick')[0]!.click();
    await page.settle();
    expect(page.text('mc.failed')).toBe('Der Haken bei Noah wurde nicht gespeichert.');
    expect(page.all('mc.tick')[0]!.getAttribute('aria-checked')).toBe('false');
    page.refuse('stale');
    page.all('mc.finish')[0]!.click();
    await page.settle();
    page.all('mc.ask.yes')[0]!.click();
    await page.settle();
    expect(page.text('mc.failed')).toContain('Jemand hat inzwischen etwas geändert');
    expect(page.all('mc.ask')).toHaveLength(0);
  });
});
