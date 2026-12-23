import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { School } from '../../core/school';
import { Icon } from '../../ui/icon';

/** On the public demo everybody reads what a visitor types: the pages of the logins say so (REQ-TECH-QA-012). It refuses nothing. */
@Component({
  selector: 'sk-logins-demo',
  imports: [Icon],
  template: `
    @if (school.testing()?.demo) {
      <div class="sk-banner" role="note" data-e2e="logins.demo">
        <sk-icon name="alert" /><span>{{ i18n.t('logins.demo') }}</span>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DemoWarning {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
}
