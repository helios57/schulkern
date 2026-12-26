import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { CompletionStatus } from '../../../../gen/schulkern/epochs/v1/completions';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { GetEpochReportResponse, ReportState, YearReport } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { chosenChild } from '../../../core/shell/children-event';
import { PeopleApi } from '../../../core/people/people.api';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { PrintButton } from '../exports/print-button';
import { PlanApi } from '../plan/plan.api';
import { date } from '../teacher/offering-labels';
import { enrolmentAhead, epochTiles, rowOf, subjectBars, uncountedOf, yearLabel } from './report';
import { ReportTiles } from './report-tiles';
import { ReportYear } from './report-year';
import { ReportsApi } from './reports.api';
import { hasStarted, span } from './year';

/** There is no report: her level has none, or she was not at the school in the epoch. */
function hasNoReport(error: unknown): boolean {
  return (
    isFeedbackLevel(error) ||
    (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION && error.message === 'not_enrolled')
  );
}

/** The level of the student has no completion sheets, so there is no report (REQ-CUST-ACAD-051). */
export function isFeedbackLevel(error: unknown): boolean {
  return (
    error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION && error.message === 'feedback_level'
  );
}

/**
 * *Auswertung* (board Reports, slices 2G.1 and 2G.2; REQ-CUST-ACAD-019; UJ-02.S8, S11, S12, E12, E13, E15, UJ-15.S17, S68, S69, E11, E13,
 * UJ-16.S22): the student under /plan/report, or a guardian for the child she looks at, and a teacher or the school admin read-only under
 * /reports/:student. It shows an epoch (hours enrolled and completed, the target, the sums by subject, every module with its status, and
 * what is not counted) or the school year, each as a PDF too. A completion a teacher saves appears live. A child whose level has no
 * completion sheets has no report.
 */
