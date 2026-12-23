import { ChangeDetectionStrategy, Component, booleanAttribute, inject, input } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';

/**
 * What stands on paper when somebody prints a page of the logins with the browser: this sentence alone (logins.css, `sk-lg-private`). A sheet with an
 * uncovered password, a birth date and a number would be a slip that no log knows; the slips come from the server.
 */
@Component({
  selector: 'sk-logins-print-hint',
  template: `<p class="sk-m0" data-e2e="logins.paper">
    {{ i18n.t(family() ? 'logins.paper.family' : 'logins.paper') }}
  </p>`,
  host: { class: 'sk-lg-paper' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PrintHint {
  protected readonly i18n = inject(I18n);
  readonly family = input(false, { transform: booleanAttribute });
}
