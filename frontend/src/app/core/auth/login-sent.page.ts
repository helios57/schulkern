import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { AuthService, LinkAnswer } from './auth.service';
import { SignIn } from './sign-in';

/** The status line under "send again": which text, with which values. */
export interface ResendStatus {
  key: I18nKey;
  params: Record<string, string | number>;
}

/**
 * What the status line says about the server's answer to "send again": a link was sent and how
 * many remain, or it was the last of this hour, or the hour's links are used up (UJ-01.S6, UJ-01.E7).
 */
export function resendStatus(answer: LinkAnswer): ResendStatus {
  const next = answer.nextAt ? zurichTime(answer.nextAt) : '';
  if (!answer.sent) return { key: 'auth.sent.status.limited', params: { next } };
  const time = zurichTime(answer.at);
  if (answer.remaining === 0) return { key: 'auth.sent.status.last', params: { time, next } };
  return answer.remaining === 1
    ? { key: 'auth.sent.status.one', params: { time } }
    : { key: 'auth.sent.status.other', params: { time, count: answer.remaining } };
}

/**
 * The page after a sign-in link was asked for (board LoginSent, state "link sent"). It says the
 * same for every address: whether an account exists is never told (UJ-01.E1).
 */
@Component({
  selector: 'sk-login-sent-page',
  imports: [Button, Icon, RouterLink],
  templateUrl: './login-sent.page.html',
  host: { class: 'sk-auth sk-auth--tight', 'aria-labelledby': 'sk-login-sent-title', role: 'region' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginSentPage implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly auth = inject(AuthService);
  private readonly signIn = inject(SignIn);
  private readonly navigation = inject(NavigationNote);

  protected readonly email = computed(() => this.auth.pending()?.email ?? '');
  /** The lead sentence around the address, which is shown in bold: [before, after]. */
  protected readonly lead = computed(() => this.i18n.t('auth.sent.lead').split('{email}'));
  protected readonly sending = signal(false);
  /** The answer the status line reports: of "send again", or of a first request that was over the limit. */
  private readonly reported = signal<LinkAnswer | 'failed' | null>(null);
  protected readonly status = computed(() => {
    const answer = this.reported();
    if (answer === null) return '';
    if (answer === 'failed') return this.i18n.t('auth.failed');
    const { key, params } = resendStatus(answer);
    return this.i18n.t(key, params);
  });

  ngOnInit(): void {
    const pending = this.auth.pending();
    if (!pending) {
      // Opened without a request (a reload, a bookmark): back to the form.
      void this.navigation.goTo('/login', { replaceUrl: true });
    } else if (!pending.answer.sent) {
      this.reported.set(pending.answer);
    }
  }

  protected async resend(): Promise<void> {
    if (this.sending()) return;
    this.sending.set(true);
    try {
      this.reported.set(await this.signIn.requestLink(this.email()));
    } catch {
      this.reported.set('failed');
    } finally {
      this.sending.set(false);
    }
  }
}
