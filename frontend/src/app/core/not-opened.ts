import { ChangeDetectionStrategy, Component, effect, inject, input, untracked } from '@angular/core';
import { Button } from '../ui/button';
import { Icon } from '../ui/icon';
import { I18n, I18nKey } from './i18n/i18n';
import { NavigationNote, NotOpenedPage } from './navigation-note';

const TEXTS: Readonly<Record<NotOpenedPage['why'], I18nKey>> = {
  offline: 'shell.notOpened.offline',
  failed: 'shell.notOpened.failed',
  version: 'shell.notOpened.version',
};

/** Why the page she asked for did not open, with *Nochmals öffnen* (NavigationNote); in the shell, the frame of a tablet and the sign-in pages. */
@Component({
  selector: 'sk-not-opened',
  imports: [Button, Icon],
  template: `
    @if (navigation.note(); as page) {
      <div class="sk-banner" [class.sk-dv-note]="tablet()" role="alert" data-e2e="shell.notOpened">
        <sk-icon name="alert" /><span data-e2e="shell.notOpened.why">{{ i18n.t(texts[page.why]) }}</span>
        @if (onward() || page.why !== 'offline') {
          <button skButton (click)="navigation.again(page)" data-e2e="shell.notOpened.again">
            {{ i18n.t(page.why === 'version' ? 'shell.notOpened.load' : 'shell.notOpened.again') }}
          </button>
        }
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotOpened {
  protected readonly i18n = inject(I18n);
  protected readonly navigation = inject(NavigationNote);
  protected readonly texts = TEXTS;
  /** The page behind the note leads nowhere by itself: the way on stands here also without a connection. */
  readonly onward = input(false);
  /** In the frame of a tablet, whose notes stand apart from its edges. */
  readonly tablet = input(false);
  /** There is a connection: once it is back, nothing keeps her from trying again. */
  readonly connected = input(false);

  constructor() {
    let before = true;
    effect(() => {
      const connected = this.connected();
      if (connected && !before && untracked(this.navigation.note)?.why === 'offline') this.navigation.note.set(null);
      before = connected;
    });
  }
}
