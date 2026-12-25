import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { NotificationChoice, NotificationTopic } from '../../../gen/schulkern/account/v1/account';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { accountDictionary } from './account.i18n';
import { NotificationChoiceApi } from './notification-choice.api';
import { PushDevice } from './push-device';
import { PushSwitch } from './push-switch';

/** The three ways, in the order of the buttons: the code of the data-e2e hook, the choice, the button's and the confirmation's text. */
const CHOICES: readonly {
  code: string;
  value: NotificationChoice;
  label: I18nKey;
  chosen: I18nKey;
}[] = [
  {
    code: 'IMMEDIATE',
    value: NotificationChoice.NOTIFICATION_CHOICE_IMMEDIATE,
    label: 'account.notify.choice.IMMEDIATE',
    chosen: 'account.notify.chosen.IMMEDIATE',
  },
  {
    code: 'DAILY',
    value: NotificationChoice.NOTIFICATION_CHOICE_DAILY,
    label: 'account.notify.choice.DAILY',
    chosen: 'account.notify.chosen.DAILY',
  },
  {
    code: 'PORTAL',
    value: NotificationChoice.NOTIFICATION_CHOICE_PORTAL,
    label: 'account.notify.choice.PORTAL',
    chosen: 'account.notify.chosen.PORTAL',
  },
];

/**
 * *Benachrichtigungen* (slice 2E.3; REQ-CUST-COMM-011; board Account; UJ-11.S10, E10): per topic of an enabled feature, how the
 * email comes: *Sofort*, *Täglich* (one summary at 18:00) or *Portal* (no email). The entry in the portal always comes, live.
 * Core's own notices (the account, a guardian link, a coach) are no topic and cannot be muted. Without a topic (no feature with
 * notices is on) the section does not show, unless the school has push: its switch stands below the topics (slice 8A.5).
 */
@Component({
  selector: 'sk-notification-choice',
  imports: [Icon, PushSwitch],
  providers: [NotificationChoiceApi, PushDevice],
  templateUrl: './notification-choice.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotificationChoicePanel implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotificationChoiceApi);

  protected readonly push = inject(PushDevice);

  protected readonly choices = CHOICES;
  protected readonly topics = signal<readonly NotificationTopic[]>([]);
  protected readonly texts = cardTexts(['account', accountDictionary]);
  protected readonly ready = signal(false);
  protected readonly failed = signal(false);
  /** The server refused because the session is a demo visitor's (they share one account). */
  protected readonly demo = signal(false);
  protected readonly busy = signal(false);
  /** *Gespeichert: <Thema> · <Wahl>* after a save. */
  protected readonly status = signal('');

  ngOnInit(): void {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.topics.set(await this.api.topics(this.i18n.locale()));
    } catch (error) {
      console.warn('the notification choices did not load', error);
      this.failed.set(true);
    }
    this.ready.set(true);
    // An addition: without an answer the switch does not show, and the choices above still do.
    await this.push.load().catch((error: unknown) => console.warn('the pushes of this device are unknown', error));
  }

  protected async choose(topic: NotificationTopic, choice: NotificationChoice): Promise<void> {
    if (this.busy() || topic.choice === choice) return;
    this.busy.set(true);
    this.failed.set(false);
    this.demo.set(false);
    try {
      const saved = await this.api.choose(topic.topic, choice, this.i18n.locale());
      this.topics.update((all) => all.map((t) => (t.topic === saved.topic ? saved : t)));
      const chosen = CHOICES.find((c) => c.value === saved.choice);
      this.status.set(
        this.i18n.t('account.notify.saved', { topic: saved.label, choice: chosen ? this.i18n.t(chosen.chosen) : '' }),
      );
    } catch (error) {
      console.warn('the notification choice was not saved', error);
      this.status.set('');
      if (isDemoRefusal(error)) this.demo.set(true);
      else this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}

/** A demo session's choice is refused with FAILED_PRECONDITION "demo" (the visitors share the persona's account). */
export function isDemoRefusal(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION && error.message.includes('demo');
}
