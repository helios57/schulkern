import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MealImportRun } from '../../../gen/schulkern/meals/v1/import';
import { MealMenu, MealPeriod } from '../../../gen/schulkern/meals/v1/meals';
import { StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { MealImportApi, problemText } from './import.api';
import { MealImportPage } from './import.page';
import { mealsDictionary } from './meals.i18n';

const run = (over: Partial<MealImportRun>): MealImportRun => ({
  id: 'r1',
  applied: false,
  at: new Date('2026-11-02T08:12:00Z'),
  byName: 'Karin Tobler',
  rows: 2,
  added: 1,
  present: 0,
  errors: 1,
  committable: true,
  newRows: [
    {
      name: 'Nora Keller',
      site: 'Spielhausen',
      subscription: {
        subscriptionId: '',
        weekdays: [1, 2, 4],
        menu: MealMenu.MEAL_MENU_STANDARD,
        period: MealPeriod.MEAL_PERIOD_YEAR,
        firstDay: { year: 2026, month: 11, day: 2 },
        lastDay: undefined,
        siteId: 's',
        discountHundredths: 1200,
        discountReason: 'Familienrabatt',
        weekdaysUnconfirmed: true,
        canWithdraw: false,
        notServedWeekdays: [],
        endedOn: undefined,
      },
    },
  ],
  issues: [{ line: 5, column: 'meals_per_week', code: 'too_many_meals', who: 'Mara Egli', detail: '3|Lernwil' }],
  ignoredColumns: [],
  previewed: 0,
  ...over,
});

describe('MealImportPage', () => {
  async function render(
    answer: () => Promise<MealImportRun>,
    apply = () => Promise.resolve(run({ applied: true, previewed: 1 })),
  ) {
    const api = { dryRun: answer, apply };
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    TestBed.overrideComponent(MealImportPage, { set: { providers: [{ provide: MealImportApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('meals', mealsDictionary);
    const fixture = TestBed.createComponent(MealImportPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    const take = async (size: number) => {
      await fixture.componentInstance['take'](new File([new Uint8Array(size)], 'meal_subscriptions.csv'));
      await fixture.whenStable();
    };
    return { fixture, at, take };
  }

  it('checks the file, names what is not taken over, and imports the rest', async () => {
    const { fixture, at, take } = await render(() => Promise.resolve(run({})));
    await take(10);
    expect(at('mealImport.count.new')!.textContent).toBe('1');
    expect(at('mealImport.issue')!.textContent).toContain('Wochentage: höchstens 3 am Standort Lernwil');
    expect(at('mealImport.commit')!.textContent!.trim()).toBe('1 Abo übernehmen');
    at('mealImport.commit')!.click();
    await fixture.whenStable();
    expect(at('mealImport.new')!.textContent).toContain(
      'Spielhausen · Montag, Dienstag, Donnerstag · Schuljahr · 12 % Ermässigung, Familienrabatt',
    );
  });

  it('offers no commit without a new row, and another file', async () => {
    const { fixture, at, take } = await render(() =>
      Promise.resolve(run({ committable: false, added: 0, newRows: [] })),
    );
    await take(10);
    expect(at('mealImport.commit')).toBeNull();
    expect(at('mealImport.hint')!.textContent!.trim()).toBe('In dieser Datei ist nichts Neues.');
    at('mealImport.other')!.click();
    await fixture.whenStable();
    expect(at('mealImport.file')).not.toBeNull();
  });

  it('refuses a large file here, and says when the server did not answer', async () => {
    const { at, take } = await render(() => Promise.reject(new Error('connection closed')));
    await take(120 * 1024 + 1);
    expect(at('mealImport.error')!.textContent).toContain('grösser als 120 KB');
    await take(10);
    expect(at('mealImport.error')!.textContent).toContain('Es wurde nichts geändert.');
  });

  it('does not say that nothing changed when the answer of the commit was lost', async () => {
    let answer: () => Promise<MealImportRun> = () => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'closed'));
    const { fixture, at, take } = await render(
      () => Promise.resolve(run({})),
      () => answer(),
    );
    await take(10);
    const commit = async () => {
      at('mealImport.commit')!.click();
      for (let i = 0; i < 10; i++) await Promise.resolve();
      await fixture.whenStable();
    };
    await commit();
    expect(at('mealImport.error')!.textContent).toContain('Ob der Import übernommen wurde, ist offen.');
    answer = () => Promise.reject(new StepUpCancelled());
    await commit();
    expect(at('mealImport.error')).toBeNull();
    // It was taken over, and one subscription fewer than announced.
    answer = () => Promise.resolve(run({ applied: true, previewed: 2 }));
    await commit();
    expect(at('mealImport.differs')!.textContent).toContain('angekündigt waren 2, angelegt wurden 1');
  });

  it('writes a problem in words, without a site and for a code it does not know', () => {
    const i18n = { t: (key: string, params?: object) => key + JSON.stringify(params ?? {}) };
    expect(problemText(i18n, { code: 'too_many_meals', detail: '3|' })).toBe('meals.import.problem.too_many{"n":"3"}');
    expect(problemText(i18n, { code: 'x', detail: '' })).toBe('x');
  });
});
