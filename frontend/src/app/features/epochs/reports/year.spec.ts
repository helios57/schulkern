import { describe, expect, it } from 'vitest';
import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  ReportFigures,
  ReportState,
  TargetStanding,
  YearEpoch,
  YearReport,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n } from '../../../core/i18n/i18n';
import texts from '../../../../i18n/de-CH/reports.json';
import { epochBars, shareText, span, yearLists, yearTiles } from './year';

/** The German texts, as the page has them. */
const i18n = {
  locale: () => 'de-CH',
  t: (key: string, params: Record<string, string | number> = {}) => {
    const text = (texts as Record<string, string>)[key.replace('reports.', '')] ?? key;
    return text.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name]));
  },
} as unknown as I18n;

const figures = (modules: number, completed: number, all: number, done: number, more: Partial<ReportFigures> = {}) =>
  ReportFigures.fromPartial({
    modules,
    completedModules: completed,
    notCompletedModules: modules - completed,
    enrolledTenths: all,
    completedTenths: done,
    notCompletedTenths: all - done,
    percent: Math.round((100 * done) / all),
    ...more,
  });

const epoch = (number: number, state: ReportState, more: object = {}) =>
  YearEpoch.fromPartial({ epoch: { number }, state, hasReport: true, ...more });

const ENDED = ReportState.REPORT_STATE_ENDED;

/** Epoch 1 on a feedback level, Epoch 2 with 19 of 20.5 WS, Epoch 3 planned, Epoch 4 empty. */
const year = YearReport.fromPartial({
  figures: figures(14, 13, 205, 190),
  target: { minTenths: 220, maxTenths: 240, standing: TargetStanding.TARGET_STANDING_UNDER, missingTenths: 30 },
  averageTenths: 190,
  epochs: [
    epoch(1, ENDED, { hasReport: false }),
    epoch(2, ENDED, {
      figures: figures(14, 13, 205, 190),
      target: { minTenths: 220, maxTenths: 240 },
      modules: [
        { title: 'Theater', workloadTenths: 20, status: CompletionStatus.COMPLETION_STATUS_COMPLETED },
        { title: 'Kunst', workloadTenths: 15, status: CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE },
        { title: 'Chor', workloadTenths: 10, status: CompletionStatus.COMPLETION_STATUS_ATTENDED },
        { title: 'Robotik', workloadTenths: 15, status: CompletionStatus.COMPLETION_STATUS_WORK_MISSING },
        { title: 'Kochen', selfModuleId: 's', workloadTenths: 0 },
      ],
    }),
    epoch(3, ReportState.REPORT_STATE_PLANNED, {
      figures: figures(1, 0, 20, 0),
      modules: [{ title: 'Theater', workloadTenths: 20, status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED }],
    }),
    epoch(4, ReportState.REPORT_STATE_EMPTY),
  ],
});

describe('the year report', () => {
  it('counts the epochs that have started and have a report', () => {
    expect(span(i18n, year)).toBe('Epoche 2');
    const two = YearReport.fromPartial({ epochs: [epoch(1, ENDED), epoch(2, ReportState.REPORT_STATE_RUNNING)] });
    expect(span(i18n, two)).toBe('Epoche 1–2');
    expect(span(i18n, YearReport.fromPartial({}))).toBe('');
  });

  it('shows hours, modules and the average per epoch against the target', () => {
    expect(yearTiles(i18n, year).map((t) => [t.key, t.value, t.unit])).toEqual([
      ['enrolled', '20,5', 'WS'],
      ['completed', '19', 'WS'],
      ['modules', '13', 'von 14'],
      ['average', '19', 'WS'],
    ]);
    const open = YearReport.fromPartial({
      ...year,
      averageTenths: 0,
      target: { minTenths: 220, maxTenths: 240, standing: TargetStanding.TARGET_STANDING_OPEN },
    });
    expect(yearTiles(i18n, open).at(-1)).toMatchObject({
      value: '–',
      text: 'Wird nach dem Ende der Epoche berechnet.',
    });
  });

  it('counts modules and has no target when no module has weekly hours', () => {
    const f = figures(5, 4, 1, 0, { byModules: true, percent: 80, enrolledTenths: 0, notCompletedTenths: 0 });
    const r = YearReport.fromPartial({ figures: f, epochs: [epoch(2, ENDED, { figures: f })] });
    expect(yearTiles(i18n, r).map((t) => [t.key, t.value])).toEqual([
      ['enrolled', '5'],
      ['completed', '4'],
      ['share', '80 %'],
    ]);
    expect(shareText(i18n, f)).toBe('der Module abgeschlossen (4 von 5)');
  });

  it('draws a bar per epoch on one scale; an epoch without a report or modules has none', () => {
    const [first, second, third, fourth] = epochBars(i18n, year);
    expect([first!.hasBar, fourth!.hasBar]).toEqual([false, false]);
    // The scale is the largest epoch; the target of a single epoch is not said in the year.
    expect(second).toMatchObject({ value: '19 von 20,5 WS', track: 100, fill: 92.7 });
    expect(third).toMatchObject({ value: '2 WS', fill: 0 });
  });

  it('puts the hours of a module into the column of its status and sums the columns', () => {
    const [second, third, ...rest] = yearLists(i18n, year, () => []);
    expect(rest).toEqual([]);
    expect(second!.rows.map((r) => [r.done, r.upgrade, r.attended, r.not])).toEqual([
      ['2', '', '', ''],
      ['', '1,5', '', ''],
      ['', '', '1', ''],
      ['', '', '', '1,5'],
      ['', '', '', 'ohne WS · offen'],
    ]);
    expect(second!.sum).toEqual({ done: '2', upgrade: '1,5', attended: '1', not: '1,5' });
    expect(third!.rows[0]!.not).toBe('2 · geplant');
  });
});
