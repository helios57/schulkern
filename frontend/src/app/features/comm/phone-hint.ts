import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink } from '@angular/router';
import { filter, map } from 'rxjs';
import { GetPhoneEntriesResponse } from '../../../gen/schulkern/comm/v1/phone_list';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { Button } from '../../ui/button';
import { commDictionary } from './comm.i18n';
import { PhoneApi } from './phone.api';
import { readersText } from './phone-readers';

/**
 * What the office entered on *Telefonnummern zum Abmachen* for her child since she last looked (REQ-CUST-COMM-017; UJ-04.S64): the same three points as
 * before a release of her own, and the way to withdraw it. The shell shows it on every page of a guardian until she confirms it.
 */
@Component({
  selector: 'sk-phone-hint',
  imports: [Button, RouterLink],
  providers: [PhoneApi],
  template: `
    @if (ready() && news().length > 0 && !here()) {
      <section class="sk-card sk-vstack" aria-labelledby="ph-hint" data-e2e="phones.hint">
        <h2 class="sk-h3 sk-m0" id="ph-hint">{{ i18n.t('comm.phones.hint') }}</h2>
        @for (c of news(); track c.name) {
          <p class="sk-m0" data-e2e="phones.hint.child">{{ c.name }}: {{ c.numbers }}</p>
          <ul class="sk-m0 sk-sm">
            <li>{{ i18n.t('comm.phones.agree.shows') }}</li>
            <li>{{ i18n.t('comm.phones.agree.readers', { readers: c.readers }) }}</li>
            <li>{{ i18n.t('comm.phones.agree.withdraw') }}</li>
          </ul>
        }
        <div class="sk-actions">
          <a skButton [type]="null" routerLink="/post/phones" data-e2e="phones.hint.open">{{
            i18n.t('comm.phones.hint.open')
          }}</a>
          <button skButton variant="primary" [disabled]="busy()" (click)="confirm()" data-e2e="phones.hint.ok">
            {{ i18n.t('comm.phones.hint.ok') }}
          </button>
        </div>
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert">{{ i18n.t('comm.error.other') }}</p>
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneHint {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  private readonly router = inject(Router);
  protected readonly ready = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly data = signal<GetPhoneEntriesResponse | undefined>(undefined);
  /** On the page of the list the entry itself says who made it. */
  protected readonly here = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url.startsWith('/post/phones')),
    ),
    { initialValue: this.router.url.startsWith('/post/phones') },
  );
  protected readonly news = computed(() => {
    const d = this.data();
    return (d?.children ?? [])
      .map((c) => {
        const entries = c.entries.filter((e) => e.new);
        return {
          name: c.name,
          readers: readersText(this.i18n, c, d!.per),
          numbers: entries.map((e) => `${e.label} ${formatPhone(e.number)}`).join(', '),
          read: entries.map(({ id, version }) => ({ id, version })),
        };
      })
      .filter((c) => c.numbers);
  });

  constructor() {
    void this.i18n.register('comm', commDictionary).then(() => this.ready.set(true));
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.entries('').then(
          (d) => {
            if (call === latest) this.data.set(d);
          },
          (error: unknown) => console.warn('what the office entered did not load', error),
        ),
      );
    });
  }

  protected async confirm(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      await this.api.confirm(this.news().flatMap((c) => c.read));
      this.failed.set(false);
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      console.warn('the entries were not confirmed', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
