import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { I18n } from '../../core/i18n/i18n';
import { Icon } from '../../ui/icon';
import { commDictionary } from './comm.i18n';

/**
 * The communication in the account of a guardian (board Account): the ways to *Einwilligungen* (UJ-04.S5) and to *Telefonnummern zum Abmachen*
 * (UJ-04.S12). The account page loads this card only while the feature is on.
 */
@Component({
  selector: 'sk-comm-guardian-card',
  imports: [Icon, RouterLink],
  template: `
    @if (ready()) {
      @for (l of links; track l.id) {
        <a class="sk-card sk-account-card sk-ac-link" [routerLink]="l.path" [attr.data-e2e]="'account.' + l.id">
          <span class="sk-grow">
            <span class="sk-strong sk-block">{{ i18n.t(l.title) }}</span>
            <span class="sk-sm sk-muted sk-block">{{ i18n.t(l.text) }}</span>
          </span>
          <sk-icon name="chevron" />
        </a>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CommGuardianCard {
  protected readonly i18n = inject(I18n);
  protected readonly ready = signal(false);
  protected readonly links = [
    { id: 'consents', path: '/post/consents', title: 'comm.consents', text: 'comm.consents.card' },
    { id: 'phones', path: '/post/phones', title: 'comm.phones.title', text: 'comm.phones.card' },
  ] as const;

  constructor() {
    void this.i18n.register('comm', commDictionary).then(() => this.ready.set(true));
  }
}
