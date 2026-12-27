import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import {
  YearReport,
  YearReportFeedback,
  YearReportFeedbackMark,
  YearReportField,
} from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { LearningApi } from './learning.api';
import type { FieldHolder } from './report-field';

const WORKED_IN = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_WORKED_IN;
const NOT_USED = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_NOT_USED;
const NONE = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_UNSPECIFIED;

/**
 * What stands beside a running text (board YearReport; slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S96, S18, E94): the text suggestions of the school, put in
 * at the cursor with a click, and the feedback of the child's offerings with what the coach did with each. On a phone two buttons open them
 * over the text, whose cursor stays where it was. Nothing here is ever in the text by itself.
 */
@Component({
  selector: 'sk-yr-beside',
  imports: [Button, Chip, Icon],
  template: `
    <div class="sk-yr-besidebar">
      @if (field().offered.length > 0) {
        <button
          skButton
          [attr.aria-expanded]="open() === 'texts'"
          aria-controls="yr-b-texts"
          (click)="toggle('texts')"
          data-e2e="yr.beside.texts"
        >
          {{ i18n.t('learning.beside.texts') }}
        </button>
      }
      @if (field().feedback.length > 0) {
        <button
          skButton
          [attr.aria-expanded]="open() === 'feedback'"
          aria-controls="yr-b-feedback"
          (click)="toggle('feedback')"
          data-e2e="yr.beside.feedback"
        >
          {{ i18n.t('learning.beside.feedback') }}
          <span class="sk-num">{{ worked() }}/{{ field().feedback.length }}</span>
        </button>
      }
    </div>
    @if (field().offered.length > 0) {
      <section
        class="sk-card sk-vstack sk-yr-panel"
        [class.sk-yr-panel--open]="open() === 'texts'"
        id="yr-b-texts"
        aria-labelledby="yr-t-texts"
        data-e2e="yr.texts"
      >
        <div class="sk-cluster">
          <h4 class="sk-h3 sk-m0 sk-grow" id="yr-t-texts">{{ i18n.t('learning.beside.suggestions') }}</h4>
          <button
            skButton
            variant="ghost"
            class="sk-btn--icon sk-yr-panelclose"
            [attr.aria-label]="i18n.t('learning.close')"
            (click)="shut()"
            data-e2e="yr.beside.close"
          >
            <sk-icon name="close" />
          </button>
        </div>
        @for (x of field().offered; track x.suggestionId) {
          <div class="sk-yr-beside" data-e2e="yr.text">
            <span class="sk-strong sk-block" data-e2e="yr.text.title">{{ x.title }}</span>
            <span class="sk-sm sk-pre sk-block" [attr.lang]="report().language" data-e2e="yr.text.words">{{
              x.text
            }}</span>
            <button
              skButton
              class="sk-self-start"
              [attr.aria-label]="i18n.t('learning.act.of', { act: i18n.t('learning.beside.insert'), name: x.title })"
              (click)="insert(x.text)"
              data-e2e="yr.text.insert"
            >
              <sk-icon name="plus" />{{ i18n.t('learning.beside.insert') }}
            </button>
          </div>
        }
      </section>
    }
    @if (field().feedback.length > 0) {
      <section
        class="sk-card sk-vstack sk-yr-panel"
        [class.sk-yr-panel--open]="open() === 'feedback'"
        id="yr-b-feedback"
        aria-labelledby="yr-t-feedback"
        data-e2e="yr.feedback"
      >
        <div class="sk-cluster">
          <h4 class="sk-h3 sk-m0 sk-grow" id="yr-t-feedback">{{ i18n.t('learning.beside.feedback') }}</h4>
          <button
            skButton
            variant="ghost"
            class="sk-btn--icon sk-yr-panelclose"
            [attr.aria-label]="i18n.t('learning.close')"
            (click)="shut()"
            data-e2e="yr.beside.close"
          >
            <sk-icon name="close" />
          </button>
        </div>
        <p class="sk-sm sk-m0" role="status" data-e2e="yr.feedback.count">{{ count() }}</p>
        <p class="sk-help sk-m0">{{ i18n.t('learning.beside.insert.help') }}</p>
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert"><sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}</p>
        }
        @for (x of field().feedback; track x.moduleId) {
          <div class="sk-yr-beside" [attr.data-name]="x.title" data-e2e="yr.feedback.one">
            <span class="sk-strong sk-block">{{ x.title }}</span>
            <span class="sk-xs sk-muted sk-block" data-e2e="yr.feedback.by">{{ x.teachers.join(', ') }}</span>
            <span class="sk-sm sk-pre sk-block" [attr.lang]="report().language" data-e2e="yr.feedback.words">{{
              words(x) || i18n.t('learning.beside.nothing')
            }}</span>
            <div class="sk-cluster">
              @if (x.draft) {
                <span skChip>{{ i18n.t('learning.beside.draft') }}</span>
              }
              @if (x.changed) {
                <span skChip tone="warn" data-e2e="yr.feedback.changed"
                  ><sk-icon name="alert" />{{ i18n.t('learning.beside.changed') }}</span
                >
              }
            </div>
            <div class="sk-actions">
              @if (words(x)) {
                <button
                  skButton
                  [disabled]="busy()"
                  [attr.aria-label]="
                    i18n.t('learning.act.of', { act: i18n.t('learning.beside.insert'), name: x.title })
                  "
                  (click)="workIn(x)"
                  data-e2e="yr.feedback.insert"
                >
                  <sk-icon name="plus" />{{ i18n.t('learning.beside.insert') }}
                </button>
              }
              @for (m of marks; track m.mark) {
                <button
                  skButton
                  [variant]="x.mark === m.mark ? 'soft' : 'default'"
                  [attr.aria-pressed]="x.mark === m.mark"
                  [attr.aria-label]="i18n.t('learning.act.of', { act: i18n.t(m.key), name: x.title })"
                  [disabled]="busy()"
                  (click)="tick(x, m.mark)"
                  [attr.data-e2e]="'yr.feedback.' + m.id"
                >
                  @if (x.mark === m.mark) {
                    <sk-icon name="check" />
                  }
                  {{ i18n.t(m.key) }}
                </button>
              }
            </div>
          </div>
        }
      </section>
    }
  `,
  host: { class: 'sk-vstack sk-yr-besides' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BesidePanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  protected readonly marks = [
    { mark: WORKED_IN, id: 'workedIn', key: 'learning.beside.workedIn' },
    { mark: NOT_USED, id: 'notUsed', key: 'learning.beside.notUsed' },
  ] as const;

  readonly held = input.required<FieldHolder>();
  readonly report = input.required<YearReport>();
  readonly field = input.required<YearReportField>();
  /** Saves the text now; false when it is not saved: too long, somebody else was faster, no connection. */
  readonly settle = input.required<() => Promise<boolean>>();
  /** Words to put in at the cursor of the text. */
  readonly put = output<string>();
  /** A panel over the text was closed: the cursor goes back. */
  readonly closed = output<void>();

  /** On a phone, what lies over the text. */
  protected readonly open = signal<'' | 'texts' | 'feedback'>('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly worked = computed(() => this.field().feedback.filter((f) => f.mark === WORKED_IN).length);
  protected readonly count = computed(() => {
    const all = this.field().feedback;
    const set = all.filter((f) => f.mark === NOT_USED).length;
    const text = this.i18n.t('learning.beside.count', { done: this.worked(), total: all.length });
    return set > 0 ? `${text}, ${this.i18n.t('learning.beside.count.notUsed', { n: set })}` : text;
  });

  protected words(x: YearReportFeedback): string {
    return [x.opening, x.general, x.personal].filter((t) => t !== '').join('\n');
  }

  protected toggle(what: 'texts' | 'feedback'): void {
    if (this.open() === what) this.shut();
    else this.open.set(what);
  }

  protected shut(): void {
    this.open.set('');
    this.closed.emit();
  }

  protected insert(text: string): void {
    this.open.set('');
    this.put.emit(text);
  }

  /** A second click on the same tick takes it back; one at a feedback that changed since says that she has read it again. */
  protected tick(x: YearReportFeedback, mark: YearReportFeedbackMark): Promise<void> {
    return this.mark(x, x.mark === mark && !x.changed ? NONE : mark);
  }

  /**
   * Puts the feedback in at the cursor and marks it *Eingebaut*, in one action (UJ-02.S125), but only once the text with it is saved: else it stays open,
   * and finishing still names it. It stays beside the text, so taking the words back there loses nothing.
   */
  protected async workIn(x: YearReportFeedback): Promise<void> {
    this.insert(this.words(x));
    if (x.mark === WORKED_IN && !x.changed) return;
    this.busy.set(true);
    const saved = await this.settle()().finally(() => this.busy.set(false));
    if (saved) await this.mark(x, WORKED_IN);
  }

  private async mark(x: YearReportFeedback, next: YearReportFeedbackMark): Promise<void> {
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.held().act((r) => this.api.markFeedback(r.studentId, r.academicYearId, x.moduleId, next));
    } catch (error) {
      console.warn('the tick was not saved', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
