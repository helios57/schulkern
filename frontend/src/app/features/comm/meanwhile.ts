import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import type { TypedNote } from './typed-note';

/** What somebody else wrote since the form was opened, beside the typed text, and why a text was not saved (UJ-04.S95). */
@Component({
  selector: 'sk-meanwhile',
  imports: [Button, Icon],
  template: `
    @if (note().meanwhile(); as m) {
      <div class="sk-banner" role="alert" data-e2e="notes.meanwhile">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          @if (m.text) {
            <strong>{{ i18n.t('rounds.notes.meanwhile', { name: m.by }) }}</strong>
            <span class="sk-pre" data-e2e="notes.meanwhile.text">{{ m.text }}</span>
            <button skButton class="sk-self-start" (click)="note().takeBoth()" data-e2e="notes.meanwhile.both">
              {{ i18n.t('rounds.notes.both') }}
            </button>
          } @else {
            <span>{{ i18n.t('rounds.notes.gone') }}</span>
            <button skButton class="sk-self-start" (click)="note().takeBoth()" data-e2e="notes.meanwhile.both">
              {{ i18n.t('rounds.notes.goon') }}
            </button>
          }
        </div>
      </div>
    }
    @if (note().busy() && !connected()) {
      <p class="sk-error sk-m0" role="status" data-e2e="notes.offline">
        <sk-icon name="alert" />{{ i18n.t('rounds.notes.offline') }}
      </p>
    }
    @if (!note().meanwhile() && note().problem(); as key) {
      <p class="sk-error sk-m0" role="alert" data-e2e="notes.failed"><sk-icon name="alert" />{{ i18n.t(key) }}</p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MeanwhileNote {
  protected readonly i18n = inject(I18n);
  protected readonly connected = inject(SessionStore).connected;
  readonly note = input.required<TypedNote>();
}
