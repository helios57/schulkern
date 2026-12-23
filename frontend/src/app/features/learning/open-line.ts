import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ListOpenFieldsResponse } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';

/** "5 Felder für Jahresberichte offen, bis 31.05.2027" on *Start* (board TeacherWeek; slice 6B.7; UJ-02.S87): the way to *Noch offen*, live. */
@Component({
  selector: 'sk-yr-open-line',
  imports: [RouterLink],
  providers: [LearningApi],
  template: `
    @if (ready() && data(); as d) {
      @if (d.open > 0) {
        <a class="sk-row" routerLink="/year-reports/open" data-e2e="yr.start.open">
          <span class="sk-chip sk-chip--primary sk-num">{{ d.open }}</span>
          <span class="sk-grow sk-min0">{{ text() }}</span>
        </a>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenLine {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly ready = signal(false);
  protected readonly data = signal<ListOpenFieldsResponse | undefined>(undefined);
  protected readonly text = computed(() => {
    const d = this.data();
    if (!d) return '';
    const text = this.i18n.t(d.open === 1 ? 'learning.line.one' : 'learning.line.other', { n: d.open });
    return d.due ? `${text}, ${this.i18n.t('learning.line.until', { date: numericDate(d.due) })}` : text;
  });

  constructor() {
    void this.i18n.register('learning', learningDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      this.api.reports();
      this.api.modules();
      untracked(() =>
        this.api.openFields().then(
          (d) => this.data.set(d),
          (error: unknown) => console.warn('the open fields did not load', error),
        ),
      );
    });
  }
}
