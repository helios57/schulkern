import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { PageOwner } from '../page-owner';

/** Somebody else signed in beside the page before this one (PageOwner): it says so until she closes it. */
@Component({
  selector: 'sk-other-account',
  imports: [Button, Icon],
  template: `
    @if (open() && name()) {
      <div class="sk-banner" role="status" data-e2e="shell.otherAccount">
        <sk-icon name="alert" /><span>{{ i18n.t('shell.otherAccount', { name: name() }) }}</span>
        <button skButton (click)="open.set(false)" data-e2e="shell.otherAccount.close">
          {{ i18n.t('shell.otherAccount.close') }}
        </button>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OtherAccount {
  protected readonly i18n = inject(I18n);
  /** Who is signed in now. */
  readonly name = input('');
  protected readonly open = signal(inject(PageOwner).takeNote());
}
