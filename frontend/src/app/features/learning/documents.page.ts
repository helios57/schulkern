import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { FamilyYearReport } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { reportName, versionText } from './labels';
import { LearningApi, ReaderOf } from './learning.api';
import { queryParam } from './params';

/**
 * *Dokumente* of a family (board Documents; slice 6B.3; REQ-CUST-ACAD-075; UJ-02.S94, E88): the finished reports of a child she may read today, the
 * newest first, an earlier version marked. A child without one has a kind word instead. It follows live; what is not there yet is not
 * mentioned.
 */
@Component({
  selector: 'sk-documents-page',
  imports: [Button, Chip, Icon, RouterLink, BackLink],
  templateUrl: './documents.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DocumentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);

  /** The query parameter: whose documents. */
  readonly student = queryParam('student');

  protected readonly all = signal<readonly FamilyYearReport[] | undefined>(undefined);
  protected readonly failed = signal<'' | 'load' | 'file'>('');
  protected readonly own = computed(() => this.session.view() === Role.ROLE_STUDENT_OS);
  /** Whose reports she reads, from her links: a child without a report is one of them, and is never taken for another. */
  protected readonly children = signal<readonly ReaderOf[]>([]);
  protected readonly child = computed(() =>
    this.student() ? this.children().find((c) => c.id === this.student()) : this.children()[0],
  );
  /** Her own ones, or those of the child. */
  protected readonly reports = computed(() =>
    (this.all() ?? []).filter((r) => this.own() || r.studentId === this.child()?.id),
  );
  /** The PDF that is loading. */
  protected readonly busy = signal('');

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.reports();
      untracked(() => void this.load());
    });
  }

  private asked = 0;

  private async load(): Promise<void> {
    const n = ++this.asked;
    try {
      const [answer, children] = await Promise.all([this.api.mine(), this.own() ? [] : this.api.children()]);
      if (n !== this.asked) return;
      this.children.set(children);
      this.all.set(answer.reports);
      this.failed.set('');
    } catch (error) {
      if (n !== this.asked) return;
      console.warn('the documents did not load', error);
      this.failed.set('load');
    }
  }

  protected name(r: FamilyYearReport): string {
    return reportName(r);
  }
  protected meta(r: FamilyYearReport): string {
    return versionText(this.i18n, r.version!);
  }

  protected choose(id: string): void {
    void this.router.navigate([], { queryParams: { student: id }, replaceUrl: true });
  }

  protected idOf(r: FamilyYearReport): string {
    return `${r.studentId} ${r.academicYearId} ${r.version?.version}`;
  }

  protected async pdf(r: FamilyYearReport): Promise<void> {
    if (this.busy()) return;
    this.busy.set(this.idOf(r));
    this.failed.set('');
    try {
      const file = await this.api.reportFile(r.studentId, r.academicYearId, r.version!.version, this.session.view());
      saveFile(this.document, file);
    } catch (error) {
      console.warn('the PDF did not load', error);
      this.failed.set('file');
    } finally {
      this.busy.set('');
    }
  }
}
