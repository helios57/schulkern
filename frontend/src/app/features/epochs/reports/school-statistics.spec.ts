import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of } from 'rxjs';
import { describe, expect, it } from 'vitest';
import { ReportChoice, ReportState, SchoolStatistics } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { reportsDictionary } from './reports.i18n';
import { ReportsApi } from './reports.api';
import { SchoolStatisticsView } from './school-statistics';

// *Ganze Schule* (board CoachReports; UJ-17.S56): the grades chosen, the table and the PDF are of the same figures, also after a load that failed.
describe('the statistics of the school', () => {
  it('goes back to the grades on the screen when the figures did not load', async () => {
    let fails = false;
    const files: number[][] = [];
    const answers = {
      school: (epoch: string, year: boolean, grades: number[]) =>
        fails
          ? Promise.reject(new Error('offline'))
          : Promise.resolve(
              SchoolStatistics.fromPartial({
                period: { yearId: 'y', epochId: year ? '' : epoch || 'e2', epochs: [{ id: 'e2', number: 2 }] },
                grades: [9, 10],
                statistics: {
                  state: ReportState.REPORT_STATE_ENDED,
                  rows: (grades.length ? grades : [9, 10]).map((g) => ({
                    studentId: `s${g}`,
                    name: `Kind ${g}`,
                    figures: { modules: 1 },
                  })),
                  summary: { students: 1 },
                },
              }),
            ),
      schoolPdf: (_e: string, _y: boolean, grades: number[]) => {
        files.push(grades);
        return Promise.reject(new Error('no file'));
      },
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request: () => of({}) }) } },
        { provide: ReportsApi, useFactory: () => Object.assign(new ReportsApi(), answers) },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('reports', reportsDictionary);
    await i18n.register('people', peopleDictionary);
    const fixture = TestBed.createComponent(SchoolStatisticsView);
    const root = fixture.nativeElement as HTMLElement;
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
      }
    };
    const click = async (id: string) => {
      root.querySelector<HTMLElement>(`[data-e2e="${id}"]`)!.click();
      await settle();
    };
    const shown = () => [
      ...['cr.grade.9', 'cr.grade.10'].map((id) =>
        root.querySelector(`[data-e2e="${id}"]`)!.getAttribute('aria-pressed'),
      ),
      root.querySelectorAll('[data-e2e="cr.person"]').length,
    ];
    await settle();
    await click('cr.grade.9');
    expect(shown()).toEqual(['true', 'false', 1]);
    fails = true;
    await click('cr.grade.10');
    expect(root.querySelector('[data-e2e="cr.failed"]')).not.toBeNull();
    expect(shown()).toEqual(['true', 'false', 1]);
    await click('cr.school.pdf');
    expect(files).toEqual([[9]]);
  });

  it('takes no answer for a newer choice, and goes back to the site on the screen when the next did not load', async () => {
    const choice = (siteId: string, levelId = '') => ({ siteId, levelId, coachUserId: '' });
    const waiting: { asked: ReportChoice; answer: (applies: ReportChoice) => void; fail: () => void }[] = [];
    const files: string[] = [];
    const answers = {
      school: () =>
        new Promise<SchoolStatistics>((resolve, reject) => {
          const asked = api.choice() ?? choice('');
          const sites = ['lern', 'spiel'].map((id) => ({ id, name: id }));
          const answer = (applies: ReportChoice) =>
            resolve(
              SchoolStatistics.fromPartial({
                period: { yearId: 'y', epochId: 'e2', epochs: [{ id: 'e2', number: 2 }] },
                statistics: { state: ReportState.REPORT_STATE_ENDED, summary: { students: 1 } },
                filter: { sites, choice: applies, asked },
              }),
            );
          waiting.push({ asked, answer, fail: () => reject(new Error('offline')) });
        }),
      schoolPdf: () => (files.push(api.choice()!.siteId), Promise.reject(new Error('no file'))),
    };
    let api!: ReportsApi;
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request: () => of({}) }) } },
        { provide: ReportsApi, useFactory: () => (api = Object.assign(new ReportsApi(), answers)) },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('reports', reportsDictionary);
    const fixture = TestBed.createComponent(SchoolStatisticsView);
    const root = fixture.nativeElement as HTMLElement;
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
      }
    };
    await settle();
    waiting.shift()!.answer(choice(''));
    await settle();
    // The site is chosen in the moment in which the answer to the choice before comes: that one says nothing about it.
    api.narrow(choice('lern', 'ober'));
    await settle();
    const newest = choice('spiel');
    waiting.shift()!.answer(choice('lern'));
    api.choice.set(newest);
    for (let tick = 0; tick < 10; tick++) await Promise.resolve();
    expect(api.choice()).toBe(newest);
    await settle();
    expect(api.choice()).toBe(newest);
    waiting.shift()!.answer(newest);
    await settle();
    expect(waiting).toHaveLength(0);
    // Lernwil does not load: Spielhausen stays, in the field, for the PDF and for the next time, and nothing loads again by itself.
    api.narrow(choice('lern'));
    await settle();
    waiting.shift()!.fail();
    await settle();
    expect(root.querySelector('[data-e2e="cr.failed"]')).not.toBeNull();
    expect(waiting).toHaveLength(0);
    expect(root.querySelector<HTMLSelectElement>('[data-e2e="lists.filter.site"]')!.value).toBe('spiel');
    root.querySelector<HTMLElement>('[data-e2e="cr.school.pdf"]')!.click();
    await settle();
    expect(files).toEqual(['spiel']);
    expect(api.kept().trim()).toBe('spiel');
    // An answer that comes after the view is gone changes nothing.
    api.narrow(choice('lern'));
    await settle();
    fixture.destroy();
    waiting.shift()!.fail();
    await new Promise<void>((r) => queueMicrotask(r));
    expect(api.choice()!.siteId).toBe('lern');
  });

  it('sends two quick changes of the print setting one after the other', async () => {
    const sent: { print: boolean; done: Subject<object> }[] = [];
    const request = (_s: unknown, _m: unknown, m: { print: boolean }) => {
      const done = new Subject<object>();
      sent.push({ print: m.print, done });
      return done;
    };
    TestBed.configureTestingModule({
      providers: [ReportsApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const api = TestBed.inject(ReportsApi);
    const first = api.printTarget('s', false);
    const second = api.printTarget('s', true);
    await Promise.resolve();
    expect(sent.map((x) => x.print)).toEqual([false]);
    sent[0]!.done.error(new Error('offline'));
    await expect(first).rejects.toThrow('offline');
    await Promise.resolve();
    expect(sent.map((x) => x.print)).toEqual([false, true]);
    sent[1]!.done.next({});
    await second;
  });
});
