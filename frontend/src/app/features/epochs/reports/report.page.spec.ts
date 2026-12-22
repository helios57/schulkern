import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import {
  EpochReport,
  GetEpochReportResponse,
  ReportState,
  YearReport,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { PeopleApi } from '../../../core/people/people.api';
import { SessionStore } from '../../../core/rpc/session.store';
import { modulesDictionary } from '../teacher/modules.i18n';
import { planDictionary } from '../plan/plan.i18n';
import { ReportPage } from './report.page';
import { ReportsApi } from './reports.api';
import { reportsDictionary } from './reports.i18n';

// The page *Auswertung* (board Reports): what stands on the screen belongs together, and somebody without a report is told so by name.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const epochs = [1, 2, 3].map((number) => ({
  id: `e${number}`,
  number,
  dates: { firstDay: day(2026, 7 + number, 17), lastDay: day(2026, 8 + number, 9) },
}));

function answer(number: number, modules: number, more: Partial<EpochReport> = {}): GetEpochReportResponse {
  const tenths = 10 * modules;
  return GetEpochReportResponse.fromPartial({
    report: {
      firstName: 'Nora',
      name: 'Nora Keller',
      className: 'OS 8',
      epoch: epochs[number - 1],
      state: ReportState.REPORT_STATE_ENDED,
      figures: {
        modules,
        completedModules: modules,
        enrolledTenths: tenths,
        completedTenths: tenths,
        percent: modules ? 100 : 0,
      },
      asOf: day(2026, 12, 19),
      ...more,
    },
    yearFirst: day(2026, 8, 17),
    yearLast: day(2027, 7, 2),
    epochs,
  } as Parameters<typeof GetEpochReportResponse.fromPartial>[0]);
}

