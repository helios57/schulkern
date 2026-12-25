import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { ChildField, ChildValue } from '../../../gen/schulkern/core/v1/family_form';
import { I18n } from '../i18n/i18n';
import { linesOf } from './values';

/** What a field of a child holds, as text (slice 9B.18). Compared with another value, a line that the other one does not have stands out. */
@Component({
  selector: 'sk-child-value',
  template: `
    @for (l of lines(); track $index) {
      <span class="sk-block sk-wrap-anywhere" [class.sk-strong]="l.fresh" data-e2e="form.value">{{ l.text }}</span>
    } @empty {
      <span class="sk-muted" data-e2e="form.value.none">{{ i18n.t('form.none') }}</span>
    }
  `,
  host: { class: 'sk-block' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ValueView {
  protected readonly i18n = inject(I18n);
  readonly field = input.required<ChildField>();
  readonly value = input<ChildValue>();
  readonly before = input<ChildValue>();
  readonly compare = input(false);

  protected readonly lines = computed(() => {
    const old = this.compare() ? linesOf(this.i18n, this.field(), this.before()) : [];
    return linesOf(this.i18n, this.field(), this.value()).map((text) => ({
      text,
      fresh: this.compare() && !old.includes(text),
    }));
  });
}
