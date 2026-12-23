import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { StudentYearReport } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { Icon } from '../../ui/icon';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';

/** The finished year reports of a child on her person page (board PersonDetail; slice 6B.9; REQ-CUST-ACAD-075; UJ-02.E89); without one there is no card. */
@Component({
  selector: 'sk-yr-student-reports',
  imports: [Icon, RouterLink],
  providers: [LearningApi],
  template: `
    @if (ready() && reports().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="pd-t-yr" data-e2e="person.yearReports">
        <h2 class="sk-h3 sk-m0" id="pd-t-yr">{{ i18n.t('learning.person.title') }}</h2>
        @for (r of reports(); track r.academicYearId) {
          <a
            class="sk-row"
            [routerLink]="['/year-reports', studentId()]"
            [queryParams]="{ year: r.academicYearId }"
            data-e2e="person.yearReport"
          >
            <sk-icon name="file" />
            <span class="sk-grow sk-min0">
              <span class="sk-strong sk-block">{{ r.title }} {{ r.yearName }}</span>
              <span class="sk-sm sk-muted">{{ i18n.t('learning.person.finished', { date: date(r.finishedOn) }) }}</span>
            </span>
          </a>
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudentReports {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  readonly studentId = input.required<string>();
  protected readonly ready = signal(false);
  protected readonly reports = signal<readonly StudentYearReport[]>([]);
  protected readonly date = numericDate;

  constructor() {
    void this.i18n.register('learning', learningDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.reports();
      const id = this.studentId();
      this.api.ofStudent(id).then(
        (list) => {
          if (id === this.studentId()) this.reports.set(list);
        },
        (error: unknown) => {
          // Her own child: she reads the reports as a guardian.
          console.warn('the reports of the child did not load', error);
          this.reports.set([]);
        },
      );
    });
  }
}
