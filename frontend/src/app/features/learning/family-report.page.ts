import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { FamilyYearReport, GetFinishedYearReportResponse } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { YearReportArticle } from './article';
import { reportName } from './labels';
import { LearningApi, refusalOf } from './learning.api';
import { queryParam, routeParam } from './params';

/**
 * A finished year report as the family reads it (board YearReportFamily; slice 6B.3; REQ-CUST-ACAD-075, REQ-CUST-SAFE-012; UJ-02.S94, E87, E88): the
 * text with its headings in the language of the report, the PDF, an earlier version and the reports of earlier years. Nothing says who
 * wrote what, and what she may not read is not mentioned.
 */
@Component({
  selector: 'sk-family-report-page',
  imports: [Button, Chip, Icon, RouterLink, YearReportArticle, BackLink],
  templateUrl: './family-report.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyReportPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);

  /** The route parameters. */
  readonly student = routeParam('student');
  readonly year = routeParam('year');
  /** The query parameter: an earlier version. */
  readonly version = queryParam('version');

  protected readonly report = signal<GetFinishedYearReportResponse | undefined>(undefined);
  protected readonly failed = signal<'' | 'load' | 'denied' | 'file'>('');
  protected readonly busy = signal(false);
  protected readonly own = computed(() => this.session.view() === Role.ROLE_STUDENT_OS);
  /** The other versions of this school year, and the last versions of the other years. */
  protected readonly versions = computed(() =>
    (this.report()?.others ?? []).filter((o) => o.academicYearId === this.report()?.report?.academicYearId),
  );
  protected readonly years = computed(() =>
    (this.report()?.others ?? []).filter(
      (o) => !o.earlier && o.academicYearId !== this.report()?.report?.academicYearId,
    ),
  );
  /** There is a report of a later school year. */
  protected readonly past = computed(() => {
    const mine = this.report()?.report?.yearName ?? '';
    return this.years().some((o) => o.yearName > mine);
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.reports();
      const [student, year, version] = [this.student(), this.year(), Number(this.version()) || 0];
      untracked(() => void this.load(student, year, version));
    });
  }

  private asked = 0;
  /** The address she reads: when it changes, the button she clicked is gone with the report it stood in. */
  private at = '';

  private async load(student: string, year: string, version: number): Promise<void> {
    const n = ++this.asked;
    const shown = this.report()?.report;
    if (shown && (shown.studentId !== student || shown.academicYearId !== year)) this.report.set(undefined);
    try {
      const answer = await this.api.finished(student, year, version);
      if (n !== this.asked) return;
      this.report.set(answer);
      this.failed.set('');
      const at = `${student} ${year} ${version}`;
      if (this.at && this.at !== at)
        afterNextRender(() => this.host.querySelector<HTMLElement>('[data-e2e="yf.title"]')?.focus(), {
          injector: this.injector,
        });
      this.at = at;
    } catch (error) {
      if (n !== this.asked) return;
      console.warn('the report did not load', error);
      const denied = refusalOf(error).code === GrpcStatus.PERMISSION_DENIED;
      // Her link to the child has ended: nothing of it stays on the screen.
      if (denied) this.report.set(undefined);
      this.failed.set(denied ? 'denied' : 'load');
    }
  }

  protected name(r: FamilyYearReport): string {
    return reportName(r);
  }
  protected date(r: FamilyYearReport): string {
    return numericDate(r.version?.finishedOn);
  }

  protected async pdf(): Promise<void> {
    if (this.busy()) return;
    const r = this.report()!.report!;
    this.busy.set(true);
    this.failed.set('');
    try {
      const file = await this.api.reportFile(r.studentId, r.academicYearId, r.version!.version, this.session.view());
      saveFile(this.document, file);
    } catch (error) {
      console.warn('the PDF did not load', error);
      this.failed.set('file');
    } finally {
      this.busy.set(false);
    }
  }
}
