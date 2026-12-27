import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import type { YearReportTemplate } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';

let nextId = 0;

/** *Platzhalter einsetzen* (board YearReportTemplate; UJ-02.S81): the placeholders of the template's language, each put in at the cursor, and ready words with a form for her, for him and for the first name (UJ-02.S124). */
@Component({
  selector: 'sk-yr-placeholders',
  imports: [Button],
  template: `
    <div class="sk-field">
      <span class="sk-label" [id]="id">{{ i18n.t('learning.placeholders') }}</span>
      <div role="group" class="sk-yr-chips" [attr.aria-labelledby]="id">
        @for (p of opening() ? template().openingPlaceholders : template().placeholders; track p) {
          <button skButton type="button" (click)="put.emit(p)" data-e2e="yr.placeholder">{{ p }}</button>
        }
      </div>
      <span class="sk-label" [id]="id + '-r'">{{ i18n.t('learning.placeholders.ready') }}</span>
      <div role="group" class="sk-yr-chips" [attr.aria-labelledby]="id + '-r'">
        @for (p of template().readyForms; track p) {
          <button skButton type="button" (click)="put.emit(p)" data-e2e="yr.placeholder.ready">
            {{ p.slice(1, -1) }}
          </button>
        }
      </div>
      <span class="sk-help">{{ i18n.t('learning.placeholders.help', { example: template().threeForms }) }}</span>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Placeholders {
  protected readonly i18n = inject(I18n);
  protected readonly id = `yt-ph-${nextId++}`;
  readonly template = input.required<YearReportTemplate>();
  /** For the opening sentence of modules: also the modules and how long. */
  readonly opening = input(false);
  readonly put = output<string>();
}
