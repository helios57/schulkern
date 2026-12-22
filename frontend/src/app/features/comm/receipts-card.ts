import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { HouseholdReceipt, ReadReceipts } from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { refusal } from './labels';

/**
 * *Gelesen* (board AnnouncementDetail, states *Lesebestätigung* and *erinnert*; UJ-04.S9): one row per household with the moment the
 * first of its guardians opened the announcement, and the reminder to the others.
 */
@Component({
  selector: 'sk-receipts-card',
  imports: [Button, Chip, Icon],
  templateUrl: './receipts-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReceiptsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  readonly announcementId = input.required<string>();
  readonly receipts = input.required<ReadReceipts>();
  /** A cancelled event and one that has passed remind nobody. */
  readonly open = input(true);
  /** A consent form: the reminder goes to whoever may answer and did not, also when she read it. */
  readonly form = input(false);
  readonly changed = output<ReadReceipts>();

  protected readonly at = zurichDateTime;
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly reminded = signal('');
  protected readonly counter = computed(() =>
    this.i18n.t('comm.read.count', { n: this.receipts().read, of: this.receipts().reachable }),
  );
  /** Whom a reminder reaches: a household without an access gets nothing. */
  protected readonly unread = computed(() =>
    this.receipts().households.filter((h) => !h.readAt && h.guardians.length > 0),
  );
  /** For how many children or households a reminder would go out. */
  protected readonly due = computed(() => (this.form() ? this.receipts().unanswered : this.unread().length));
  /** Who gets the reminder, by name while they are few. */
  protected readonly who = computed(() => {
    if (this.form()) return this.i18n.t('comm.consent.remind.who', { n: this.due() });
    // The mother of half-siblings lives in two households and is told once.
    const names = [...new Set(this.unread().flatMap((h) => h.guardians))];
    if (names.length === 1) return this.i18n.t('comm.read.tell.one', { name: names[0]! });
    return names.length <= 4
      ? this.i18n.t('comm.read.tell', { names: names.join(', ') })
      : this.i18n.t('comm.read.tell.many', { n: this.unread().length });
  });

  protected names(h: HouseholdReceipt): string {
    const absent = h.withoutAccess.map((name) => this.i18n.t('comm.read.absent', { name }));
    return [...h.guardians, ...absent].join(', ');
  }

  protected async remind(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      const answer = await this.api.remind(this.announcementId(), zurichDateTime(this.receipts().remindedAt));
      const one = answer.reminded === 1;
      const form = one ? 'comm.consent.reminded.one' : 'comm.consent.reminded.many';
      const key = this.form() ? form : one ? 'comm.read.reminded.one' : 'comm.read.reminded.many';
      this.reminded.set(this.i18n.t(key, { n: answer.reminded }));
      this.changed.emit(answer.receipts!);
    } catch (error) {
      this.error.set(refusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