async function page(api: Partial<Record<'epoch' | 'year', (...a: string[]) => Promise<unknown>>>, staffOf = '') {
  const route = {
    snapshot: { paramMap: convertToParamMap({ student: staffOf }), queryParamMap: convertToParamMap({}) },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: route },
      { provide: SessionStore, useValue: { view: signal(staffOf ? Role.ROLE_TEACHER : Role.ROLE_STUDENT_OS) } },
    ],
  });
  TestBed.overrideComponent(ReportPage, {
    set: {
      providers: [
        { provide: ReportsApi, useValue: { changes: signal(0), ...api } },
        {
          provide: PeopleApi,
          useValue: { person: () => Promise.resolve({ firstName: 'Leo', lastName: 'Keller' }) },
        },
      ],
    },
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('reports', reportsDictionary);
  await i18n.register('plan', planDictionary);
  await i18n.register('modules', modulesDictionary);
  const fixture = TestBed.createComponent(ReportPage);
  const settle = async () => {
    for (let round = 0; round < 8; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const root = fixture.nativeElement as HTMLElement;
  const at = (id: string) => root.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  const text = (id: string) => at(id)?.textContent?.replace(/\s+/g, ' ').trim();
  return { at, text, settle, click: async (id: string) => (at(id)!.click(), await settle()) };
}

describe('the page of a report', () => {
  it('changes the epoch in the heading together with the figures, and the view too', async () => {
    let release: () => void = () => undefined;
    const held = <T>(value: T) => new Promise<T>((r) => (release = () => r(value)));
    let first = true;
    const p = await page({
      epoch: (_s, id) => {
        if (!first) return held(answer(Number(id.slice(1)), 3));
        first = false;
        return Promise.resolve(answer(2, 14));
      },
      year: () =>
        held(
          YearReport.fromPartial({
            name: 'Nora Keller',
            yearFirst: day(2026, 8, 17),
            yearLast: day(2027, 7, 2),
            figures: { modules: 20, completedModules: 20, enrolledTenths: 200, completedTenths: 200, percent: 100 },
          }),
        ),
    });
    const shown = () => [p.text('rp.period')?.slice(0, 8), p.text('rp.tile.value')];
    expect(shown()).toEqual(['Epoche 2', '14']);
    await p.click('rp.epoch.1');
    expect(shown()).toEqual(['Epoche 2', '14']);
    expect(p.at('rp.epoch.1')!.getAttribute('aria-pressed')).toBe('true');
    release();
    await p.settle();
    expect(shown()).toEqual(['Epoche 1', '3']);
    await p.click('rp.view.year');
    expect(p.text('rp.period')).toContain('Epoche 1');
    release();
    await p.settle();
    expect(p.text('rp.period')).toBe('Schuljahr 2026/27');
    expect(p.text('rp.tile.value')).toBe('20');
  });

  it('tells a teacher by name that the level of the child has no report, with the way back', async () => {
    const p = await page(
      { epoch: () => Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'feedback_level')) },
      'leo',
    );
    expect(p.text('rp.title')).toBe('Auswertung von Leo');
    expect(p.text('rp.none.title')).toBe('Für Leo Keller gibt es keine Auswertung.');
    expect(p.text('rp.none.text')).toContain('die Lehrpersonen schreiben Rückmeldungen');
    expect(p.at('rp.none')!.textContent).not.toContain('dich');
    expect(p.at('rp.back')!.getAttribute('href')).toBe('/student/leo');
    expect(p.text('rp.back')).toContain('Leo Keller');
  });

  it('says that a child was not at the school, and says nothing of her level', async () => {
    const away = () => Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'not_enrolled'));
    const staff = await page({ epoch: away }, 'leo');
    expect(staff.text('rp.none.title')).toBe('Für Leo Keller gibt es keine Auswertung.');
    expect(staff.text('rp.none.text')).toBe('Leo war in dieser Zeit nicht an der Schule.');
    TestBed.resetTestingModule();
    let first = true;
    const own = await page({
      epoch: () => {
        if (!first) return away();
        first = false;
        return Promise.resolve(answer(2, 14));
      },
    });
    await own.click('rp.epoch.1');
    expect(own.text('rp.empty')).toContain('Für diese Epoche gibt es keine Auswertung.');
    expect(own.text('rp.empty.away')).toBe('Du warst in dieser Zeit nicht an der Schule.');
  });

  it('writes no percent for a year without a module', async () => {
    const p = await page({
      epoch: () => Promise.resolve(answer(2, 14)),
      year: () =>
        Promise.resolve(
          YearReport.fromPartial({
            name: 'Nora Keller',
            yearFirst: day(2026, 8, 17),
            yearLast: day(2027, 7, 2),
            figures: { modules: 0 },
          }),
        ),
    });
    await p.click('rp.view.year');
    expect(p.text('ry.whole.percent')).toBe('–');
    expect(p.at('ry.whole.percent')!.parentElement!.textContent).toContain('keine Module');
  });

  it('says of an epoch without a module what is true: not open yet, nothing chosen yet, or none', async () => {
    const at = async (more: Partial<EpochReport>, from?: { year: number; month: number; day: number }) => {
      TestBed.resetTestingModule();
      const p = await page({
        epoch: () => {
          const a = answer(3, 0, more);
          a.report!.epoch = { ...a.report!.epoch!, enrolmentFrom: from };
          return Promise.resolve(a);
        },
      });
      return p;
    };
    const empty = { state: ReportState.REPORT_STATE_EMPTY };
    expect((await at(empty, day(2027, 1, 11))).text('rp.state')).toBe('Noch nicht geöffnet');
    expect((await at(empty)).text('rp.state')).toBe('Noch nicht geöffnet');
    const open = await at(empty, day(2026, 12, 1));
    expect(open.text('rp.state')).toBe('noch keine Module');
    expect(open.at('rp.empty.from')).toBeNull();
    const running = await at({ state: ReportState.REPORT_STATE_RUNNING });
    expect(running.text('rp.prelim')).toContain('Bis jetzt ist kein Modul eingetragen.');
    expect(running.at('rp.tiles')?.textContent ?? '').not.toContain('Alles abgeschlossen');
  });
});
