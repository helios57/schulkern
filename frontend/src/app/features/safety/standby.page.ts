import { ChangeDetectionStrategy, Component, DOCUMENT, DestroyRef, inject } from '@angular/core';
import { alarmOwner } from '../../core/alarm-mark';
import { AuthService } from '../../core/auth/auth.service';
import { I18n } from '../../core/i18n/i18n';
import { PageOwner } from '../../core/page-owner';
import { AlarmDesk } from './alarm-desk';
import { AssemblyList } from './assembly-list';

/**
 * How often it asks for the server. Many a network comes back without a word of the device (the Wi-Fi was there all the time, only the internet was not), and
 * somebody waits to send her ticks.
 */
const ASK_MS = 1000;
/** How long one question may take: the network of a schoolyard is slow, and an answer that comes late is one. */
const ANSWER_MS = 10_000;

/**
 * The running alarm on a phone that has dropped the page while there is no network (board AssemblyPoint; UJ-09.S90): the list that this device keeps, and
 * nothing else of the portal. With the network the page of the alarm opens by itself and sends what waits.
 */
@Component({
  selector: 'sk-standby-page',
  imports: [AssemblyList],
  template: `
    @for (view of desk.all(); track view.alarm.id) {
      <sk-assembly-list class="sk-vstack" [view]="view" [signedIn]="false" />
    } @empty {
      <h1 class="sk-h1">{{ i18n.t('alarm.title') }}</h1>
    }
    <p class="sk-card sk-m0" role="note" data-e2e="alarm.standby">{{ i18n.t('alarm.standby') }}</p>
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StandbyPage {
  protected readonly i18n = inject(I18n);
  private readonly auth = inject(AuthService);
  private readonly document = inject(DOCUMENT);
  protected readonly desk = this.ofItsOwner();

  constructor() {
    const view = this.document.defaultView!;
    const ask = () => void this.goOn();
    const timer = setInterval(ask, ASK_MS);
    view.addEventListener('online', ask);
    inject(DestroyRef).onDestroy(() => {
      clearInterval(timer);
      view.removeEventListener('online', ask);
    });
  }

  /** The page belongs to whoever has counted here: the server refuses what is sent in another name. */
  private ofItsOwner(): AlarmDesk {
    inject(PageOwner).claim(alarmOwner());
    return inject(AlarmDesk);
  }

  private asking = false;

  /** The server answers again: her own page opens, or the sign-in. One question at a time. */
  private async goOn(): Promise<void> {
    if (this.asking) return;
    this.asking = true;
    try {
      await this.auth.session(ANSWER_MS);
    } catch {
      this.asking = false; // still nobody there
      return;
    }
    const alarm = this.desk.all()[0];
    // Without an alarm the page opens that she had asked for.
    if (alarm) this.document.location.assign(`/attendance/assembly/${alarm.alarm.id}`);
    else this.document.location.reload();
  }
}
