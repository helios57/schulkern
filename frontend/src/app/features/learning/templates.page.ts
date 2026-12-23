import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import {
  ListYearReportTemplatesResponse,
  YearReportStart,
  YearReportTemplateRow,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { Held } from './held';
import { STARTS, languageName, scopeText } from './labels';
import { LearningApi, refusalOf } from './learning.api';

/**
 * *Einstellungen › Jahresbericht* (board YearReportTemplate; slice 6B.2; REQ-CUST-ACAD-069; UJ-02.S80): the templates of the school year, a new one
 * from a starting template, and those of earlier years to read. Without a template there is no year report.
 */
@Component({
  selector: 'sk-yr-templates-page',
  imports: [Button, Field, Icon, Input, RouterLink, BackLink],
  templateUrl: './templates.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportTemplatesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly router = inject(Router);
  protected readonly value = value;
  protected readonly starts = STARTS;

  private readonly held = new Held<ListYearReportTemplatesResponse>(() => this.api.templates());
  protected readonly data = this.held.value;
  protected readonly failed = signal(false);
  protected readonly current = computed(() => this.data()?.templates.filter((t) => !t.past) ?? []);
  protected readonly past = computed(() => this.data()?.templates.filter((t) => t.past) ?? []);

  /** The form of a new template. */
  protected readonly creating = signal(false);
  protected readonly level = signal('');
  protected readonly site = signal('');
  protected readonly start = signal(YearReportStart.YEAR_REPORT_START_SENTENCES);
  /** The template that is copied instead of a starting one. */
  protected readonly copyFrom = signal('');
  protected readonly language = signal('');
  protected readonly saving = signal(false);
  protected readonly error = signal<'' | 'taken' | 'save'>('');

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    try {
      await this.held.reload();
      this.failed.set(false);
    } catch (error) {
      console.warn('the templates did not load', error);
      this.failed.set(true);
    }
  }

  protected scope(t: YearReportTemplateRow): string {
    return scopeText(this.i18n, t);
  }

  protected meta(t: YearReportTemplateRow): string {
    if (t.past) return `${t.yearName} · ${this.i18n.t('learning.templates.readOnly')}`;
    return [
      t.title,
      languageName(this.i18n, t.language),
      this.i18n.t(t.students === 1 ? 'learning.children.one' : 'learning.children.other', { n: t.students }),
    ].join(' · ');
  }

  protected languageName(l: string): string {
    return languageName(this.i18n, l);
  }

  protected open(d: ListYearReportTemplatesResponse): void {
    this.level.set('');
    this.site.set('');
    this.start.set(d.starts[0] ?? YearReportStart.YEAR_REPORT_START_SENTENCES);
    this.copyFrom.set('');
    this.language.set(d.languages[0] ?? 'de-CH');
    this.error.set('');
    this.creating.set(true);
  }

  protected startWith(start: YearReportStart): void {
    this.copyFrom.set('');
    this.start.set(start);
  }

  /** A copy is proposed for the level and the site of the template it comes from. */
  protected copy(t: YearReportTemplateRow): void {
    this.copyFrom.set(t.templateId);
    if (!this.level() && !this.site()) {
      this.level.set(t.levelId);
      this.site.set(t.siteId);
    }
  }

  protected async create(): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.error.set('');
    try {
      const id = await this.api.create({
        levelId: this.level(),
        siteId: this.site(),
        start: this.start(),
        language: this.language(),
        copyFrom: this.copyFrom(),
      });
      await this.router.navigate(['/year-reports/templates', id]);
    } catch (error) {
      console.warn('the template was not created', error);
      this.error.set(refusalOf(error).code === GrpcStatus.ALREADY_EXISTS ? 'taken' : 'save');
    } finally {
      this.saving.set(false);
    }
  }
}
