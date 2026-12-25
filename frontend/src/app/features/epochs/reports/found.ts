import {
  ReportState,
  Statistics,
  StatisticsRow,
  StatisticsSummary,
  TargetStanding,
} from '../../../../gen/schulkern/epochs/v1/reports';
import type { ListSearch } from '../../../core/lists/search';

/** Rounded as the server does it: half goes up. */
const rounded = (sum: number, n: number) => Math.floor((2 * sum + n) / (2 * n));

/**
 * Adds up the rows of a group as the server does (summarize in backend/internal/domain/epochs/reports/statistics.go): the averages of an epoch run over the
 * students with weekly hours, those of a year over the ones with an epoch in their average.
 */
export function summarize(rows: readonly StatisticsRow[], year: boolean, state: ReportState): StatisticsSummary {
  const out = StatisticsSummary.fromPartial({ students: rows.length });
  let [done, enrolled, n] = [0, 0, 0];
  let recorded = state === ReportState.REPORT_STATE_ENDED;
  for (const r of rows) {
    const f = r.figures!;
    if (!f.byModules) {
      out.withHours++;
      if (!year || r.averagedEpochs > 0) {
        n++;
        done += r.averageCompletedTenths;
        enrolled += r.averageEnrolledTenths;
      }
      recorded ||= f.completedModules + f.notCompletedModules > 0;
    }
    out.openModules += f.openModules;
    if (f.notCompletedModules > 0) {
      out.notCompletedModules += f.notCompletedModules;
      out.notCompletedStudents++;
    }
    const planned = !year && state === ReportState.REPORT_STATE_PLANNED;
    if (planned || !r.target || r.target.standing === TargetStanding.TARGET_STANDING_OPEN) continue;
    out.judged++;
    if (r.target.standing === TargetStanding.TARGET_STANDING_UNDER) out.belowTarget.push(r.name);
  }
  if (n > 0) {
    out.averageCompletedTenths = rounded(done, n);
    out.averageEnrolledTenths = rounded(enrolled, n);
    if (year || recorded) out.averaged = n;
  }
  return out;
}

/** The figures of those whom the search finds, by name, class or coach, with their own sums (REQ-CUST-GOV-078). */
export function foundIn(s: Statistics | undefined, search: ListSearch, year: boolean): Statistics | undefined {
  if (!s || !search.on()) return s;
  const texts = (r: { name: string; className: string; coachName: string }) => [r.name, r.className, r.coachName];
  const rows = [...search.find(s.rows, texts)];
  return { ...s, rows, feedback: [...search.find(s.feedback, texts)], summary: summarize(rows, year, s.state) };
}
