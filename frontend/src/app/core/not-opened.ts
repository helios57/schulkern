import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { Button } from '../ui/button';
import { Icon } from '../ui/icon';
import { I18n, I18nKey } from './i18n/i18n';
import { NavigationNote, NotOpenedPage } from './navigation-note';
import { PageOwner } from './page-owner';

const TEXTS: Readonly<Record<NotOpenedPage['why'], I18nKey>> = {
  offline: 'shell.notOpened.offline',
  failed: 'shell.notOpened.failed',
  version: 'shell.notOpened.version',
};

/** The same for a part of the open page that an action waited for. */
const PART_TEXTS: Readonly<Record<NotOpenedPage['why'], I18nKey>> = {
  offline: 'shell.notOpened.part.offline',
  failed: 'shell.notOpened.part.failed',
  version: 'shell.notOpened.part.version',
};

/** Why the page she asked for did not open, with *Nochmals öffnen* (NavigationNote); in the shell, the frame of a tablet and the sign-in pages. */
@Component({
  selector: 'sk-not-opened',
  imports: [Button, Icon],
  template: `
    @for (page of pages(); track page) {
      <div [class]="'sk-banner ' + look()" role="alert" data-e2e="shell.notOpened">
        <sk-icon name="alert" /><span data-e2e="shell.notOpened.why">{{
          i18n.t((page.part ? partTexts : texts)[page.why])
        }}</span>
        @if (page.part ? page.why === 'version' : onward() || page.why !== 'offline') {
          <button skButton (click)="navigation.again(page)" data-e2e="shell.notOpened.again">
            {{ i18n.t(page.why === 'version' ? 'shell.notOpened.load' : 'shell.notOpened.again') }}
          </button>
        }
      </div>
    }
  `,
  // The action she tried may stand far down the page: what became of it stays in sight.
  host: { '[class]': "navigation.note()?.part ? 'sk-block sk-pin-top' : ''" },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotOpened {
  protected readonly i18n = inject(I18n);
  protected readonly navigation = inject(NavigationNote);
  protected readonly texts = TEXTS;
  protected readonly partTexts = PART_TEXTS;
  /** The note, as a list of one: a new note is a new element, so a screen reader says it although the words are the same as before. */
  protected readonly pages = computed(() => {
    const page = this.navigation.note();
    return page ? [page] : [];
  });
  /** The page behind the note leads nowhere by itself: the way on stands here also without a connection. */
  readonly onward = input(false);
  /** A class of the frame it stands in. */
  readonly look = input('');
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

/** Somebody else signed in beside the page before this one (PageOwner): it says so until she closes it. Beside NotOpened, because both frames show both: one file to load. */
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
