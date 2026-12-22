import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { MealExportCard } from './export-card';

/** *Exporte* where the lunch is the only export (board Exports; slice 3A.6, UJ-03.E11): finance's page, and the office's without modules. */
@Component({
  selector: 'sk-meal-export-page',
  imports: [MealExportCard],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1 sk-m0" data-e2e="exports.title">{{ i18n.t('meals.export.page') }}</h1>
    </header>
    <sk-meal-export-card />
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealExportPage {
  protected readonly i18n = inject(I18n);
}
