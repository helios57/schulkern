import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { foundIn } from './found';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { focusAfterRender } from '../../../core/focus';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  GetCoachStatisticsResponse,
  ReportChoice,
  ReportState,
  Statistics,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { WayBack } from '../../../core/way-back';
import { SessionStore } from '../../../core/rpc/session.store';
import { Unsaved } from '../../../core/unsaved';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { CoacheeReport } from './coachee-report';
import { FeedbackTable } from './feedback-table';
import { PeriodBar } from './period-bar';
import { ReportFilterBar } from './report-filter';
import { counted, yearLabel } from './report';
import { ReportTiles } from './report-tiles';
import { ReportsApi } from './reports.api';
import { SchoolStatisticsView } from './school-statistics';
import { coachLabel, feedbackRows, groupTiles, personRows } from './statistics';

/**
 * *Auswertungen* (board CoachReports, slice 2G.3; REQ-CUST-ACAD-019; UJ-16.S15, S16, S19, S20, S76, S77, E9): a coach, the coach's deputy
 * during her period or the school admin sees one row per coachee for an epoch or the school year, who is below the target, the coachees
 * whose level has feedback apart from them, and for the coachee she opens, right below her row, the modules not completed and the remark on
 * her report (UJ-16.S88).
 */
@Component({
  selector: 'sk-coach-reports-page',
  imports: [
    Chip,
    CoacheeReport,
    FeedbackTable,
    Icon,
    PeopleSearch,
    PeriodBar,
    PrintButton,
    ReportFilterBar,
    ReportTiles,
    RouterLink,
    SchoolStatisticsView,
  ],
  providers: [ReportsApi],
  templateUrl: './coach-reports.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoachReportsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReportsApi);
  private readonly session = inject(SessionStore);
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected readonly data = signal<GetCoachStatisticsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly search = new ListSearch();
  /** The view the person asked for last; `year` is the one on the screen, which changes together with the figures. */
  private readonly wantYear = signal(false);
  protected readonly year = computed(() => !!this.data()?.period && !this.data()?.period?.epochId);
  /** *Ganze Schule* instead of the coachees (slice 2G.6). */
  protected readonly school = signal(false);
  private readonly coach = signal('');
  private readonly epoch = signal('');
  /** The coachee whose report is open right below her row. */
  protected readonly opened = signal('');
  private readonly panel = viewChild(CoacheeReport);
  private readonly whole = viewChild(SchoolStatisticsView);
  /** The choice the shown figures were asked for. */
  protected readonly asked = signal<ReportChoice | undefined>(undefined);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  private readonly unsaved = inject(Unsaved);
  /** The question whether an unsaved remark may go; it answers whoever asked. */
  protected readonly asking = signal<((leave: boolean) => void) | undefined>(undefined);
  /** Counts the requests, so a slow answer never replaces a newer one. */
  private turn = 0;
  /** The choice that went back to the figures on the screen, and the changes known then: no reason to load. */
  private settled: ReportChoice | undefined;
  private seen = -1;
  /** The request whose answer waits for the question about a typed remark; 0 for none. */
  private waiting = 0;
  /** Newer figures were not taken, because they would have closed a remark that is being typed. */
  private stale = false;
  protected readonly mayNarrow = (): Promise<boolean> => this.mayLeave();

  /** The figures of those whom the search finds. */
  protected readonly statistics = computed(() => foundIn(this.data()?.statistics, this.search, this.year()));
  protected readonly size = (s: Statistics | undefined) => (s?.rows.length ?? 0) + (s?.feedback.length ?? 0);
  protected readonly coaches = computed(() =>
    (this.data()?.coaches ?? []).map((c) => ({ id: c.userId, label: coachLabel(this.i18n, c) })),
  );
  /** The choice of a coach: for the school admin, and for a coach who stands in for another one. */
  protected readonly choosable = computed(() => this.admin() || this.coaches().length > 1);
  protected readonly coachId = computed(() => this.data()?.coach?.userId ?? '');
  protected readonly over = computed(() => {
    if (this.school()) return this.whole()?.yearText() ?? '';
    const d = this.data();
    if (!d) return '';
    return [
      yearLabel(this.i18n, d.period?.yearFirst, d.period?.yearLast),
      d.coach ? counted(this.i18n, 'reports.stat.over', d.coach.coachees, { name: d.coach.name }) : '',
    ]
      .filter((p) => p)
      .join(' · ');
  });
  protected readonly epochId = computed(() => this.data()?.period?.epochId ?? '');
  protected readonly planned = computed(() => this.statistics()?.state === ReportState.REPORT_STATE_PLANNED);
  protected readonly tiles = computed(() => {
    const s = this.statistics();
    return s ? groupTiles(this.i18n, s, this.year()) : [];
  });
  /** The coachees whom the search finds, and the one with an open remark: a search never takes away what is typed. */
  protected readonly rows = computed(() => {
    const [all, found] = [this.data()?.statistics, this.statistics()];
    if (!all || !found) return [];
    const stay = new Set(found.rows.map((r) => r.studentId));
    if (this.panel()?.holds()) stay.add(this.opened());
    return personRows(this.i18n, { ...all, rows: all.rows.filter((r) => stay.has(r.studentId)) }, this.year());
  });
  protected readonly feedback = computed(() => feedbackRows(this.i18n, this.statistics()?.feedback ?? []));
  /** The open coachee, while she is in the list. */
  protected readonly selected = computed(() => this.rows().find((r) => r.id === this.opened()));

  /** The PDFs exist for a period that has started, of a coach with coachees. */
  protected readonly printable = computed(
    () => !this.planned() && !!this.data()?.coach && this.size(this.statistics()) > 0,
  );
  private readonly printed = () => {
    const s = this.statistics();
    return this.search.printed([...(s?.rows ?? []), ...(s?.feedback ?? [])].map((r) => r.studentId));
  };
  /** The search finds nobody: a file would be empty. */
  protected readonly nobody = computed(() => this.search.on() && this.printed()?.ids.length === 0);
  protected readonly groupPdf = (): Promise<ExportFile> =>
    this.api.overviewPdf(this.coachId(), this.epochId(), this.year(), this.shown(), this.printed());
  protected readonly allPdf = (): Promise<ExportFile> =>
    this.api.allPdf(this.coachId(), this.epochId(), this.year(), this.shown(), this.printed());
  /** The choice of the figures on the screen: while a newer one waits for its answer or for the person, the PDFs are of these. */
  private readonly shown = () => this.data()?.filter?.asked ?? this.asked();

  constructor() {
    // Signing out and another view of the person ask too. Who leaves closes the coachee, so the guard of the route does not ask again.
    inject(DestroyRef).onDestroy(
      this.unsaved.watch(async () => {
        const go = await this.mayLeave();
        if (go) this.opened.set('');
        return go;
      }),
    );
    const query = inject(ActivatedRoute).snapshot.queryParamMap;
    this.epoch.set(query.get('epoch') ?? '');
    this.coach.set(query.get('coach') ?? '');
    this.opened.set(query.get('student') ?? '');
    this.school.set(query.get('view') === 'school');
    const wayBack = inject(WayBack);
    wayBack.keep('coachReports.coach', this.coach);
    wayBack.keep('coachReports.epoch', this.epoch);
    wayBack.keep('coachReports.year', this.wantYear);
    wayBack.keep('coachReports.school', this.school);
    // *Ganze Schule* has a load of its own; the coachees are read while they are shown, and again on the way back to them.
    effect(() => {
      const [changes, choice, school] = [this.api.changes(), this.api.choice(), this.school()];
      const same = !!choice && choice === this.settled && changes === this.seen;
      [this.settled, this.seen] = [undefined, changes];
      if (school) this.turn++;
      else if (!same) untracked(() => void this.load());
    });
  }

  /** Resolves to true when nothing typed is lost, or the person lets it go; the route asks too, before it is left. */
  mayLeave(): Promise<boolean> {
    // An open question ends in any case: this one takes its place, or nothing is unsaved any more.
    this.asking()?.(false);
    if (!this.opened() || this.unsaved.released || !this.panel()?.dirty()) return Promise.resolve(true);
    return new Promise((resolve) => {
      this.asking.set((leave) => {
        this.asking.set(undefined);
        if (leave) this.panel()?.discard();
        resolve(leave);
      });
      this.focusOn('[data-e2e="cr.ask.stay"]');
    });
  }

  private focusOn(selector: string): void {
    focusAfterRender(this.injector, this.host.nativeElement, selector);
  }

  protected async showYear(year: boolean): Promise<void> {
    if (year === this.wantYear() || !(await this.mayLeave())) return;
    this.wantYear.set(year);
    void this.load();
  }

  protected async pickEpoch(id: string): Promise<void> {
    if (id === (this.epoch() || this.epochId()) || !(await this.mayLeave())) return;
    this.epoch.set(id);
    void this.load();
  }

  protected async pickCoach(event: Event): Promise<void> {
    const coach = (event.target as HTMLSelectElement).value;
    if (!(await this.mayLeave())) return this.showCoach();
    this.coach.set(coach);
    this.opened.set('');
    void this.load();
  }

  /** The select stands on the coach whose table is shown; the browser moved it with the click. */
  private showCoach(): void {
    const select = this.host.nativeElement.querySelector<HTMLSelectElement>('[data-e2e="cr.coach"]');
    if (select) select.value = this.coachId();
  }

  protected async showSchool(school: boolean): Promise<void> {
    if (school === this.school() || !(await this.mayLeave())) return;
    this.school.set(school);
  }

  /** Opens a coachee below her row; the same one again, or an empty ID, closes her. The focus follows, and after closing it is on her row. */
  protected async open(wanted: string): Promise<void> {
    const before = this.opened();
    const id = wanted === before ? '' : wanted;
    if (!(await this.mayLeave())) return;
    this.opened.set(id);
    if (id) afterNextRender(() => this.panel()?.focus(), { injector: this.injector });
    else this.focusOn(`[data-student="${before}"]`);
    if (this.stale) void this.load();
  }

  private async load(): Promise<void> {
    const turn = ++this.turn;
    try {
      const year = this.wantYear();
      const asked = this.api.choice();
      const answer = await this.api.coach(this.coach(), year ? '' : this.epoch(), year);
      if (turn !== this.turn) return;
      this.withdraw();
      if (this.closes(answer)) {
        // A coachee who moved, a changed level, an epoch that began: what is typed is not lost with her row.
        const asks = this.mayLeave();
        this.waiting = turn;
        const go = await asks;
        if (this.waiting === turn) this.waiting = 0;
        if (turn !== this.turn) return;
        if (!go) {
          this.stale = true;
          return this.backToScreen();
        }
      }
      this.stale = false;
      this.data.set(answer);
      this.asked.set(asked);
      this.failed.set(false);
    } catch (e) {
      if (turn !== this.turn) return;
      console.warn('the statistics did not load', e);
      this.withdraw();
      this.backToScreen();
      this.failed.set(true);
    }
  }

  /** Takes back the question of an answer that a newer one has overtaken. */
  private withdraw(): void {
    if (this.waiting === 0) return;
    this.waiting = 0;
    this.asking()?.(false);
  }

  /** Whether the figures of an answer would close the panel in which a remark is being typed, or put another period in it. */
  private closes(answer: GetCoachStatisticsResponse): boolean {
    if (!this.opened() || !this.panel()?.dirty()) return false;
    return (
      (answer.period?.epochId ?? '') !== this.epochId() ||
      !answer.statistics?.rows.some((r) => r.studentId === this.opened())
    );
  }

  /** Everything chosen goes back to the figures on the screen: they stay, and the PDFs are of them. */
  private backToScreen(): void {
    this.wantYear.set(this.year());
    // The year has no epoch of its own: the one chosen for the view *Epoche* stays.
    this.epoch.set(this.epochId() || this.epoch());
    this.coach.set(this.coachId());
    this.showCoach();
    this.settled = this.api.back(this.data()?.filter?.asked);
    if (this.settled) this.asked.set(this.settled);
  }
}
