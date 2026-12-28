import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { YearReportOverview } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { School } from '../../core/school';
import { shown } from '../../core/letters/signature-file';
import type { Paragraph } from './labels';
import { OverviewTable } from './overview-table';

/** A section of a report as it is read. */
export interface ArticleSection {
  readonly title: string;
  readonly paragraphs: readonly Paragraph[];
}

/** How a report ends; without a signature there is room to sign by hand. */
export interface ArticleEnd {
  readonly dateLine: string;
  readonly line: string;
  readonly name: string;
  readonly signature?: Uint8Array;
  readonly unreadable?: boolean;
}

/**
 * A year report as it is read (boards YearReportFamily, YearReportTemplate "So sieht der Bericht aus"): the same header for every template,
 * then the sections as headings and paragraphs, marked with the language of the report.
 */
@Component({
  selector: 'sk-yr-article',
  imports: [OverviewTable],
  template: `
    <article class="sk-card sk-yr-article" [attr.lang]="language()" data-e2e="yr.article">
      <header>
        <p class="sk-strong sk-m0">{{ school() || own.name() }}</p>
        <h2 class="sk-h2 sk-m0" data-e2e="yr.article.title">{{ title() }}</h2>
        <p class="sk-xs sk-muted sk-m0">{{ yearLine() }}</p>
      </header>
      @for (s of sections(); track $index) {
        @if (s.paragraphs.length > 0) {
          @if (s.title) {
            <h3 class="sk-h3" data-e2e="yr.article.section">{{ s.title }}</h3>
          }
          @for (p of s.paragraphs; track $index) {
            @if (p.heading) {
              <h4 class="sk-sm sk-strong">{{ p.heading }}</h4>
            }
            <p class="sk-pre" data-e2e="yr.article.text">{{ p.text }}</p>
          }
        }
      }
      @if (end(); as e) {
        <footer class="sk-yr-end" data-e2e="yr.end">
          @if (e.dateLine) {
            <p data-e2e="yr.end.date">{{ e.dateLine }}</p>
          }
          @if (e.line) {
            <p data-e2e="yr.end.line">{{ e.line }}</p>
          }
          @if (picture(); as src) {
            <!-- eslint-disable-next-line @angular-eslint/template/prefer-ngsrc -- one small picture; the directive takes no data: address -->
            <img [src]="src" [alt]="i18n.t('learning.end.signature', { name: e.name })" data-e2e="yr.end.signature" />
          } @else {
            <div class="sk-yr-endroom" data-e2e="yr.end.room"></div>
          }
          @if (e.unreadable) {
            <p class="sk-sm sk-muted" [attr.lang]="i18n.locale()">{{ i18n.t('learning.end.unreadable') }}</p>
          }
          <p data-e2e="yr.end.name">{{ e.name }}</p>
        </footer>
      }
      @if (overview(); as o) {
        <h3 class="sk-h3" data-e2e="yr.article.overview">{{ o.evaluation?.title || o.title }}</h3>
        <sk-yr-overview [overview]="o" [language]="language()" />
      }
    </article>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportArticle {
  protected readonly i18n = inject(I18n);
  protected readonly own = inject(School);
  /** "Jahresbericht Julia Widmer". */
  readonly title = input.required<string>();
  /** "Schuljahr 2026/27" in the language of the report. */
  readonly yearLine = input.required<string>();
  readonly language = input.required<string>();
  /** The name of the school as it was then; without one the name it has now. */
  readonly school = input('');
  readonly sections = input.required<readonly ArticleSection[]>();
  /** What is enclosed of the yearly evaluation. */
  readonly overview = input<YearReportOverview>();
  /** Who signs, below the last text; without one it ends with that text. */
  readonly end = input<ArticleEnd>();
  protected readonly picture = computed(() => {
    const bytes = this.end()?.signature;
    return bytes?.length ? shown(bytes) : '';
  });
}
