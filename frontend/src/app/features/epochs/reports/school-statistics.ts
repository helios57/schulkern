import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { ReportChoice, ReportState, SchoolStatistics, Statistics } from '../../../../gen/schulkern/epochs/v1/reports';
import { foundIn } from './found';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n } from '../../../core/i18n/i18n';
import { gradeLabel } from '../../../core/people/labels';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { FeedbackTable } from './feedback-table';
import { PeriodBar } from './period-bar';
import { ReportFilterBar } from './report-filter';
import { ReportTiles } from './report-tiles';
import { yearLabel } from './report';
import { ReportsApi } from './reports.api';
import { feedbackRows, groupTiles, personRows, subjectRows } from './statistics';

/**
 * *Ganze Schule* (board CoachReports, slices 2G.6, 2G.7; REQ-CUST-ACAD-026; UJ-17.S56, S109, S151): the students of the site, the level, the coach
 * and the grades chosen, or the subjects, for an epoch or the school year, with the PDF of the view on the screen; the students whose level has feedback stand apart.
 */
@Component({
  selector: 'sk-school-statistics',
  imports: [Chip, FeedbackTable, Icon, PeopleSearch, PeriodBar, PrintButton, ReportFilterBar, ReportTiles, RouterLink],
  templateUrl: './school-statistics.html',
  host: { class: 'sk-vstack sk-cr-list' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SchoolStatisticsView {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReportsApi);
  protected readonly data = signal<SchoolStatistics | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly search = new ListSearch();
  /** The view the person asked for last; `year` is the one on the screen, which changes together with the figures. */
  private readonly wantYear = signal(false);
  protected readonly year = computed(() => !!this.data()?.period && !this.data()?.period?.epochId);
  protected readonly bySubject = signal(false);
  /** The grades of the figures on the screen; empty for all. */
  protected readonly grades = signal<readonly number[]>([]);
  /** The grades chosen last. */
  protected readonly wantGrades = signal<readonly number[]>([]);
  private readonly epoch = signal('');
  /** The choice the shown figures were asked for. */
  protected readonly asked = signal<ReportChoice | undefined>(undefined);
  /** "Schuljahr 2026/27", for the head of the page around it. */
  readonly yearText = computed(() => {
    const p = this.data()?.period;
    return p ? yearLabel(this.i18n, p.yearFirst, p.yearLast) : '';
  });
  /** Counts the requests, so a slow answer never replaces a newer one. */
  private turn = 0;
  /** The choice that went back to the figures on the screen, and the changes known then: no reason to load. */
  private settled: ReportChoice | undefined;
  private seen = -1;

  /** The view by subject lists nobody: there the figures are everybody's. */
  protected readonly statistics = computed(() => {
    const all = this.data()?.statistics;
    return this.bySubject() ? all : foundIn(all, this.search, this.year());
  });
  protected readonly size = (s: Statistics | undefined) => (s?.rows.length ?? 0) + (s?.feedback.length ?? 0);
  protected readonly epochId = computed(() => this.data()?.period?.epochId ?? '');
  protected readonly chips = computed(() =>
    (this.data()?.grades ?? []).map((g) => ({ g, label: gradeLabel(this.i18n, g), on: this.wantGrades().includes(g) })),
  );
  protected readonly tiles = computed(() => {
    const s = this.statistics();
    return s ? groupTiles(this.i18n, s, this.year(), true) : [];
  });
  protected readonly rows = computed(() => {
    const s = this.statistics();
    return s ? personRows(this.i18n, s, this.year()) : [];
  });
  protected readonly subjects = computed(() => subjectRows(this.i18n, this.data()?.subjects ?? []));
  protected readonly feedback = computed(() => feedbackRows(this.i18n, this.statistics()?.feedback ?? []));
  /** "13 Schülerinnen und Schüler · OS 7, OS 8 · dazu 2 mit Rückmeldung". */
  protected readonly count = computed(() => {
    const n = this.rows().length;
    return [
      this.i18n.t(n === 1 ? 'reports.school.count.one' : 'reports.school.count', { n }),
      this.grades()
        .map((g) => gradeLabel(this.i18n, g))
        .join(', '),
      this.feedback().length ? this.i18n.t('reports.stat.feedback', { n: this.feedback().length }) : '',
    ]
      .filter((p) => p)
      .join(' · ');
  });
  protected readonly printable = computed(() => {
    const s = this.statistics();
    return !!s && s.state !== ReportState.REPORT_STATE_PLANNED;
  });
  /** The search finds nobody: a file would be empty. The numbers per subject are searched by nobody. */
  protected readonly nobody = computed(
    () => !this.bySubject() && this.search.on() && this.rows().length + this.feedback().length === 0,
  );
  protected readonly pdf = (): Promise<ExportFile> =>
    this.api.schoolPdf(
      this.epochId(),
      this.year(),
      [...this.grades()],
      this.bySubject(),
      this.bySubject() ? undefined : this.search.printed([...this.rows(), ...this.feedback()].map((r) => r.id)),
    );

  constructor() {
    // An answer that comes after the view is gone changes no choice.
    inject(DestroyRef).onDestroy(() => this.turn++);
    effect(() => {
      const [changes, choice] = [this.api.changes(), this.api.choice()];
      const same = !!choice && choice === this.settled && changes === this.seen;
      [this.settled, this.seen] = [undefined, changes];
      if (!same) untracked(() => void this.load());
    });
  }

  protected showYear(year: boolean): void {
    this.wantYear.set(year);
    void this.load();
  }

  protected pickEpoch(id: string): void {
    this.epoch.set(id);
    void this.load();
  }

  protected pickGrade(g: number): void {
    this.wantGrades.update((list) =>
      list.includes(g) ? list.filter((x) => x !== g) : [...list, g].sort((a, b) => a - b),
    );
    void this.load();
  }

  protected allGrades(): void {
    this.wantGrades.set([]);
    void this.load();
  }

  private async load(): Promise<void> {
    const turn = ++this.turn;
    const [epoch, year, grades, asked] = [this.epoch(), this.wantYear(), this.wantGrades(), this.api.choice()];
    try {
      const answer = await this.api.school(year ? '' : epoch, year, [...grades]);
      if (turn !== this.turn) return;
      this.data.set(answer);
      this.asked.set(asked);
      this.grades.set(grades);
      this.failed.set(false);
      this.api.understood(answer.filter);
    } catch (e) {
      if (turn !== this.turn) return;
      console.warn('the statistics of the school did not load', e);
      this.failed.set(true);
      // The figures on the screen stay, and the choice goes back to them: the PDF is of what is shown.
      this.wantGrades.set(this.grades());
      this.wantYear.set(this.year());
      this.epoch.set(this.epochId() || epoch);
      this.settled = this.api.back(this.data()?.filter?.asked);
      if (this.settled) this.asked.set(this.settled);
    }
  }
}
