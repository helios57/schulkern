import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { YearReportCoachee, YearReportMissingPart } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { fieldName, keyText, namesText } from './labels';
import { LearningApi, refusalOf } from './learning.api';

/**
 * *Meine Coachees* on *Noch offen* (board YearReportTodo; slice 6B.7; UJ-02.S89): for each child how much of her report is there and what is missing
 * from whom, with *Erinnern* for the parts of others and the way to those of the coach.
 */
@Component({
  selector: 'sk-yr-coachees',
  imports: [Button, Chip, Icon, RouterLink],
  template: `
    @if (error()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="yo.mine.error">
        <sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}
      </p>
    }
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
              } @else if (m.reminded) {
                <span skChip role="status" data-e2e="yo.mine.reminded"
                  ><sk-icon name="check" />{{ i18n.t('learning.reminded') }}</span
                >
              } @else if (m.responsible.length > 0) {
                <button
                  skButton
                  [disabled]="busy()"
                  [attr.aria-label]="i18n.t('learning.remind.label', { part: part(m), names: names(m) })"
                  (click)="remind(c, m)"
                  data-e2e="yo.mine.remind"
                >
                  <sk-icon name="bell" />{{ i18n.t('learning.remind') }}
                </button>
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
  private readonly api = inject(LearningApi);
  protected readonly keyText = keyText;

  readonly coachees = input.required<readonly YearReportCoachee[]>();
  /** They are reports of the school year before. */
  readonly later = input(false);
  /** Somebody was reminded: the page reads again. */
  readonly reminded = output<void>();

  protected readonly busy = signal(false);
  protected readonly error = signal(false);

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

  protected async remind(c: YearReportCoachee, m: YearReportMissingPart): Promise<void> {
    this.busy.set(true);
    this.error.set(false);
    try {
      await this.api.remind(c.studentId, c.academicYearId, m.key!);
    } catch (error) {
      // Somebody else reminded them today: the page says so once it has read again.
      if (refusalOf(error).message !== 'already_reminded') {
        console.warn('nobody was reminded', error);
        this.error.set(true);
      }
    } finally {
      this.busy.set(false);
      this.reminded.emit();
    }
  }
}
