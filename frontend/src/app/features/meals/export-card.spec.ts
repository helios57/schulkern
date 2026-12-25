import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ExportMealLinesResponse, GetMealExportResponse } from '../../../gen/schulkern/meals/v1/billing';
import { I18n } from '../../core/i18n/i18n';
import { MealExportCard } from './export-card';
import { MealExportApi } from './export.api';
import { mealsDictionary } from './meals.i18n';

const november = { year: 2026, month: 11, day: 1 };
const view = (newLines: number, missing = 0): GetMealExportResponse => ({
  month: november,
  months: [november, { year: 2026, month: 10, day: 1 }],
  newLines,
  missingExternalIds: missing,
  linesWithoutPayer: 0,
  withoutPayer: [],
  history: [
    {
      id: 'r1',
      month: november,
      byName: 'Thomas Frei',
      at: new Date('2026-11-30T09:00:00Z'),
      rows: 5,
      override: false,
    },
  ],
});
const file = (rows: number): ExportMealLinesResponse => ({
  fileName: 'mittagstisch-2026-11.csv',
  contentType: 'text/csv',
  data: new Uint8Array([1]),
  rows,
  exportId: 'e1',
  remaining: 0,
});

describe('MealExportCard', () => {
  async function render(first: GetMealExportResponse | Error) {
    const calls: { key: string; reason: string }[] = [];
    const state = { view: first, answer: file(5) as ExportMealLinesResponse | Error };
    const give = <T>(v: T | Error) => (v instanceof Error ? Promise.reject(v) : Promise.resolve(v));
    const api = {
      get: () => give(state.view),
      take: (key: string, _month: unknown, reason: string) => {
        calls.push({ key, reason });
        return give(state.answer);
      },
    };
    TestBed.overrideComponent(MealExportCard, { set: { providers: [{ provide: MealExportApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('meals', mealsDictionary);
    URL.createObjectURL = () => 'blob:x';
    URL.revokeObjectURL = () => undefined;
    const fixture = TestBed.createComponent(MealExportCard);
    let left = 0;
    fixture.componentInstance.exported.subscribe(() => left++);
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    // The answers are resolved promises: a few turns settle them.
    const settle = async () => {
      for (let i = 0; i < 20; i++) await Promise.resolve();
      await fixture.whenStable();
    };
    await settle();
    await vi.waitFor(() => expect(el.childElementCount).toBeGreaterThan(0)); // its texts are there
    const press = async () => {
      at('mealExport.download')!.click();
      await settle();
    };
    return { fixture, at, calls, state, press, left: () => left };
  }

  it('takes the new lines, says how many, and offers none the second time', async () => {
    const { at, calls, state, press, left } = await render(view(5));
    expect(at('mealExport.new')!.textContent).toBe('5 neue Positionen');
    expect(at('mealExport.history.row')!.textContent).toContain('Mittagstisch November 2026 (CSV)');
    state.view = view(0);
    await press();
    expect(at('mealExport.note')!.textContent).toBe('mittagstisch-2026-11.csv heruntergeladen: 5 Positionen.');
    expect(at('mealExport.new')!.textContent).toBe('0 neue Positionen');
    expect(left()).toBe(1);
    state.answer = file(0);
    await press();
    expect(at('mealExport.note')!.textContent).toBe('0 neue Positionen');
    expect(calls[1]!.key).not.toBe(calls[0]!.key);
  });

  it('keeps its key after a lost answer, so the file is not lost with it', async () => {
    const { at, calls, state, press } = await render(view(5));
    state.answer = new Error('connection closed');
    await press();
    expect(at('mealExport.error')).not.toBeNull();
    state.answer = file(5);
    await press();
    expect(at('mealExport.note')!.textContent).toContain('5 Positionen');
    expect(calls[1]!.key).toBe(calls[0]!.key);
  });

  it('asks for a reason when people have no external ID', async () => {
    const { fixture, at, calls, press } = await render(view(5, 1));
    expect(at('mealExport.missing')!.textContent).toContain('1 Position ohne externe ID');
    await press();
    expect(at('mealExport.reason.required')).not.toBeNull();
    expect(calls).toEqual([]);
    const reason = at('mealExport.reason') as HTMLTextAreaElement;
    reason.value = ' geprüft ';
    reason.dispatchEvent(new Event('input'));
    await fixture.whenStable();
    await press();
    expect(calls[0]!.reason).toBe('geprüft');
  });

  it('says that the lines are invoiced, and that the page did not load', async () => {
    const invoiced = await render(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'invoiced'));
    expect(invoiced.at('mealExport.invoiced')).not.toBeNull();
    TestBed.resetTestingModule();
    const failed = await render(new Error('connection closed'));
    expect(failed.at('mealExport.failed')).not.toBeNull();
  });

  it('names the lines without a payer, and says when a month leaves in parts', async () => {
    const { at, state, fixture } = await render({
      ...view(5),
      linesWithoutPayer: 3,
      withoutPayer: ['Leo Keller', 'Mael Wyss'],
    });
    expect(at('mealExport.unpaid')!.textContent).toContain(
      '3 Positionen ohne Zahler bleiben liegen: Leo Keller und Mael Wyss.',
    );
    state.answer = { ...file(4), remaining: 1 };
    at('mealExport.download')!.click();
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(at('mealExport.note')!.textContent).toContain(
        '4 Positionen. Der Monat ist zu gross für eine Datei: noch 1 Position',
      );
    });
  });
});
