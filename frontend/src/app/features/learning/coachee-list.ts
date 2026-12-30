import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { YearReportCoachee, YearReportMissingPart } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { fieldName, keyText, namesText } from './labels';

/**
 * *Meine Coachees* on *Noch offen* (board YearReportTodo; slice 6B.7; UJ-02.S89): for each child how much of her report is there and what is missing
 * from whom, with the way to the parts of the coach.
 */
@Component({
  selector: 'sk-yr-coachees',
  imports: [Button, Chip, Icon, RouterLink],
  template: `
    @for (c of coachees(); track c.studentId + c.academicYearId) {
      <details class="sk-yr-coachee" [attr.data-name]="c.name" data-e2e="yo.mine">
        <summary>
          <span class="sk-grow sk-min0">
            <span class="sk-strong sk-block" data-e2e="yo.mine.name">{{ c.name }}</span>
            <span class="sk-sm sk-muted" data-e2e="yo.mine.missing">{{ missing(c) }}</span>
          </span>
          @if (c.overdue) {
            <span skChip tone="warn" data-e2e="yo.mine.overdue"
              ><sk-icon name="alert" />{{ i18n.t('learning.overdue') }}</span
            >
          }
          <span skChip class="sk-num" data-e2e="yo.mine.progress">{{
            i18n.t('learning.parts', { done: c.done, total: c.total })
          }}</span>
          <sk-icon name="chevron" />
        </summary>
        <ul class="sk-yr-lines">
          @for (m of c.missing; track keyText(m.key) + m.feedback) {
            <li [attr.data-part]="part(m)" data-e2e="yo.mine.part">
              <span class="sk-grow sk-min0">
                <span class="sk-strong sk-block">{{ part(m) }}</span>
                <span class="sk-sm sk-muted" data-e2e="yo.mine.who">{{ who(m) }}</span>
              </span>
              @if (m.mine) {
                <a
                  skButton
                  [routerLink]="['/year-reports', c.studentId]"
                  [queryParams]="{ year: later() ? c.academicYearId : null, field: keyText(m.key) }"
                  [attr.aria-label]="i18n.t('learning.mine.write.label', { part: part(m) })"
                  data-e2e="yo.mine.write"
                  >{{ i18n.t('learning.mine.write') }}</a
                >
              }
            </li>
          }
        </ul>
        <a
          skButton
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          [routerLink]="['/year-reports', c.studentId]"
          [queryParams]="{ year: later() ? c.academicYearId : null }"
          [attr.aria-label]="i18n.t('learning.openReport', { name: c.name })"
          data-e2e="yo.mine.open"
          >{{ i18n.t('learning.openReport', { name: c.name }) }}</a
        >
      </details>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CoacheeList {
  protected readonly i18n = inject(I18n);
  protected readonly keyText = keyText;

  readonly coachees = input.required<readonly YearReportCoachee[]>();
  /** They are reports of the school year before. */
  readonly later = input(false);

  protected part(m: YearReportMissingPart): string {
    if (m.feedback) return this.i18n.t('learning.mine.feedback', { name: m.name });
    return fieldName(this.i18n, m);
  }

  protected names(m: YearReportMissingPart): string {
    return namesText(this.i18n, m.responsible);
  }

  /** "Ruth Ammann · fällig 31.05.2027", "du · bis 14.06.2027". */
  protected who(m: YearReportMissingPart): string {
    const by = m.mine
      ? this.i18n.t('learning.mine.you')
      : m.responsible.length > 0
        ? this.names(m)
        : this.i18n.t('learning.mine.nobody');
    if (!m.due) return by;
    const date = numericDate(m.due);
    return `${by} · ${this.i18n.t(m.overdue ? 'learning.mine.dueOn' : 'learning.mine.until', { date })}`;
  }

  /** "Es fehlen: Deutsch (Petra Lang), 1 Teil von dir": each field of others once, her own as a number. */
  protected missing(c: YearReportCoachee): string {
    const own = c.missing.filter((m) => m.mine).length;
    const others = c.missing
      .filter((m) => !m.mine)
      .map((m) => (m.responsible.length > 0 ? `${m.name} (${this.names(m)})` : m.name));
    const list = [...new Set(others)];
    if (own > 0) list.push(this.i18n.t(own === 1 ? 'learning.mine.own.one' : 'learning.mine.own.other', { n: own }));
    if (list.length === 0) return this.i18n.t('learning.mine.complete');
    return this.i18n.t('learning.mine.missing', { list: list.join(', ') });
  }
}
