// A pass control of ci/selftest.sh, not product code: the kind of page slice K2 writes. The text
// gate, the colour gate, ESLint and Prettier must pass it untouched. It is linted in
// frontend/src/app/selftest-planted, so its imports are written from there; it is never compiled
// (the dictionary "auth" and its keys arrive with the slice).
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { I18n } from '../core/i18n/i18n';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { Chip } from '../ui/chip';
import { Field, Input } from '../ui/field';
import { Icon } from '../ui/icon';
import { AuthService, RpcError } from './auth.service';

type State = 'idle' | 'sending' | 'sent' | 'failed';
type Problem = 'email' | 'rate' | 'server';

/** What the keyboard reaches in the card; the focus goes back to the first one after a failure. */
const FOCUSABLE = 'a[href], button, input';
const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/** The login page: a person asks for a single-use link by email (UJ-01). */
@Component({
  selector: 'sk-login-page',
  imports: [DatePipe, RouterLink, Button, Card, Chip, Field, Icon, Input],
  templateUrl: './login.page.html',
  host: { class: 'sk-narrow', '(keydown.escape)': 'reset()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginPage {
  protected readonly i18n = inject(I18n);
  private readonly auth = inject(AuthService);
  private readonly element = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly email = signal('');
  protected readonly state = signal<State>('idle');
  protected readonly problem = signal<Problem | null>(null);
  protected readonly attempts = signal(0);
  /** When the server sent the link: its time, not the device's. */
  protected readonly sentAt = signal<Date | null>(null);
  protected readonly online = computed(() => this.auth.online());
  protected readonly limit = 3;

  protected async send(event: Event): Promise<void> {
    event.preventDefault();
    if (this.state() === 'sending') return;
    const address = this.email().trim();
    if (!ADDRESS.test(address)) {
      this.fail('email');
      return;
    }
    this.state.set('sending');
    this.problem.set(null);
    try {
      const sent = await this.auth.requestLink(address, this.i18n.locale());
      this.sentAt.set(sent.at);
      this.attempts.update((count) => count + 1);
      this.state.set('sent');
    } catch (error) {
      this.fail(error instanceof RpcError && error.code === 'RESOURCE_EXHAUSTED' ? 'rate' : 'server');
    }
  }

  protected reset(): void {
    this.state.set('idle');
    this.problem.set(null);
  }

  private fail(problem: Problem): void {
    this.problem.set(problem);
    this.state.set(problem === 'email' ? 'idle' : 'failed');
    this.element.nativeElement.querySelector<HTMLElement>(FOCUSABLE)?.focus();
  }
}
