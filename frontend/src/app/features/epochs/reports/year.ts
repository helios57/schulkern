import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  ReportFigures,
  ReportModule,
  ReportState,
  TargetStanding,
  YearEpoch,
  YearReport,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n } from '../../../core/i18n/i18n';
import { date } from '../teacher/offering-labels';
import {
  amount,
  band,
  counted,
  enrolmentAhead,
  moduleCount,
  modulesText,
  ofModules,
  plainTile,
  remaining,
  type Tile,
  ws,
} from './report';

// What the view *Schuljahr* of the reports writes about the figures of a year (board Reports, slice 2G.2; REQ-CUST-ACAD-019). The server
// computes every sum.

export const hasStarted = (e: YearEpoch): boolean =>
  e.hasReport && (e.state === ReportState.REPORT_STATE_RUNNING || e.state === ReportState.REPORT_STATE_ENDED);

/** "Epoche 1–2" of the epochs that count, or "Epoche 1". */
export function span(i18n: I18n, r: YearReport): string {
  const n = r.epochs.filter(hasStarted).map((e) => e.epoch?.number ?? 0);
  if (n.length === 0) return '';
  const from = n[0]!;
  const to = n.at(-1)!;
  return from === to ? i18n.t('reports.epoch', { n: from }) : i18n.t('reports.epochs.span', { from, to });
}

/** The tiles of a year: hours enrolled and completed, modules, and the average per epoch against the target; else modules and the share. */
export function yearTiles(i18n: I18n, r: YearReport): Tile[] {
  const f = r.figures!;
  const of = i18n.t('reports.tile.of', { n: f.modules });
  const enrolled = i18n.t('reports.tile.enrolled');
  const completed = i18n.t('reports.tile.completed');
  if (f.byModules)
    return [
      plainTile(
        'enrolled',
        enrolled,
        String(f.modules),
        i18n.t(f.modules === 1 ? 'reports.unit.module' : 'reports.unit.modules'),
        `${span(i18n, r)} · ${i18n.t('reports.tile.nohours')}`,
      ),
      plainTile('completed', completed, String(f.completedModules), of, remaining(i18n, f)),
      plainTile('share', i18n.t('reports.tile.share'), `${f.percent} %`, '', i18n.t('reports.tile.share.text')),
    ];
  const unit = i18n.t('reports.col.ws');
  const tiles = [
    plainTile(
      'enrolled',
      enrolled,
      ws(i18n, f.enrolledTenths),
      unit,
      [span(i18n, r), moduleCount(i18n, f.modules)].filter((p) => p).join(' · '),
    ),
    plainTile('completed', completed, ws(i18n, f.completedTenths), unit, remaining(i18n, f)),
    plainTile('modules', i18n.t('reports.tile.modules'), String(f.completedModules), of, modulesText(i18n, f)),
  ];
  const t = r.target;
  if (!t) return tiles;
  const judged = t.standing !== TargetStanding.TARGET_STANDING_OPEN;
  return [
    ...tiles,
    {
      key: 'average',
      label: i18n.t('reports.tile.average'),
      value: judged ? ws(i18n, r.averageTenths) : '–',
      unit: judged ? unit : '',
      text: judged ? i18n.t('reports.tile.average.text', { target: band(i18n, t) }) : i18n.t('reports.target.later'),
      standing: t.standing,
    },
  ];
}

/** The bar of an epoch: its track is the share of the largest one or of the highest target, the tick stands at the target's lowest value. */
export interface EpochBar {
  n: number;
  name: string;
  sub: string;
  value: string;
  hasBar: boolean;
  track: number;
  fill: number;
  tick: number | undefined;
}

const share = (part: number, whole: number) => (whole > 0 ? Math.round((1000 * part) / whole) / 10 : 0);

export function epochBars(i18n: I18n, r: YearReport): EpochBar[] {
  const byModules = !!r.figures?.byModules;
  const size = (f: ReportFigures | undefined) => (byModules ? (f?.modules ?? 0) : (f?.enrolledTenths ?? 0));
  const scale = Math.max(
    1,
    ...r.epochs.map((e) => size(e.figures)),
    ...(byModules ? [] : r.epochs.map((e) => e.target?.maxTenths ?? 0)),
  );
  return r.epochs.map((e) => {
    const f = e.figures;
    const n = e.epoch?.number ?? 0;
    const name = i18n.t('reports.epoch', { n });
    const none = { n, name, value: '–', hasBar: false, track: 0, fill: 0, tick: undefined };
    if (!e.hasReport) return { ...none, sub: i18n.t('reports.year.none') };
    if (!f || e.state === ReportState.REPORT_STATE_EMPTY)
      return { ...none, sub: i18n.t(enrolmentAhead(e.epoch, r.asOf) ? 'reports.year.closed' : 'reports.year.empty') };
    // The epoch runs or is over, and she holds no module in it.
    if (f.modules === 0) return { ...none, sub: i18n.t('reports.modules.none') };
    const bar = {
      n,
      name,
      hasBar: true,
      track: share(size(f), scale),
      fill: byModules ? share(f.completedModules, f.modules) : share(f.completedTenths, f.enrolledTenths),
      tick: !byModules && e.target ? share(e.target.minTenths, scale) : undefined,
    };
    if (e.state === ReportState.REPORT_STATE_PLANNED)
      return {
        ...bar,
        fill: 0,
        sub: i18n.t('reports.year.planned', { modules: moduleCount(i18n, f.modules) }),
        value: f.byModules ? moduleCount(i18n, f.modules) : `${ws(i18n, f.enrolledTenths)} ${i18n.t('reports.col.ws')}`,
      };
    return {
      ...bar,
      sub:
        e.state === ReportState.REPORT_STATE_RUNNING
          ? f.openModules
            ? counted(i18n, 'reports.year.running', f.openModules)
            : i18n.t('reports.year.running.none')
          : ofModules(i18n, f),
      value: amount(i18n, f),
    };
  });
}

