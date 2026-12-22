import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { ReflectionCatalog } from '../../../../gen/schulkern/epochs/v1/reflections';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Field, Input } from '../../../ui/field';
import { MAX_ANSWER, itemText } from './reflection-entry';

let nextId = 0;

const EARLIER: readonly I18nKey[] = ['plan.nt.q.e.1', 'plan.nt.q.e.2', 'plan.nt.q.e.3'];

/**
 * The epoch reflection (boards SelfReflection and CoachPlans, slice 2F.11; REQ-CUST-ACAD-024; UJ-15.S47, E33, E34): the questions of the
 * school, each with a text field of at most 2000 characters for who fills it in, else read-only; the three answers of one from before
 * are always read-only.
 */
@Component({
  selector: 'sk-reflection-epoch',
  imports: [Field, Input],
  template: `
    @for (q of questions(); track $index) {
      @if (editable()) {
        <sk-field [label]="$index + 1 + '. ' + q" [error]="tooLong($index) ? i18n.t('reflection.long') : undefined">
          <textarea
            skInput
            rows="3"
            [value]="texts()[$index] ?? ''"
            (input)="write.emit({ question: $index + 1, text: value($event) })"
            [attr.data-e2e]="'re.answer.' + ($index + 1)"
          ></textarea>
        </sk-field>
      } @else {
        <div class="sk-field">
          <span class="sk-label" data-e2e="re.question">{{ $index + 1 }}. {{ q }}</span>
          <p class="sk-sm sk-rf-shown" [attr.data-e2e]="'re.answer.' + ($index + 1)">
            {{ texts()[$index] || i18n.t('reflection.none') }}
          </p>
        </div>
      }
    } @empty {
      <p class="sk-sm sk-muted sk-m0" data-e2e="re.noquestions">{{ i18n.t('reflection.noquestions') }}</p>
    }
    @if (hasEarlier()) {
      <section class="sk-vstack sk-vstack--tight" [attr.aria-labelledby]="uid" data-e2e="re.earlier">
        <h3 class="sk-h3" [id]="uid">{{ i18n.t('reflection.earlier') }}</h3>
        @for (q of earlierQuestions; track q) {
          <div class="sk-xs sk-muted">{{ i18n.t(q) }}</div>
          <p class="sk-sm sk-rf-shown sk-m0">{{ earlier()[$index] || i18n.t('reflection.none') }}</p>
        }
      </section>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReflectionEpochEntry {
  protected readonly i18n = inject(I18n);

  readonly catalog = input.required<ReflectionCatalog>();
  /** The answers in the order of the questions. */
  readonly texts = input.required<readonly string[]>();
  readonly earlier = input.required<readonly string[]>();
  readonly editable = input(false);
  readonly write = output<{ question: number; text: string }>();

  protected readonly uid = `re-${nextId++}`;
  protected readonly earlierQuestions = EARLIER;
  protected readonly questions = computed(() => this.catalog().questions.map((i) => itemText(this.i18n, i)));
  protected readonly hasEarlier = computed(() => this.earlier().some((a) => a !== ''));

  protected tooLong(i: number): boolean {
    return [...(this.texts()[i] ?? '').trim()].length > MAX_ANSWER;
  }

  protected value(event: Event): string {
    return (event.target as HTMLTextAreaElement).value;
  }
}
