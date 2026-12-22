import {
  FeedbackStatistics,
  ReportState,
  Statistics,
  StatisticsCoach,
  StatisticsRow,
  SubjectGroup,
  SubjectStatistics,
  TargetStanding,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { ChipTone } from '../../../ui/chip';
import type { IconName } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { band, counted, moduleCount, ofModules, plainTile, type Tile, ws } from './report';

// What the page *Auswertungen* writes about the figures of a group of students (board CoachReports, slice 2G.3; REQ-CUST-ACAD-019). The
// server computes every sum.

/** Where a student stands, as the chip of her row. */
export interface Stand {
  key: I18nKey;
  tone: ChipTone;
  icon: IconName;
}

export function standOf(r: StatisticsRow, state: ReportState): Stand {
  if (state === ReportState.REPORT_STATE_PLANNED)
    return { key: 'reports.state.planned', tone: 'primary', icon: 'calendar' };
  switch (r.target?.standing) {
    case TargetStanding.TARGET_STANDING_REACHED:
      return { key: 'reports.standing.reached', tone: 'ok', icon: 'check' };
    case TargetStanding.TARGET_STANDING_UNDER:
      return { key: 'reports.standing.under', tone: 'warn', icon: 'down' };
    case TargetStanding.TARGET_STANDING_OPEN:
      return { key: 'reports.standing.open', tone: 'neutral', icon: 'clock' };
    default:
      return { key: 'reports.standing.none', tone: 'neutral', icon: 'minus' };
  }
}

/** A row of the table *Coachees* or *Pro Person*. */
export interface PersonRow {
  id: string;
  name: string;
  className: string;
  coach: string;
  target: string;
  enrolled: string;
  completed: string;
  /** What stands beside the hours completed: "bisher", "Ø 21,6 pro Epoche", or the modules of a student without weekly hours. */
  beside: string;
  not: string;
  withdrawn: string;
  stand: Stand;
  /** The bar, in percent of the longest one; the tick is the lowest value of her target. */
  track: number;
  fill: number;
  tick: number | undefined;
}

const share = (part: number, whole: number) => (whole > 0 ? Math.round((1000 * part) / whole) / 10 : 0);

/** The rows of a group; `year` when the figures are those of a school year. */
export function personRows(i18n: I18n, s: Statistics, year: boolean): PersonRow[] {
  const planned = s.state === ReportState.REPORT_STATE_PLANNED;
  const longest = Math.max(1, ...s.rows.map((r) => Math.max(r.averageEnrolledTenths, r.target?.maxTenths ?? 0)));
  return s.rows.map((r) => {
    const f = r.figures!;
    const hours = !f.byModules;
    let beside = '';
    if (!hours) beside = planned ? moduleCount(i18n, f.modules) : ofModules(i18n, f);
    else if (year && r.averagedEpochs > 0)
      beside = i18n.t('reports.stat.average', { n: ws(i18n, r.averageCompletedTenths) });
    else if (s.state === ReportState.REPORT_STATE_RUNNING) beside = i18n.t('reports.stat.sofar');
    const not = [
      f.notCompletedModules ? moduleCount(i18n, f.notCompletedModules) : '–',
      f.openModules && !planned ? counted(i18n, 'reports.stat.open', f.openModules) : '',
    ];
    return {
      id: r.studentId,
      name: r.name,
      className: r.className,
      coach: r.coachName,
      target: hours && r.target ? `${band(i18n, r.target)} ${i18n.t('reports.col.ws')}` : '–',
      enrolled: hours ? ws(i18n, f.enrolledTenths) : '–',
      completed: hours && !planned ? ws(i18n, f.completedTenths) : '–',
      beside,
      not: not.filter((p) => p).join(' · '),
      withdrawn: r.withdrawn ? String(r.withdrawn) : '–',
      stand: standOf(r, s.state),
      track: hours ? share(r.averageEnrolledTenths, longest) : f.modules > 0 ? 100 : 0,
      fill: planned
        ? 0
        : hours
          ? share(r.averageCompletedTenths, r.averageEnrolledTenths)
          : share(f.completedModules, f.modules),
      tick: hours && r.target ? share(r.target.minTenths, longest) : undefined,
    };
  });
}

/** The tiles of a group. */
export function groupTiles(i18n: I18n, s: Statistics, year: boolean, school = false): Tile[] {
  const sum = s.summary;
  if (!sum || sum.students === 0) return [];
  const planned = s.state === ReportState.REPORT_STATE_PLANNED;
  const unit = i18n.t('reports.col.ws');
  const without = sum.students - sum.withHours;
  const who = [
    i18n.t('reports.stat.hours', { n: sum.withHours }),
    without ? i18n.t('reports.stat.nohours', { n: without }) : '',
    s.feedback.length ? i18n.t('reports.stat.feedback', { n: s.feedback.length }) : '',
  ];
  const average = i18n.t('reports.stat.enrolled', { n: ws(i18n, sum.averageEnrolledTenths) });
  // Nothing is over or recorded yet: no average, and not one of 0.
  const none = sum.averaged === 0;
  const running = s.state === ReportState.REPORT_STATE_RUNNING && !year;
  const people: I18nKey = school
    ? sum.notCompletedStudents === 1
      ? 'reports.stat.not.student'
      : 'reports.stat.not.students'
    : sum.notCompletedStudents === 1
      ? 'reports.stat.not.coachee'
      : 'reports.stat.not.coachees';
  return [
    plainTile(
      'enrolled',
      i18n.t(school ? 'reports.stat.tile.reports' : 'reports.stat.tile.coachees'),
      String(sum.students),
      '',
      who.filter((p) => p).join(' · '),
    ),
    planned
      ? plainTile(
          'average',
          i18n.t('reports.stat.tile.enrolled'),
          ws(i18n, sum.averageEnrolledTenths),
          unit,
          i18n.t('reports.stat.plan'),
        )
      : plainTile(
          'average',
          i18n.t(year ? 'reports.stat.tile.average' : 'reports.stat.tile.completed'),
          none ? '–' : ws(i18n, sum.averageCompletedTenths),
          none ? '' : unit,
          sum.withHours === 0
            ? i18n.t('reports.tile.nohours')
            : none && sum.averageEnrolledTenths === 0
              ? i18n.t('reports.stat.later')
              : running && !none
                ? `${i18n.t('reports.stat.sofar')} · ${average}`
                : average,
        ),
    sum.judged > 0
      ? plainTile(
          'target',
          i18n.t('reports.standing.under'),
          String(sum.belowTarget.length),
          i18n.t('reports.stat.oftarget', { n: sum.judged }),
          sum.belowTarget.join(', ') || i18n.t('reports.stat.allreached'),
        )
      : plainTile(
          'target',
          i18n.t('reports.standing.under'),
          '–',
          '',
          i18n.t(sum.withHours === 0 ? 'reports.tile.nohours' : 'reports.stat.later'),
        ),
    planned
      ? plainTile('modules', i18n.t('reports.stat.tile.not'), '–', '', i18n.t('reports.stat.later'))
      : plainTile(
          'modules',
          i18n.t('reports.stat.tile.not'),
          String(sum.notCompletedModules),
          '',
          [
            sum.notCompletedModules ? i18n.t(people, { n: sum.notCompletedStudents }) : '',
            sum.openModules ? counted(i18n, 'reports.stat.opens', sum.openModules) : '',
          ]
            .filter((p) => p)
            .join(' · ') ||
            i18n.t(s.rows.some((r) => r.figures?.modules) ? 'reports.rest.none' : 'reports.modules.none'),
        ),
  ];
}

/** A row of *Mit Rückmeldung*. */
export interface FeedbackRow {
  id: string;
  name: string;
  className: string;
  coach: string;
  offerings: string;
  written: string;
  complete: boolean;
}

export function feedbackRows(i18n: I18n, list: readonly FeedbackStatistics[]): FeedbackRow[] {
  return list.map((f) => ({
    id: f.studentId,
    name: f.name,
    className: f.className,
    coach: f.coachName,
    offerings: f.offerings ? String(f.offerings) : '–',
    written: f.offerings ? i18n.t('reports.stat.written', { n: f.written, all: f.offerings }) : '–',
    complete: f.offerings > 0 && f.written === f.offerings,
  }));
}

/** "Lukas Meier (10) · Vertretung bis 08.01.", "Petra Lang (11) · meine Coachees", "Lukas Meier (10 Coachees)". */
export function coachLabel(i18n: I18n, c: StatisticsCoach): string {
  if (c.deputyUntil)
    return i18n.t('reports.stat.coach.deputy', { name: c.name, n: c.coachees, day: date(c.deputyUntil, false) });
  return c.own
    ? i18n.t('reports.stat.coach.own', { name: c.name, n: c.coachees })
    : counted(i18n, 'reports.stat.coach', c.coachees, { name: c.name });
}

/** A row of *Pro Fach*. */
export interface SubjectRow {
  name: string;
  offerings: string;
  enrolments: string;
  completed: string;
  not: string;
  ws: string;
}

export function subjectRows(i18n: I18n, list: readonly SubjectStatistics[]): SubjectRow[] {
  return list.map((s) => {
    const f = s.figures!;
    const self = s.group === SubjectGroup.SUBJECT_GROUP_SELF;
    const none = s.group === SubjectGroup.SUBJECT_GROUP_NONE;
    return {
      name: self ? i18n.t('reports.subject.self') : none ? i18n.t('reports.subject.none') : s.name,
      offerings: self ? '–' : String(s.offerings),
      enrolments: String(f.modules),
      completed: String(f.completedModules),
      not: [String(f.notCompletedModules), f.openModules ? counted(i18n, 'reports.stat.open', f.openModules) : '']
        .filter((p) => p)
        .join(' · '),
      ws: f.enrolledTenths > 0 ? ws(i18n, f.completedTenths) : '–',
    };
  });
}
