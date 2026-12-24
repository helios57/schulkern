import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { describe, expect, it } from 'vitest';
import { ReportState, SchoolStatistics } from '../../../../gen/schulkern/epochs/v1/reports';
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
});
