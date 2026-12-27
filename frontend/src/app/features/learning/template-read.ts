import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import {
  YearReportBlock,
  YearReportBlockKind,
  YearReportSigner,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { SIGNERS } from './ending-card';
import { blockMeta, liveBlocks, liveSections } from './labels';
import { printedDate } from './reports-date';

/** A template of an earlier school year to read (board YearReportTemplate; UJ-02.S80): every section with its texts, sentences and people, how it ends, the team and the guide. */
@Component({
  selector: 'sk-yr-template-read',
  template: `
    @let t = template();
    <div class="sk-vstack sk-yr-narrow" data-e2e="yr.read">
      @for (s of sections(); track s.sectionId) {
        <section class="sk-card sk-vstack" data-e2e="yr.read.section">
          <h2 class="sk-h3 sk-m0">{{ s.title || i18n.t('learning.section.untitled') }}</h2>
          @for (b of live(s); track b.blockId) {
            <div>
              <h3 class="sk-sm sk-strong sk-m0">{{ b.name }}</h3>
              <p class="sk-sm sk-muted sk-m0">{{ meta(b) }}</p>
              @if (b.kind === standard) {
                <p class="sk-m0 sk-pre" [attr.lang]="t.language">{{ b.text }}</p>
              }
              @if (b.kind === sentence) {
                <ul class="sk-yr-read" [attr.lang]="t.language">
                  @for (x of b.sentences; track x.sentenceId) {
                    @if (!x.archived) {
                      <li data-e2e="yr.read.sentence">{{ x.text }}</li>
                    }
                  }
                </ul>
              }
            </div>
          }
        </section>
      }
      @if (t.suggestions.length > 0) {
        <section class="sk-card sk-vstack">
          <h2 class="sk-h3 sk-m0">{{ i18n.t('learning.suggestions.of', { year: t.yearName }) }}</h2>
          @for (x of t.suggestions; track x.suggestionId) {
            @if (!x.archived) {
              <div [attr.lang]="t.language">
                <h3 class="sk-sm sk-strong sk-m0">{{ x.title }}</h3>
                <p class="sk-m0 sk-pre">{{ x.text }}</p>
              </div>
            }
          }
        </section>
      }
      <section class="sk-card sk-vstack" data-e2e="yr.read.end">
        <h2 class="sk-h3 sk-m0">{{ i18n.t('learning.ending') }}</h2>
        <p class="sk-m0">{{ i18n.t('learning.ending.signer') }}: {{ i18n.t(signer().name) }}</p>
        @if (signer().signer !== nobody) {
          @if (t.signLine) {
            <p class="sk-m0" [attr.lang]="t.language">{{ t.signLine }}</p>
          }
          <p class="sk-m0">
            {{ i18n.t('learning.ending.read.date') }}:
            <span [attr.lang]="date() ? t.language : null">{{ date() || i18n.t('learning.ending.read.none') }}</span>
          </p>
        }
      </section>
      <section class="sk-card sk-vstack">
        <h2 class="sk-h3 sk-m0">{{ i18n.t('learning.team.title') }}</h2>
        <p class="sk-m0" data-e2e="yr.read.team">{{ team() }}</p>
      </section>
      @if (t.guide) {
        <section class="sk-card sk-vstack">
          <h2 class="sk-h3 sk-m0">{{ i18n.t('learning.guide.title') }}</h2>
          <p class="sk-m0 sk-pre" [attr.lang]="t.language" data-e2e="yr.read.guide">{{ t.guide }}</p>
        </section>
      }
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TemplateRead {
  protected readonly i18n = inject(I18n);
  protected readonly sentence = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE;
  protected readonly standard = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT;
  protected readonly live = liveBlocks;
  readonly template = input.required<YearReportTemplate>();
  protected readonly sections = computed(() => liveSections(this.template()));
  protected readonly nobody = YearReportSigner.YEAR_REPORT_SIGNER_NOBODY;
  protected readonly signer = computed(() => SIGNERS.find((s) => s.signer === this.template().signer) ?? SIGNERS[0]!);
  protected readonly date = computed(() => printedDate(this.template().language, this.template().dated));
  protected readonly team = computed(
    () =>
      this.template()
        .team.map((p) => p.name)
        .join(', ') || this.i18n.t('learning.by.nobody'),
  );

  protected meta(b: YearReportBlock): string {
    return blockMeta(this.i18n, b);
  }
}
