import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ListYearReportTemplatesResponse } from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';

/**
 * *Jahresbericht: Vorlagen* in the school settings (board SettingsSchool; slice 6B.2; UJ-02.S80): how many templates the school year has, and the
 * way to them. The settings page loads this card only while the feature learning is on.
 */
@Component({
  selector: 'sk-year-report-card',
  imports: [Button, RouterLink],
  providers: [LearningApi],
  template: `
    @if (ready()) {
      <section class="sk-card sk-st-card" aria-labelledby="st-t-yr" data-e2e="settings.yearReport">
        <h2 class="sk-h3 sk-m0" id="st-t-yr">{{ i18n.t('learning.card.title') }}</h2>
        <p class="sk-help sk-m0" data-e2e="settings.yearReport.count">{{ text() }}</p>
        <a skButton class="sk-self-start" routerLink="/year-reports/templates" data-e2e="settings.yearReport.open">{{
          i18n.t('learning.card.open')
        }}</a>
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearReportCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly ready = signal(false);
  private readonly data = signal<ListYearReportTemplatesResponse | undefined>(undefined);
  protected readonly text = computed(() => {
    const d = this.data();
    if (!d) return '';
    const n = d.templates.filter((t) => !t.past).length;
    if (n === 0) return this.i18n.t('learning.templates.none', { year: d.yearName });
    return this.i18n.t(n === 1 ? 'learning.card.one' : 'learning.card.other', { n, year: d.yearName });
  });

  constructor() {
    void this.i18n.register('learning', learningDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() =>
        this.api.templates().then(
          (d) => this.data.set(d),
          (error: unknown) => console.warn('the templates did not load', error),
        ),
      );
    });
  }
}
