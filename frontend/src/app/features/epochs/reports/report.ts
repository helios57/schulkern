import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import {
  EpochReport,
  ReportFigures,
  ReportModule,
  ReportState,
  ReportTarget,
  SubjectFigures,
  SubjectGroup,
  TargetStanding,
  UncountedModule,
  UncountedReason,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';
import { kindName } from '../teacher/labels';
import { date } from '../teacher/offering-labels';

// What the page *Auswertung* writes about the figures of a report (board Reports; REQ-CUST-ACAD-019). The server computes every sum;
// this file only words them.

/** A status as the reports show it: word, tone of the chip and icon. */
export interface Look {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

export function lookOf(status: CompletionStatus, planned = false): Look {
  if (planned) return { key: 'reports.status.planned', tone: 'primary', icon: 'calendar' };
  switch (status) {
    case CompletionStatus.COMPLETION_STATUS_COMPLETED:
      return { key: 'reports.status.done', tone: 'ok', icon: 'check' };
    case CompletionStatus.COMPLETION_STATUS_COMPLETED_UPGRADE:
      return { key: 'reports.status.upgrade', tone: 'ok', icon: 'check' };
    case CompletionStatus.COMPLETION_STATUS_ATTENDED:
      return { key: 'reports.status.attended', tone: 'ok', icon: 'check' };
    case CompletionStatus.COMPLETION_STATUS_NOT_COMPLETED:
      return { key: 'reports.status.not', tone: 'danger', icon: 'close' };
    case CompletionStatus.COMPLETION_STATUS_WORK_MISSING:
      return { key: 'reports.status.missing', tone: 'warn', icon: 'alert' };
    default:
      return { key: 'reports.status.open', tone: 'neutral', icon: 'clock' };
  }
}

/** Tenths of a WS as the reader's language writes them: "20,5" ("20.5" in English). */
export function ws(i18n: I18n, tenths: number): string {
  const text = String(tenths / 10);
  return i18n.locale() === 'en' ? text : text.replace('.', ',');
}

/** "1,5 WS" with the unit of the reader's language. */
export function hours(i18n: I18n, tenths: number): string {
  return `${ws(i18n, tenths)} ${i18n.t('reports.col.ws')}`;
}

/** "22–24", or one value when both ends are the same. */
export function band(i18n: I18n, t: { minTenths: number; maxTenths: number }): string {
  return t.minTenths === t.maxTenths ? ws(i18n, t.minTenths) : `${ws(i18n, t.minTenths)}–${ws(i18n, t.maxTenths)}`;
}

/** "1 Modul", "13 Module". */
export function moduleCount(i18n: I18n, n: number): string {
  return i18n.t(n === 1 ? 'reports.modules.one' : 'reports.modules.many', { n });
}

/** "4 von 5 Modulen". */
export function ofModules(i18n: I18n, f: ReportFigures): string {
  if (f.modules === 0) return i18n.t('reports.modules.none');
  return i18n.t(f.modules === 1 ? 'reports.amount.module.one' : 'reports.amount.modules', {
    done: f.completedModules,
    all: f.modules,
  });
}

/** "19 von 20,5 WS", or "4 von 5 Modulen" when the figures count modules. */
export function amount(i18n: I18n, f: ReportFigures): string {
  return f.byModules
    ? ofModules(i18n, f)
    : i18n.t('reports.amount.ws', { done: ws(i18n, f.completedTenths), all: ws(i18n, f.enrolledTenths) });
}

/** One figure tile. */
export interface Tile {
  key: 'enrolled' | 'completed' | 'modules' | 'share' | 'target' | 'average';
  label: string;
  value: string;
  unit: string;
  text: string;
  standing: TargetStanding;
}

/** A tile without a target. */
export function plainTile(key: Tile['key'], label: string, value: string, unit: string, text: string): Tile {
  return { key, label, value, unit, text, standing: TargetStanding.TARGET_STANDING_UNSPECIFIED };
}

/** What is missing beside the completed hours or modules: "1,5 WS noch offen · 2 WS nicht abgeschlossen", or that everything is done. */
export function remaining(i18n: I18n, f: ReportFigures): string {
  const parts = f.byModules
    ? [
        f.openModules ? counted(i18n, 'reports.rest.open', f.openModules) : '',
        f.notCompletedModules ? counted(i18n, 'reports.rest.not', f.notCompletedModules) : '',
      ]
    : [
        f.openTenths ? i18n.t('reports.rest.open', { n: hours(i18n, f.openTenths) }) : '',
        f.notCompletedTenths ? i18n.t('reports.rest.not', { n: hours(i18n, f.notCompletedTenths) }) : '',
      ];
  const text = parts.filter((p) => p).join(' · ');
  if (text) return text;
  return f.modules > 0 && f.completedModules === f.modules ? i18n.t('reports.rest.none') : '–';
}

/** The tile of the target. `planned` holds the hours of a plan whose epoch has not started; `own` addresses the student herself. */
export function targetTile(i18n: I18n, t: ReportTarget, planned: number | undefined, own: boolean): Tile {
  let text = i18n.t('reports.target.later');
  if (t.standing === TargetStanding.TARGET_STANDING_REACHED)
    text =
      planned === undefined
        ? i18n.t('reports.target.reached')
        : i18n.t('reports.target.planned', { n: ws(i18n, planned) });
  if (t.standing === TargetStanding.TARGET_STANDING_UNDER)
    text = i18n.t(own ? 'reports.target.missing.own' : 'reports.target.missing', { n: ws(i18n, t.missingTenths) });
  return {
    key: 'target',
    label: i18n.t('reports.tile.target'),
    value: band(i18n, t),
    unit: i18n.t('reports.col.ws'),
    text: t.individual ? `${i18n.t('reports.target.individual')} · ${text}` : text,
    standing: t.standing,
  };
}

/** The tiles of an epoch: hours enrolled and completed, modules and the target; without weekly hours modules, completed and the share. */
export function epochTiles(i18n: I18n, r: EpochReport, own: boolean): Tile[] {
  const f = r.figures!;
  const planned = r.state === ReportState.REPORT_STATE_PLANNED;
  const starts = i18n.t('reports.tile.starts', { day: date(r.epoch?.dates?.firstDay, true) });
  const closing = i18n.t('reports.tile.closing', {
    from: date(r.epoch?.dates?.closingFirstDay, false),
    to: date(r.epoch?.dates?.closingLastDay, true),
  });
  const of = i18n.t('reports.tile.of', { n: f.modules });
  const enrolled = i18n.t('reports.tile.enrolled');
  const completed = i18n.t('reports.tile.completed');
  if (f.byModules) {
    const share = i18n.t('reports.tile.share');
    const unit = i18n.t(f.modules === 1 ? 'reports.unit.module' : 'reports.unit.modules');
    return [
      plainTile('enrolled', enrolled, String(f.modules), unit, i18n.t('reports.tile.nohours')),
      planned
        ? plainTile('completed', completed, '–', '', starts)
        : plainTile('completed', completed, String(f.completedModules), of, remaining(i18n, f)),
      planned
        ? plainTile('share', share, '–', '', closing)
        : plainTile('share', share, `${f.percent} %`, '', i18n.t('reports.tile.share.text')),
    ];
  }
  const modules = i18n.t('reports.tile.modules');
  const unit = i18n.t('reports.col.ws');
  return [
    plainTile('enrolled', enrolled, ws(i18n, f.enrolledTenths), unit, moduleCount(i18n, f.modules)),
    planned
      ? plainTile('completed', completed, '–', '', starts)
      : plainTile('completed', completed, ws(i18n, f.completedTenths), unit, remaining(i18n, f)),
    planned
      ? plainTile('modules', modules, String(f.modules), i18n.t('reports.unit.planned'), closing)
      : plainTile('modules', modules, String(f.completedModules), of, modulesText(i18n, f)),
    ...(r.target ? [targetTile(i18n, r.target, planned ? f.enrolledTenths : undefined, own)] : []),
  ];
}

export function modulesText(i18n: I18n, f: ReportFigures): string {
  return f.openModules
    ? counted(i18n, 'reports.tile.modules.open', f.openModules)
    : i18n.t('reports.tile.modules.done');
}

/** One bar of a summary: the track is the share of the longest one, the fill the share completed of its own. */
export interface Bar {
  name: string;
  value: string;
  track: number;
  fill: number;
  /** The colour of the subject, 0 for none. */
  colour: number;
}

const oneDecimal = (part: number, whole: number) => (whole > 0 ? Math.round((1000 * part) / whole) / 10 : 0);

export function subjectName(i18n: I18n, s: SubjectFigures): string {
  switch (s.group) {
    case SubjectGroup.SUBJECT_GROUP_NONE:
      return i18n.t('reports.subject.none');
    case SubjectGroup.SUBJECT_GROUP_SELF:
      return i18n.t('reports.subject.self');
    default:
      return s.name;
  }
}

/** The bars by subject. `byModules` is the basis of the whole report: a subject without hours in a report with hours reads *0 von 0 WS*. */
export function subjectBars(i18n: I18n, list: readonly SubjectFigures[], byModules: boolean, planned = false): Bar[] {
  const all = (f: ReportFigures) => (byModules ? f.modules : f.enrolledTenths);
  const longest = Math.max(1, ...list.map((s) => all(s.figures!)));
  return list.map((s) => {
    const f = { ...s.figures!, byModules };
    const whole = byModules ? moduleCount(i18n, f.modules) : hours(i18n, f.enrolledTenths);
    return {
      name: subjectName(i18n, s),
      value: planned ? whole : amount(i18n, f),
      track: oneDecimal(all(f), longest),
      fill: oneDecimal(byModules ? f.completedModules : f.completedTenths, all(f)),
      colour: s.colour,
    };
  });
}

/** A module of the list. */
export interface Row {
  id: string;
  title: string;
  teachers: string;
  subject: string;
  kind: string;
  self: boolean;
  ws: string;
  wsLong: string;
  look: Look;
  tests: string;
  tasks: string;
  comment: string;
}

const percent = (v: number | undefined) => (v === undefined ? '–' : `${v} %`);

export function rowOf(i18n: I18n, m: ReportModule, planned: boolean): Row {
  const self = m.selfModuleId !== '';
  return {
    id: m.enrolmentId || m.selfModuleId,
    title: self ? i18n.t('reports.self.title', { title: m.title }) : m.title,
    teachers: m.teachers,
    subject: self ? i18n.t('reports.self.kind') : m.subjectName || i18n.t('reports.subject.none'),
    kind: self ? i18n.t('reports.self.kind') : kindName(i18n, m.kind),
    self,
    ws: m.workloadTenths ? ws(i18n, m.workloadTenths) : '–',
    wsLong: m.workloadTenths ? hours(i18n, m.workloadTenths) : i18n.t('reports.nohours'),
    look: lookOf(m.status, planned),
    tests: percent(m.testsPercent),
    tasks: percent(m.assignmentsPercent),
    comment: m.comment || '–',
  };
}

/** A module under *Nicht gezählt*. */
export interface Uncounted {
  title: string;
  chip: string;
  icon: IconName;
  text: string;
}

export function uncountedOf(i18n: I18n, u: UncountedModule): Uncounted {
  switch (u.reason) {
    case UncountedReason.UNCOUNTED_REASON_WITHDRAWN: {
      const day = date(u.endedOn, true);
      return {
        title: u.title,
        chip:
          u.workloadTenths > 0
            ? i18n.t('reports.uncounted.withdrawn', { n: ws(i18n, u.workloadTenths) })
            : i18n.t('reports.uncounted.withdrawn.nohours'),
        icon: 'close',
        text: u.approvedByName
          ? i18n.t('reports.uncounted.withdrawn.approved', { day, name: u.approvedByName })
          : i18n.t('reports.uncounted.withdrawn.text', { day }),
      };
    }
    case UncountedReason.UNCOUNTED_REASON_EXCLUDED:
      return {
        title: u.title,
        chip: i18n.t('reports.uncounted.excluded'),
        icon: 'minus',
        text: i18n.t('reports.uncounted.excluded.text', { status: i18n.t(lookOf(u.status, false).key) }),
      };
    case UncountedReason.UNCOUNTED_REASON_TRIAL:
      return {
        title: u.title,
        chip: i18n.t('reports.uncounted.trial'),
        icon: 'search',
        text: i18n.t('reports.uncounted.trial.text'),
      };
    default:
      return {
        title: u.title,
        chip: i18n.t('reports.uncounted.study'),
        icon: 'clock',
        text: i18n.t('reports.uncounted.study.text'),
      };
  }
}

/** "Schuljahr 2026/27". */
export function yearLabel(i18n: I18n, first: { year: number } | undefined, last: { year: number } | undefined): string {
  if (!first || !last) return '';
  return i18n.t('reports.year', { year: `${first.year}/${String(last.year).slice(-2)}` });
}

/** Whether the enrolment of an epoch begins only after the day of the figures, or has no first day yet. */
export function enrolmentAhead(e: Epoch | undefined, asOf: LocalDate | undefined): boolean {
  const number = (d: LocalDate | undefined) => (d ? d.year * 10000 + d.month * 100 + d.day : 0);
  return !e?.enrolmentFrom || number(e.enrolmentFrom) > number(asOf);
}

/** The texts with a number that have a singular of their own, under `<key>.one`. */
export type Counted =
  | 'reports.rest.not'
  | 'reports.rest.open'
  | 'reports.stat.coach'
  | 'reports.stat.open'
  | 'reports.stat.opens'
  | 'reports.stat.over'
  | 'reports.stat.prelim.epoch'
  | 'reports.tile.modules.open'
  | 'reports.year.running';

/** "1 Abschluss offen", "3 Abschlüsse offen". */
export function counted(i18n: I18n, key: Counted, n: number, params: Record<string, string | number> = {}): string {
  return i18n.t(n === 1 ? `${key}.one` : key, { ...params, n });
}
