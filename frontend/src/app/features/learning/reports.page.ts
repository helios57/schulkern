import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  ListYearReportsResponse,
  YearReportRow,
  YearReportScope,
} from '../../../gen/schulkern/learning/v1/year_report';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { gradeText, numericDate, value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { scopeText, stageName } from './labels';
import { LearningApi } from './learning.api';
import { queryParam } from './params';
import { PrintCard } from './print-card';
import { ReportTabs } from './report-tabs';

/**
 * *Berichte* of the team and *Jahresberichte* of the office (board YearReports; slice 6B.2; UJ-02.S82): the reports of the school year with how
 * much of each is written, filtered by site, template and class. The filters stand in the address; the list follows live.
 */
@Component({
  selector: 'sk-yr-reports-page',
  imports: [BackLink, Button, Chip, Icon, PeopleSearch, PrintCard, ReportTabs, RouterLink],
  templateUrl: './reports.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly router = inject(Router);
  private readonly session = inject(SessionStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);
  protected readonly value = value;

  /** The query parameters: the filters. */
  readonly site = queryParam('site');
  readonly template = queryParam('template');
  readonly class = queryParam('class');
  /** The query parameter: an earlier school year. */
  readonly year = queryParam('year');

  protected readonly data = signal<ListYearReportsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly rows = computed(() =>
    (this.data()?.reports ?? []).filter(
      (r) =>
        (!this.site() || r.siteId === this.site()) &&
        (!this.template() || r.templateId === this.template()) &&
        (!this.class() || r.classId === this.class()),
    ),
  );
  /** The query parameter: only the reports of one stage. */
  readonly stage = queryParam('stage');
  /** Whoever left stands apart and in no stage. */
  protected readonly search = new ListSearch();
  private readonly found = computed(() => this.search.find(this.rows(), (r) => [r.name, r.coachName, this.who(r)]));
  protected readonly missing = computed(() => this.search.find(this.data()?.missing ?? [], (m) => [m.name]));
  protected readonly gone = computed(() => this.found().filter((r) => r.leftOn));
  private readonly present = computed(() => this.found().filter((r) => !r.leftOn));
  /** The reports with a stage: not those in which she has only fields of her own. */
  protected readonly staged = computed(() => this.present().filter((r) => r.stage));
  protected readonly shown = computed(() =>
    this.present().filter((r) => !this.stage() || `${r.stage}` === this.stage()),
  );
  /** The secretary reads of a draft only its stage. */
  protected readonly withStages = computed(() => this.staged().length > 0 && (!this.office() || this.admin()));
  protected readonly noCoach = computed(() => this.present().filter((r) => r.noCoach && !r.finished));
  /** The four stages with how many reports are in each. Names and days are those of the template when all reports have the same one. */
  protected readonly stages = computed(() => {
    const templates = new Set(this.staged().map((r) => r.templateId));
    const one = templates.size === 1 ? this.data()?.templates.find((t) => templates.has(t.templateId)) : undefined;
    return [1, 2, 3, 4]
      .map((stage) => {
        const s = one?.stages.find((x) => x.stage === stage);
        return {
          stage,
          name: stageName(this.i18n, stage, s?.name),
          day: s?.dueOn ? this.i18n.t('learning.stage.day', { date: numericDate(s.dueOn) }) : '',
          count: this.staged().filter((r) => r.stage === stage).length,
          used: s?.used !== false,
        };
      })
      .filter((s) => s.used || s.count > 0);
  });

  protected stageOf(r: YearReportRow): string {
    const t = this.data()?.templates.find((x) => x.templateId === r.templateId);
    return stageName(this.i18n, r.stage, t?.stages.find((s) => s.stage === r.stage)?.name);
  }

  /** What the office prints: the reports of the filters. */
  protected readonly choice = computed(() => ({
    academicYearId: this.data()?.academicYearId ?? '',
    siteId: this.site(),
    classId: this.class(),
    templateId: this.template(),
  }));
  /** The templates whose reports are not open yet. */
  protected readonly waiting = computed(() => this.data()?.templates.filter((t) => t.opensOn) ?? []);

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.reports();
      this.api.modules();
      this.session.view();
      this.year();
      untracked(() => void this.load());
    });
  }

  private loading = false;
  private again = false;

  /** One load at a time: while many people write, the events ask for one more, not for one each. */
  protected async load(): Promise<void> {
    if (this.loading) {
      this.again = true;
      return;
    }
    this.loading = true;
    do {
      this.again = false;
      try {
        this.data.set(await this.api.list(this.session.view(), this.year()));
        this.failed.set(false);
        this.backToRow();
      } catch (error) {
        console.warn('the reports did not load', error);
        this.failed.set(true);
      }
    } while (this.again);
    this.loading = false;
  }

  /** Coming back from a report the list stands where it was left: at the row of the child, with the focus on it. */
  private backToRow(): void {
    const id = this.api.opened;
    if (!id) return;
    this.api.opened = '';
    afterNextRender(
      () => {
        const row = this.host.querySelector<HTMLElement>(`[data-student="${id}"]`);
        row?.scrollIntoView({ block: 'center' });
        row?.querySelector<HTMLElement>('a')?.focus({ preventScroll: true });
      },
      { injector: this.injector },
    );
  }

  protected opens(r: YearReportRow): string {
    return numericDate(r.opensOn);
  }

  protected scope(t: YearReportScope): string {
    return scopeText(this.i18n, t);
  }

  protected date(t: YearReportScope): string {
    return numericDate(t.opensOn);
  }

  protected left(r: YearReportRow): string {
    return numericDate(r.leftOn);
  }

  protected who(r: YearReportRow): string {
    const g = gradeText(r.grade);
    return `${this.i18n.t(g.key, g.params)} · ${r.className}`;
  }

  protected filter(name: 'site' | 'template' | 'class', event: Event): void {
    void this.router.navigate([], { queryParams: { [name]: value(event) || null }, queryParamsHandling: 'merge' });
  }

  /** Templates and classes belong to their school year: their filters go, the site stays. */
  protected chooseYear(event: Event): void {
    const queryParams = { year: value(event), template: null, class: null, stage: null };
    void this.router.navigate([], { queryParams, queryParamsHandling: 'merge' });
  }

  protected personLink(studentId: string): string[] {
    return ['/people', studentId];
  }
}
