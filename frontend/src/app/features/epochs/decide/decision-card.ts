import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, input, output, signal } from '@angular/core';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { Chip } from '../../../ui/chip';
import { numericDate } from '../../../core/people/labels';
import { Icon } from '../../../ui/icon';
import { initials } from '../coach/coach';
import { DecideApi } from './decide.api';
import { firstName, isWaiting, whyLines } from './decisions';

/**
 * The decision card (board decision card of TeacherWeek, TeacherModule and CoachPlans, slice 2C.2;
 * UJ-16.S7, S8, E2, E3): the student, why the enrolment waits, her note, the comment and *Zurückweisen* /
 * *Annehmen*. A rejection needs the comment. After the decision the card reads what was decided, with the
 * comment and who decided, and stays until the page is left.
 */
@Component({
  selector: 'sk-decision-card',
  imports: [Chip, Icon],
  templateUrl: './decision-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DecisionCard {
  protected readonly i18n = inject(I18n);
  private readonly gone = inject(DestroyRef);
  private readonly api = inject(DecideApi);
  private readonly session = inject(SessionStore);

  readonly item = input.required<PendingEnrolment>();
  /** The enrolment as decided, for the list that keeps the card. */
  readonly decided = output<PendingEnrolment>();

  protected readonly comment = signal('');
  protected readonly missing = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal(false);
  protected readonly st = EnrolmentStatus;

  protected readonly waiting = computed(() => isWaiting(this.item()));
  protected readonly name = computed(() => firstName(this.item().studentName));
  protected readonly why = computed(() => whyLines(this.i18n, this.item()));
  /** "Wartet seit 07.10.": the day the enrolment started to wait. */
  protected readonly since = computed(() => {
    const d = this.item().waitingSince;
    return d ? this.i18n.t('epochs.decide.since', { date: numericDate(d).slice(0, 6) }) : '';
  });
  protected readonly initials = computed(() => initials(this.item().studentName));
  protected readonly who = computed(() => {
    const i = this.item();
    return i.coachName ? this.i18n.t('epochs.decide.who', { class: i.className, coach: i.coachName }) : i.className;
  });
  /** Who is told: the student, her parents and, unless the reader is her coach, the coach. */
  protected readonly informed = computed(() => {
    const i = this.item();
    const coach = i.coachName && i.coachName !== this.session.name() ? i.coachName : '';
    return this.i18n.t(coach ? 'epochs.decide.informed.coach' : 'epochs.decide.informed', { name: this.name(), coach });
  });
  protected readonly by = computed(() => {
    const i = this.item();
    return i.decisionComment
      ? this.i18n.t('epochs.decide.by', { name: i.decidedByName, comment: i.decisionComment })
      : i.decidedByName;
  });
  protected readonly stateKey = computed(() => {
    switch (this.item().status) {
      case EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED:
        return 'epochs.decide.state.accepted';
      case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
        return 'epochs.decide.state.requested';
      case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
        return 'epochs.decide.state.waitlisted';
      case EnrolmentStatus.ENROLMENT_STATUS_REJECTED:
        return 'epochs.decide.state.rejected';
      default:
        return 'epochs.decide.state.pending';
    }
  });

  protected typed(event: Event): void {
    this.comment.set((event.target as HTMLTextAreaElement).value);
    this.missing.set(false);
  }

  protected async decide(accept: boolean): Promise<void> {
    if (this.busy() || !this.waiting()) return;
    const comment = this.comment().trim();
    if (!accept && !comment) {
      this.missing.set(true);
      return;
    }
    this.busy.set(true);
    try {
      const done = await this.api.decide(crypto.randomUUID(), this.item().enrolmentId, accept, comment);
      this.error.set(false);
      // A live change may have taken the card meanwhile: then nobody listens any more.
      if (done && !this.gone.destroyed) this.decided.emit(done);
    } catch {
      this.error.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