@Component({
  selector: 'sk-report-page',
  imports: [Chip, Icon, PrintButton, ReportTiles, ReportYear, RouterLink, BackLink],
  providers: [ReportsApi, PeopleApi],
  templateUrl: './report.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ReportsApi);
  private readonly people = inject(PeopleApi);
  private readonly session = inject(SessionStore);
  /** The family's plan pages, which know the children of a guardian; absent for the staff. */
  private readonly plan = inject(PlanApi, { optional: true });
  /** The student a teacher or the school admin reads; empty for the family. */
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  protected readonly staffOf = this.route.snapshot.paramMap.get('student') ?? '';
  protected readonly office = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected readonly data = signal<GetEpochReportResponse | undefined>(undefined);
  protected readonly year = signal<YearReport | undefined>(undefined);
  /** What is on the screen; it changes together with the figures, when the answer is there. */
  protected readonly view = signal<'epoch' | 'year'>('epoch');
  /** What the person asked for last. */
  protected readonly wanted = signal<'epoch' | 'year'>('epoch');
  protected readonly failed = signal(false);
  /** There is no report: for the student in no epoch, or not in the epoch that was picked. */
  protected readonly none = signal<'' | 'student' | 'epoch'>('');
  /** She was not at the school in that time, whatever her level is. */
  protected readonly away = signal(false);
  /** The epoch the person picked; empty for the one the report opens with. */
  protected readonly picked = signal('');
  /** The epoch without a report that is on the screen. */
  private readonly without = signal('');
  /** The student a teacher or the school admin reads, when there is no report that names her. */
  private readonly person = signal<{ firstName: string; name: string } | undefined>(undefined);
  /** Counts the requests, so a slow answer never replaces a newer one. */
  private turn = 0;

  protected readonly children = computed(() => this.plan?.children() ?? []);
  /** The student on the screen as the server takes her: empty for the caller herself. */
  protected readonly student = computed(() => this.staffOf || (this.plan?.child() ?? ''));
  /** The child a guardian looks at. */
  protected readonly child = computed(() => this.children().find((c) => c.studentId === this.student()));
  /** The person of the report, as it was answered last. */
  private readonly who = computed(() => (this.view() === 'year' ? this.year() : this.data()?.report));
  /** The first name of the student when it is not the reader; empty for her own report. */
  protected readonly first = computed(
    () => this.child()?.firstName ?? (this.staffOf ? (this.who()?.firstName ?? this.person()?.firstName ?? '') : ''),
  );
  protected readonly name = computed(() => this.who()?.name ?? this.person()?.name ?? '');
  protected readonly title = computed(() => {
    if (this.child() || this.staffOf)
      return this.first() ? this.i18n.t('reports.title.child', { first: this.first() }) : '';
    // Whose report it is stands only once the children of a guardian are known.
    return this.who() || this.none() || this.failed() ? this.i18n.t('reports.title.own') : '';
  });
  protected readonly over = computed(() => {
    const w = this.who();
    if (!w || this.none() === 'student') return '';
    const y = this.year();
    const d = this.data();
    return [
      this.view() === 'year'
        ? yearLabel(this.i18n, y?.yearFirst, y?.yearLast)
        : yearLabel(this.i18n, d?.yearFirst, d?.yearLast),
      this.first() ? w.name : '',
      w.className,
      w.coachName ? this.i18n.t('reports.coach', { name: w.coachName }) : '',
    ]
      .filter((p) => p)
      .join(' · ');
  });

  protected readonly report = computed(() => (this.none() || this.view() === 'year' ? undefined : this.data()?.report));
  protected readonly yearShown = computed(() => (this.view() === 'year' && !this.none() ? this.year() : undefined));
  protected readonly epochs = computed(() => (this.none() === 'student' ? [] : (this.data()?.epochs ?? [])));
  /** The ID of the epoch on the screen. */
  protected readonly shown = computed(() => this.without() || (this.data()?.report?.epoch?.id ?? ''));
  protected readonly period = computed(() => {
    const y = this.yearShown();
    if (y) return yearLabel(this.i18n, y.yearFirst, y.yearLast);
    const e = this.epochs().find((x) => x.id === this.shown());
    return e
      ? this.i18n.t('reports.period', {
          n: e.number,
          from: date(e.dates?.firstDay, false),
          to: date(e.dates?.lastDay, true),
        })
      : '';
  });
  protected readonly state = computed(() => this.report()?.state);
  protected readonly isEmpty = computed(() => this.state() === ReportState.REPORT_STATE_EMPTY);
  protected readonly isPlanned = computed(() => this.state() === ReportState.REPORT_STATE_PLANNED);
  protected readonly ended = computed(() =>
    this.yearShown() ? this.yearShown()!.complete : this.state() === ReportState.REPORT_STATE_ENDED,
  );
  /** The day of preliminary figures; empty for final ones. */
  protected readonly preliminary = computed(() => {
    const y = this.yearShown();
    if (y) return y.complete ? '' : date(y.asOf, true);
    return this.state() === ReportState.REPORT_STATE_RUNNING ? date(this.report()?.asOf, true) : '';
  });
  /** What the preliminary figures still wait for. */
  protected readonly preliminaryText = computed(() => {
    const y = this.yearShown();
    if (y) return this.i18n.t('reports.prelim.year', { span: span(this.i18n, y) });
    const r = this.report();
    const open = (r?.modules ?? [])
      .filter((m) => m.status === CompletionStatus.COMPLETION_STATUS_UNSPECIFIED)
      .map((m) => m.title);
    const at = { n: r?.epoch?.number ?? 0, day: date(r?.epoch?.dates?.lastDay, true) };
    if (!r?.modules.length) return this.i18n.t('reports.prelim.empty', at);
    if (open.length === 0) return this.i18n.t('reports.prelim.none', at);
    return this.i18n.t(open.length === 1 ? 'reports.prelim.open.one' : 'reports.prelim.open', {
      ...at,
      open: open.length,
      titles: open.join(', '),
    });
  });
  protected readonly plannedText = computed(() => {
    const e = this.report()?.epoch;
    return this.i18n.t('reports.planned.note', {
      n: e?.number ?? 0,
      start: date(e?.dates?.firstDay, true),
      from: date(e?.dates?.closingFirstDay, false),
      to: date(e?.dates?.closingLastDay, true),
    });
  });
  /** The epoch without a module: its enrolment has not begun, or the student has not chosen yet. */
  protected readonly notOpen = computed(() => enrolmentAhead(this.report()?.epoch, this.report()?.asOf));
  protected readonly emptyFrom = computed(() =>
    this.notOpen() ? date(this.report()?.epoch?.enrolmentFrom, true) : '',
  );
  /** The epoch has started: a remark may stand on its report. */
  protected readonly started = computed(
    () => this.state() === ReportState.REPORT_STATE_RUNNING || this.state() === ReportState.REPORT_STATE_ENDED,
  );
  protected readonly remarkBy = computed(() => {
    const r = this.report()?.remark;
    return [r?.byName ?? '', date(r?.writtenOn, true)].filter((p) => p).join(' · ');
  });
  /** The PDF exists for what has started, also while it is preliminary. */
  protected readonly printable = computed(() => {
    const y = this.yearShown();
    if (y) return y.epochs.some(hasStarted);
    return this.started();
  });
  protected readonly byModules = computed(() => !!this.report()?.figures?.byModules);
  protected readonly tiles = computed(() => {
    const r = this.report();
    return r ? epochTiles(this.i18n, r, !this.first()) : [];
  });
  protected readonly subjects = computed(() =>
    subjectBars(this.i18n, this.report()?.subjects ?? [], this.byModules(), this.isPlanned()),
  );
  protected readonly rows = computed(() =>
    (this.report()?.modules ?? []).map((m) => rowOf(this.i18n, m, this.isPlanned())),
  );
  protected readonly selves = computed(() => this.rows().filter((r) => r.self));
  protected readonly uncounted = computed(() => (this.report()?.uncounted ?? []).map((u) => uncountedOf(this.i18n, u)));

  constructor() {
    const query = this.route.snapshot.queryParamMap;
    const student = query.get('student') ?? '';
    if (student) this.plan?.child.set(student);
    this.picked.set(query.get('epoch') ?? '');
    if (query.get('view') === 'year') {
      this.view.set('year');
      this.wanted.set('year');
    }
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected show(view: 'epoch' | 'year'): void {
    if (view === this.wanted()) return;
    this.wanted.set(view);
    void this.load();
  }

  protected pickEpoch(id: string): void {
    this.picked.set(id);
    void this.load();
  }

  protected selectChild(studentId: string): void {
    if (studentId === this.student()) return;
    this.plan?.child.set(studentId);
    chosenChild(this.router, this.route, studentId);
    this.picked.set('');
    this.without.set('');
    this.data.set(undefined);
    this.year.set(undefined);
    this.none.set('');
    void this.load();
  }

  /** The report on the screen as a PDF. */
  protected readonly pdf = (): Promise<ExportFile> =>
    this.view() === 'year'
      ? this.api.yearPdf(this.student(), this.year()?.yearId ?? '')
      : this.api.epochPdf(this.student(), this.shown());

  private async load(): Promise<void> {
    const turn = ++this.turn;
    const [view, picked] = [this.wanted(), this.picked()];
    try {
      await this.plan?.ensureChildren();
      if (view === 'year') {
        const answer = await this.api.year(this.student(), '');
        if (turn !== this.turn) return;
        this.year.set(answer);
      } else {
        const answer = await this.api.epoch(this.student(), picked);
        if (turn !== this.turn) return;
        this.data.set(answer);
      }
      this.view.set(view);
      this.without.set('');
      this.none.set('');
      this.failed.set(false);
    } catch (e) {
      if (turn !== this.turn) return;
      if (!hasNoReport(e)) {
        console.warn('the report did not load', e);
        // The screen keeps what it shows, and so do the buttons.
        this.failed.set(true);
        this.wanted.set(this.view());
        this.picked.set(this.shown());
        return;
      }
      if (this.staffOf && !this.who()) await this.readPerson();
      if (turn !== this.turn) return;
      this.failed.set(false);
      this.view.set(view);
      this.away.set(!isFeedbackLevel(e));
      // With the epochs at hand only the picked one has no report; else the student has none at all.
      const one = view === 'epoch' && !!picked && !!this.data();
      this.without.set(one ? picked : '');
      this.none.set(one ? 'epoch' : 'student');
    }
  }

  /** Whom the staff looks at, when no report names her. */
  private async readPerson(): Promise<void> {
    try {
      const p = await this.people.person(this.staffOf);
      if (p) this.person.set({ firstName: p.firstName, name: `${p.firstName} ${p.lastName}` });
    } catch (e) {
      console.warn('the name of the student did not load', e);
    }
  }
}
