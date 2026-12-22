import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import type { FeedbackRow } from './statistics';

/**
 * *Mit Rückmeldung* (board CoachReports; UJ-16.S77, UJ-17.S109): the students whose level has feedback instead of completions, with the number
 * of their offerings and for how many the teacher has written personal sentences. Never a judgement, and no text of a feedback.
 */
@Component({
  selector: 'sk-feedback-table',
  imports: [Chip, Icon, RouterLink],
  template: `
    <section class="sk-vstack" aria-labelledby="cr-feedback" data-e2e="cr.feedback">
      <div>
        <h3 class="sk-h3" id="cr-feedback">{{ i18n.t('reports.fb.title') }}</h3>
        <div class="sk-xs sk-muted">{{ i18n.t('reports.fb.hint') }}</div>
      </div>
      <table class="sk-table sk-table--cards">
        <thead>
          <tr>
            <th scope="col">{{ i18n.t('reports.stat.col.name') }}</th>
            <th scope="col">{{ i18n.t('reports.stat.col.class') }}</th>
            @if (coach()) {
              <th scope="col">{{ i18n.t('reports.stat.col.coach') }}</th>
            }
            <th scope="col">{{ i18n.t('reports.fb.offerings') }}</th>
            <th scope="col">{{ i18n.t('reports.fb.written') }}</th>
            <th scope="col">{{ i18n.t('reports.fb.read') }}</th>
          </tr>
        </thead>
        <tbody>
          @for (f of rows(); track f.id) {
            <tr data-e2e="cr.fb.row">
              <td [attr.data-label]="i18n.t('reports.stat.col.name')" data-e2e="cr.fb.name">{{ f.name }}</td>
              <td [attr.data-label]="i18n.t('reports.stat.col.class')" data-e2e="cr.fb.class">{{ f.className }}</td>
              @if (coach()) {
                <td [attr.data-label]="i18n.t('reports.stat.col.coach')">{{ f.coach }}</td>
              }
              <td [attr.data-label]="i18n.t('reports.fb.offerings')" class="sk-num" data-e2e="cr.fb.offerings">
                {{ f.offerings }}
              </td>
              <td [attr.data-label]="i18n.t('reports.fb.written')">
                <span skChip [tone]="f.complete ? 'ok' : 'neutral'" data-e2e="cr.fb.written"
                  ><sk-icon [name]="f.complete ? 'check' : 'clock'" />{{ f.written }}</span
                >
              </td>
              <td [attr.data-label]="i18n.t('reports.fb.read')">
                <a
                  class="sk-btn sk-btn--ghost"
                  routerLink="/coachees"
                  [queryParams]="{ student: f.id, epoch: epochId() || null }"
                  [attr.aria-label]="i18n.t('reports.fb.read.label', { name: f.name })"
                  data-e2e="cr.fb.read"
                  >{{ i18n.t('reports.fb.read.link') }}</a
                >
              </td>
            </tr>
          }
        </tbody>
      </table>
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FeedbackTable {
  protected readonly i18n = inject(I18n);
  readonly rows = input.required<readonly FeedbackRow[]>();
  /** The epoch shown; empty for the school year. */
  readonly epochId = input.required<string>();
  /** With the coach's name (the view of the whole school). */
  readonly coach = input(false);
}
