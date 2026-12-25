import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ListYearStudentsResponse } from '../../../gen/schulkern/core/v1/school_year';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { gradeLabel } from '../people/labels';
import { inYear } from './children';
import { SchoolYearApi } from './school-year.api';

/**
 * The card *Schuljahr 2027/28* on the page of a student (board PersonDetail, slice 11A.2b; UJ-07.S6): where she is in the year in preparation, with
 * the way to change it. Nothing while no year is in preparation or she is not in it.
 */
@Component({
  selector: 'sk-year-card',
  imports: [RouterLink, Button],
  providers: [SchoolYearApi],
  template: `
    @if (data(); as d) {
      <section class="sk-card sk-vstack" aria-labelledby="sy-card" data-e2e="people.yearCard">
        <h2 class="sk-h3 sk-m0" id="sy-card">{{ i18n.t('people.yearCard.title', { year: d.yearName }) }}</h2>
        <p class="sk-m0" data-e2e="people.yearCard.place">{{ place() }}</p>
        <p class="sk-xs sk-muted sk-m0">{{ i18n.t('people.yearCard.preparing') }}</p>
        <a
          skButton
          class="sk-self-start"
          [routerLink]="['/school-year/children', studentId()]"
          data-e2e="people.yearCard.change"
          >{{ i18n.t('people.yearCard.change') }}</a
        >
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearCard {
  readonly studentId = input.required<string>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SchoolYearApi);
  protected readonly data = signal<ListYearStudentsResponse | null>(null);
  protected readonly place = computed(() => {
    const s = this.data()?.students[0];
    if (!s?.next) return '';
    if (!inYear(s)) return this.i18n.t('people.yearCard.goes');
    return [
      gradeLabel(this.i18n, s.next.grade),
      s.next.className || this.i18n.t('people.yearCard.open'),
      s.next.coachName || this.i18n.t('people.yearCard.noCoach'),
    ].join(' · ');
  });

  constructor() {
    effect(() => {
      this.api.changes();
      void this.load(this.studentId());
    });
  }

  private async load(id: string): Promise<void> {
    try {
      const data = await this.api.students(id);
      if (id === this.studentId()) this.data.set(data);
    } catch (error) {
      this.data.set(null);
      if (!(error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND))
        console.warn('the next school year did not load', error);
    }
  }
}
