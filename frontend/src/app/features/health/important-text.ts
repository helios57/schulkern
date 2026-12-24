import { ChangeDetectionStrategy, Component, inject, input, model } from '@angular/core';
import type { SealedText } from '../../../gen/schulkern/health/v1/health';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Field, Input } from '../../ui/field';

/** Whether a text does not open now and may come back: nothing may be written over it. One that the operator gave up is entered anew. */
export const locked = (text: SealedText | undefined): boolean => !!text?.unreadable && !text.givenUp;

/** What stands in the place of a text that does not open. */
export const closedKey = (text: SealedText | undefined): I18nKey =>
  text?.givenUp ? 'health.important.givenUp' : 'health.important.unreadable';

/** The longest text, as the server takes it. */
export const MAX_IMPORTANT = 500;

/** What somebody types, bound to the child and the version it was opened on: a live change never resets it. */
export interface ImportantDraft {
  readonly studentId: string;
  readonly rowVersion: bigint;
  /** The version of the open report on the screen, 0 for none; the school has no use for it. */
  readonly reportVersion?: bigint;
  readonly key: string;
  readonly text: string;
}

/** The field of the important information, for the school and for the family (board PersonDetail, HealthProfile). */
@Component({
  selector: 'sk-important-field',
  imports: [Field, Input],
  template: `
    <sk-field [label]="i18n.t('health.important.title')" [help]="i18n.t('health.important.help')">
      <textarea
        skInput
        rows="4"
        [attr.maxlength]="max"
        [readOnly]="held()"
        [value]="text()"
        (input)="text.set(value($event))"
        data-e2e="important.text"
      ></textarea>
    </sk-field>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ImportantField {
  protected readonly i18n = inject(I18n);
  protected readonly value = value;
  protected readonly max = MAX_IMPORTANT;
  readonly text = model.required<string>();
  /** A save is under way: what is typed now would be lost with the form. */
  readonly held = input(false);
}

/** The text as it stands, highlighted: a sign and a frame, so it is seen without colour too. What does not open is said, never left empty. */
@Component({
  selector: 'sk-important-shown',
  template: `
    @if (text()?.unreadable) {
      <p class="sk-error sk-m0" data-e2e="important.unreadable">{{ i18n.t(closedKey(text())) }}</p>
    } @else if (text()?.text) {
      <p class="sk-hp-important sk-hp-text sk-wrap-anywhere" data-e2e="important.shown">{{ text()?.text }}</p>
    } @else {
      <p class="sk-sm sk-muted sk-m0" data-e2e="important.none">{{ i18n.t('health.important.none') }}</p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ImportantShown {
  protected readonly i18n = inject(I18n);
  protected readonly closedKey = closedKey;
  readonly text = input<SealedText>();
}
