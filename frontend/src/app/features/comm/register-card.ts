import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal } from '@angular/core';
import {
  Announcement,
  AnnouncementState,
  ChildRegistration,
  LateRequest,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value, zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { STATES, isStale, refusal } from './labels';

/**
 * The registration of one child for an event (board AnnouncementDetail; UJ-04.S1, E8): the questions and the two answers, what holds, and
 * after the deadline the request to the author. A guardian without custody reads the state and has no button.
 */
@Component({
  selector: 'sk-register-card',
  imports: [Button, Chip, Field, Icon, Input],
  templateUrl: './register-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RegisterCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  readonly announcement = input.required<Announcement>();
  readonly child = input.required<ChildRegistration>();
  readonly changed = output<ChildRegistration>();

  protected readonly value = value;
  protected readonly at = zurichDateTime;
  protected readonly date = numericDate;
  protected readonly states = STATES;
  protected readonly editing = signal(false);
  protected readonly answers = signal<readonly (boolean | undefined)[]>([]);
  protected readonly message = signal('');
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly questions = computed(() => this.announcement().content?.event?.questions ?? []);
  protected readonly late = computed(() => this.announcement().afterDeadline);
  protected readonly gone = computed(
    () => this.announcement().state === AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED,
  );
  protected readonly registered = computed(
    () => this.child().state === RegistrationState.REGISTRATION_STATE_REGISTERED,
  );
  /** The child is registered until a request is decided. */
  protected readonly holds = computed(() => this.child().holds === RegistrationState.REGISTRATION_STATE_REGISTERED);
  protected readonly requested = computed(() => this.child().state === RegistrationState.REGISTRATION_STATE_REQUESTED);
  /**
   * The form shows until there is an answer, and again when the family changes it, also when the author moved the deadline while a request
   * waited: then the answer holds at once.
   */
  protected readonly form = computed(
    () =>
      this.child().mayAnswer &&
      !(this.requested() && this.late()) &&
      (this.editing() || this.requested() || this.child().state === RegistrationState.REGISTRATION_STATE_OPEN),
  );

  constructor() {
    // Other questions need other answers.
    let known = '';
    effect(() => {
      const questions = JSON.stringify(this.questions());
      if (known && known !== questions) this.answers.set([]);
      known = questions;
    });
  }

  /** What another guardian asks for: "Reto Wyss, 03.10.2026, 09:14: abmelden". */
  protected other(q: LateRequest): string {
    const answers = q.answers.map((yes, i) => `${this.questions()[i]} ${this.i18n.t(yes ? 'comm.yes' : 'comm.no')}`);
    const what = this.i18n.t(q.asksToCome ? 'comm.register.asks.come' : 'comm.register.asks.off');
    return `${q.byName}, ${zurichDateTime(q.at)}: ${[what, ...answers].join(' · ')}`;
  }

  protected edit(): void {
    this.answers.set(this.child().answers);
    this.message.set('');
    this.error.set('');
    this.tried.set(false);
    this.editing.set(true);
  }

  protected pick(index: number, yes: boolean): void {
    this.answers.update((all) => this.questions().map((_, i) => (i === index ? yes : all[i])));
  }

  protected open(index: number): boolean {
    return this.tried() && this.answers()[index] === undefined;
  }

  protected register(): Promise<void> {
    this.tried.set(true);
    const answers = this.questions().map((_, i) => this.answers()[i]);
    if (answers.includes(undefined)) return Promise.resolve();
    return this.send(() => this.answer(true, answers as boolean[]));
  }

  protected decline(): Promise<void> {
    return this.send(() => this.answer(false, []));
  }

  protected withdraw(): Promise<void> {
    return this.send(() => this.api.withdraw(this.announcement().id, this.child()));
  }

  private answer(coming: boolean, answers: boolean[]): Promise<ChildRegistration> {
    return this.api.register(this.announcement(), this.child(), coming, answers, this.message());
  }

  private async send(call: () => Promise<ChildRegistration>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      const child = await call();
      this.editing.set(false);
      this.tried.set(false);
      this.changed.emit(child);
    } catch (error) {
      this.error.set(isStale(error) ? this.i18n.t('comm.register.stale') : refusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
