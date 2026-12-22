import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetPhoneShareResponse, PhoneShareChild } from '../../../gen/schulkern/comm/v1/phone_list';
import { Phone, PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { value } from '../../core/people/labels';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { commDictionary } from './comm.i18n';
import { PhoneApi } from './phone.api';

const KINDS: Readonly<Record<number, I18nKey>> = {
  [PhoneKind.PHONE_KIND_MOBILE]: 'comm.phones.mobile',
  [PhoneKind.PHONE_KIND_PRIVATE]: 'comm.phones.private',
  [PhoneKind.PHONE_KIND_WORK]: 'comm.phones.work',
};

/**
 * The communication in the account of a guardian: the way to *Einwilligungen* (UJ-04.S5) and *Telefonliste der Klasse* (board Account;
 * REQ-CUST-COMM-017; UJ-04.S12, E53): she chooses and sees the number, reads what the list shows and who reads it, and then agrees for each
 * child; one click withdraws it. The account page loads this card only while the feature is on.
 */
@Component({
  selector: 'sk-phone-share-card',
  imports: [Field, Icon, Input, RouterLink],
  providers: [PhoneApi],
  templateUrl: './phone-share-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneShareCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  protected readonly value = value;
  protected readonly format = formatPhone;
  protected readonly ready = signal(false);
  protected readonly data = signal<GetPhoneShareResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly said = signal('');
  private readonly chosen = signal(PhoneKind.PHONE_KIND_UNSPECIFIED);
  /** The number she agrees to share: the one she chose, else her first. */
  protected readonly phone = computed<Phone | undefined>(() => {
    const phones = this.data()?.phones ?? [];
    return phones.find((p) => p.kind === this.chosen()) ?? phones[0];
  });

  constructor() {
    void this.i18n.register('comm', commDictionary).then(() => this.ready.set(true));
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private latest = 0;

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const data = await this.api.share();
      if (call !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      // What she shares is not known: no number stands here as if it held.
      if (call !== this.latest) return;
      this.data.set(undefined);
      this.failed.set(true);
    }
  }

  protected choose(kind: string): void {
    this.chosen.set(Number(kind));
  }

  /** "Handy +41 79 000 11 22". */
  protected label(p: Phone): string {
    return `${this.i18n.t(KINDS[p.kind] ?? 'comm.phones.mobile')} ${formatPhone(p.number)}`;
  }

  /**
   * The switch shows what the server holds and moves only with it. So a click on one that is on always withdraws, also after a failed
   * attempt, and never shares another number.
   */
  protected async flip(event: Event, child: PhoneShareChild): Promise<void> {
    event.preventDefault();
    const phone = this.phone();
    if (this.busy() || (!child.number && !phone)) return;
    this.busy.set(true);
    this.error.set('');
    this.said.set('');
    try {
      await this.api.set(child, child.number ? undefined : phone, this.data()!.textVersion);
      const key = child.number ? 'comm.phones.withdrawn' : 'comm.phones.shared';
      this.said.set(this.i18n.t(key, { name: child.firstName }));
    } catch (error) {
      const stale = error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
      this.error.set(this.i18n.t(stale ? 'comm.phones.error.stale' : 'comm.error.other'));
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }
}
