import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  Announcement,
  AnnouncementState,
  ChildRegistration,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { ConsentsApi } from './consents.api';
import { Decisions, askedAgain, ownDecision } from './decisions';
import { CONSENT, isStale, refusal } from './labels';

/**
 * The answer to a consent form for one child (board AnnouncementDetail; UJ-04.E3, E54, E55): every guardian with consent authority agrees
 * or not and may change it later, and one no is enough; everybody else reads what holds, with the sentence why.
 */
@Component({
  selector: 'sk-consent-card',
  imports: [Button, Chip, Decisions, Icon, RouterLink],
  templateUrl: './consent-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConsentCard {
  readonly announcement = input.required<Announcement>();
  readonly child = input.required<ChildRegistration>();
  readonly changed = output<ChildRegistration>();
  /** The author changed the form since the page read it. */
  readonly outdated = output<void>();
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ConsentsApi);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly editing = signal(false);
  protected readonly state = computed(() => CONSENT[this.child().state]!);
  protected readonly answered = computed(() => this.child().state !== RegistrationState.REGISTRATION_STATE_OPEN);
  protected readonly own = computed(() => ownDecision(this.child().decisions)?.agrees);
  protected readonly again = computed(() => askedAgain(this.child().decisions));
  protected readonly withdrawn = computed(
    () => this.announcement().state === AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED,
  );

  protected async answer(agrees: boolean): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    const { id, content } = this.announcement();
    try {
      this.changed.emit(await this.api.answer(id, content!.consent!.version, this.child(), agrees));
      this.editing.set(false);
    } catch (error) {
      if (isStale(error)) this.outdated.emit();
      this.error.set(isStale(error) ? this.i18n.t('comm.consent.stale') : refusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