/** A module of the year's list with its hours in the column of its status. */
export interface YearRow {
  title: string;
  subject: string;
  done: string;
  upgrade: string;
  attended: string;
  not: string;
}

function column(status: CompletionStatus): keyof Pick<YearRow, 'done' | 'upgrade' | 'attended' | 'not'> {
  switch (status) {
    case CompletionStatus.COMPLETION_STATUS_COMPLETED:
      return 'done';
    case CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE:
      return 'upgrade';
    case CompletionStatus.COMPLETION_STATUS_ATTENDED:
      return 'attended';
    default:
      return 'not';
  }
}

/** The list of one epoch of the year. */
export interface YearList {
  n: number;
  title: string;
  meta: string;
  planned: boolean;
  rows: YearRow[];
  sum: Omit<YearRow, 'title' | 'subject'>;
  percent: string;
  percentText: string;
  uncounted: { title: string; chip: string }[];
}

export function shareText(i18n: I18n, f: ReportFigures): string {
  if (f.modules === 0) return i18n.t('reports.modules.none');
  return f.byModules
    ? i18n.t('reports.year.share.modules', { done: f.completedModules, all: f.modules })
    : i18n.t('reports.year.share.ws', { done: ws(i18n, f.completedTenths), all: ws(i18n, f.enrolledTenths) });
}

export function yearLists(
  i18n: I18n,
  r: YearReport,
  uncounted: (e: YearEpoch) => { title: string; chip: string }[],
): YearList[] {
  return r.epochs
    .filter((e) => e.hasReport && e.figures && e.state !== ReportState.REPORT_STATE_EMPTY)
    .map((e) => {
      const f = e.figures!;
      const planned = e.state === ReportState.REPORT_STATE_PLANNED;
      const sums = { done: 0, upgrade: 0, attended: 0, not: 0 };
      const cell = (m: ReportModule) => {
        const text = m.workloadTenths ? ws(i18n, m.workloadTenths) : i18n.t('reports.nohours');
        if (planned) return i18n.t('reports.year.cell.planned', { ws: text });
        const open =
          m.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED ||
          m.status === CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED;
        return open ? i18n.t('reports.year.cell.open', { ws: text }) : text;
      };
      const rows = e.modules.map((m) => {
        const at = column(planned ? CompletionStatus.COMPLETION_STATUS_UNSPECIFIED : m.status);
        sums[at] += f.byModules ? 1 : m.workloadTenths;
        const self = m.selfModuleId !== '';
        return {
          title: self ? i18n.t('reports.self.title', { title: m.title }) : m.title,
          subject: self ? i18n.t('reports.self.kind') : m.subjectName || i18n.t('reports.subject.none'),
          done: '',
          upgrade: '',
          attended: '',
          not: '',
          [at]: cell(m),
        };
      });
      const total = (n: number) => (f.byModules ? String(n) : ws(i18n, n));
      const n = e.epoch?.number ?? 0;
      return {
        n,
        title: i18n.t('reports.epoch', { n }),
        meta: planned
          ? i18n.t('reports.year.planned', { modules: moduleCount(i18n, f.modules) })
          : f.modules === 0
            ? i18n.t('reports.modules.none')
            : [`${f.percent} %`, f.byModules ? '' : ofModules(i18n, f), amount(i18n, f)].filter((p) => p).join(' · '),
        planned,
        rows,
        sum: {
          done: total(sums.done),
          upgrade: total(sums.upgrade),
          attended: total(sums.attended),
          not: total(sums.not),
        },
        percent: planned ? i18n.t('reports.status.planned') : f.modules === 0 ? '–' : `${f.percent} %`,
        percentText: planned
          ? i18n.t('reports.tile.starts', { day: date(e.epoch?.dates?.firstDay, true) })
          : shareText(i18n, f),
        uncounted: uncounted(e),
      };
    });
}
