import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { YearReportSigner, YearReportTemplate } from '../../../gen/schulkern/learning/v1/year_report_template';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { LearningApi, Saved } from './learning.api';
import { datedText } from './reports-date';
import { TextDraft } from './text-draft';

/** The choices, each with what follows from it. */
export const SIGNERS: readonly { signer: YearReportSigner; name: I18nKey; help: I18nKey }[] = [
  {
    signer: YearReportSigner.YEAR_REPORT_SIGNER_NOBODY,
    name: 'learning.ending.nobody',
    help: 'learning.ending.nobody.help',
  },
  {
    signer: YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP,
    name: 'learning.ending.leadership',
    help: 'learning.ending.leadership.help',
  },
  {
    signer: YearReportSigner.YEAR_REPORT_SIGNER_COACH,
    name: 'learning.ending.coach',
    help: 'learning.ending.coach.help',
  },
];

/** *Schluss des Berichts* of a template (board YearReportTemplate; slice 9B.51; REQ-CUST-ACAD-101; UJ-02.S120, S121): who signs, and the line of the school above it. */
@Component({
  selector: 'sk-yr-ending',
  imports: [Icon, SavedChoice, TextDraft],
  template: `
    <h2 class="sk-h3 sk-m0" id="yt-t-end">{{ i18n.t('learning.ending') }}</h2>
    <div class="sk-field">
      <label class="sk-label" for="yt-signer">{{ i18n.t('learning.ending.signer') }}</label>
      <select
        class="sk-input"
        id="yt-signer"
        aria-describedby="yt-signer-h"
        [skSaved]="template().signer"
        #signer="skSaved"
        (change)="signer.until(choose($event))"
        data-e2e="yr.ending.signer"
      >
        @for (s of signers; track s.signer) {
          <option [value]="s.signer">{{ i18n.t(s.name) }}</option>
        }
      </select>
      <span id="yt-signer-h">
        @if (failed()) {
          <span class="sk-error" role="alert" data-e2e="yr.ending.error"
            ><sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}</span
          >
        } @else {
          <span class="sk-help" data-e2e="yr.ending.help">{{ i18n.t(chosen().help) }}</span>
        }
      </span>
    </div>
    @if (signed()) {
      <sk-yr-text
        [label]="i18n.t('learning.ending.line')"
        [help]="i18n.t('learning.ending.line.help')"
        [lines]="1"
        [max]="120"
        [saved]="line(template())"
        [save]="saveLine"
        [latest]="latestLine"
        e2e="yr.ending.line"
      />
      <p class="sk-sm sk-m0" data-e2e="yr.ending.date">
        {{ date() ? i18n.t('learning.ending.date', { date: date() }) : i18n.t('learning.ending.noDate') }}
      </p>
    }
  `,
  host: { class: 'sk-card sk-form', role: 'region', 'aria-labelledby': 'yt-t-end' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EndingCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly signers = SIGNERS;

  readonly held = input.required<Held<YearReportTemplate>>();
  readonly template = input.required<YearReportTemplate>();

  protected readonly failed = signal(false);
  private readonly choices = new LastChoice();
  protected readonly chosen = computed(() => SIGNERS.find((s) => s.signer === this.template().signer) ?? SIGNERS[0]!);
  protected readonly signed = computed(() => this.chosen() !== SIGNERS[0]);
  protected readonly date = computed(() => datedText(this.i18n.locale(), this.template().dated));

  protected choose(event: Event): Promise<unknown> {
    const signer = Number(value(event)) as YearReportSigner;
    this.failed.set(false);
    return this.choices.save(
      'signer',
      () =>
        this.held().act((t) => this.api.saveTemplate({ templateId: t.templateId, rowVersion: t.rowVersion, signer })),
      () => this.failed.set(true),
    );
  }

  protected line(t: YearReportTemplate): SavedText {
    return { text: t.signLine, version: t.rowVersion, by: t.updatedByName };
  }
  protected readonly latestLine = async (): Promise<SavedText> => this.line(await this.held().reload());
  protected readonly saveLine = (signLine: string, rowVersion: bigint, stop: AbortSignal): Promise<Saved> => {
    const { templateId } = this.template();
    return this.held().save(() => this.api.saveTemplate({ templateId, rowVersion, signLine }, stop), stop);
  };
}
