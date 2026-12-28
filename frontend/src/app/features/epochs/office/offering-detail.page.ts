import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { SessionStore } from '../../../core/rpc/session.store';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { GetOfferingEnrolmentsResponse, MoveTarget } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { DecideApi } from '../decide/decide.api';
import { DecisionCard } from '../decide/decision-card';
import { DecisionList } from '../decide/decisions';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { numericDate, value } from '../../../core/people/labels';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ListDownloads } from '../exports/list-downloads';
import { ModulesApi } from '../teacher/modules.api';
import { roomText, slotText } from '../teacher/offering-labels';
import { offeringPriority } from '../priority';
import { enrolledText, placesText, stateLook, workloadText } from './catalog';
import { EnrolmentsApi } from './enrolments.api';
import { CancelPanel } from './cancel-panel';
import { SeveralPanel } from './several-panel';
import { candidateText, rulesText, targetFull, targetText } from './enrolments';

/**
 * One offering for the office (board OfferingDetail; slice 2A.7): its state, time, room, teachers,
 * places and enrolments, live; the school admin opens the offering form from here. Slice 2B.6 adds the
 * participants, the waitlist in lottery order, the time of the draw and, for the school admin, enrolling
 * over the maximum and adding to the waitlist (UJ-17.S38, S39, UJ-02.S9). Slice 2D.3 adds, for the school admin,
 * moving a participant into another group or an offering of the same window (UJ-17.S37) and cancelling the
 * offering (UJ-17.S40, E18).
 */
const ROLE_KEYS: Record<string, 'shell.role.SCHOOL_ADMIN' | 'epochs.od.wait.role.coach' | 'shell.role.TEACHER'> = {
  admin: 'shell.role.SCHOOL_ADMIN',
  coach: 'epochs.od.wait.role.coach',
  teacher: 'shell.role.TEACHER',
};

@Component({
  selector: 'sk-offering-detail-page',
  imports: [
    BackLink,
    Button,
    CancelPanel,
    Chip,
    DecisionCard,
    Icon,
    ListDownloads,
    PeopleSearch,
    RouterLink,
    SeveralPanel,
  ],
  templateUrl: './offering-detail.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfferingDetailPage {
  protected readonly i18n = inject(I18n);
  /** The lists to download are those of a released offering. */
  protected readonly released = OfferingStatus.OFFERING_STATUS_RELEASED;
  private readonly api = inject(ModulesApi);
  private readonly enrolments = inject(EnrolmentsApi);
  private readonly session = inject(SessionStore);
  private readonly decide = inject(DecideApi);
  /** The enrolments waiting for the school admin's decision, and the ones decided on this page (slice 2C.3). */
  protected readonly decisions = new DecisionList();
  private readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';

  protected readonly roster = signal<GetOfferingEnrolmentsResponse | null>(null);
  protected readonly search = new ListSearch();
  protected readonly participants = computed(() =>
    this.search.find(this.roster()?.participants ?? [], (p) => [p.name, p.className, p.coachName]),
  );
  protected readonly waiting = computed(() =>
    this.search.find(this.roster()?.waitlist ?? [], (q) => [q.name, q.className]),
  );
  protected readonly offering = computed<Offering | null>(() => this.roster()?.offering ?? null);
  protected readonly failed = signal(false);
  protected readonly Status = EnrolmentStatus;
  protected readonly value = value;
  protected readonly candidateText = candidateText;
  protected readonly rulesText = (o: Offering) => rulesText(this.i18n, o.ruleCount);

  /** The school admin changes enrolments; the secretary only reads (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly max = computed(() => this.offering()?.fields?.maxParticipants ?? 0);
  protected readonly full = computed(() => this.max() > 0 && (this.offering()?.enrolled ?? 0) >= this.max());
  protected readonly over = computed(() => this.max() > 0 && (this.offering()?.enrolled ?? 0) > this.max());
  protected readonly canAct = computed(
    () =>
      this.admin() &&
      !!this.roster()?.canAct &&
      this.max() > 0 &&
      this.offering()?.status === OfferingStatus.OFFERING_STATUS_RELEASED,
  );

  /** The school admin acts on a released offering: move, over the maximum, cancel (slice 2D.3). */
  protected readonly actions = computed(
    () => this.admin() && this.offering()?.status === OfferingStatus.OFFERING_STATUS_RELEASED,
  );
  protected readonly isCancelled = computed(() => this.offering()?.status === OfferingStatus.OFFERING_STATUS_CANCELLED);
  protected readonly cancelledNote = signal('');

  /** *In andere Gruppe verschieben* (UJ-17.S37): the confirmed participants (no trial) and the targets. */
  protected readonly moveOpen = signal(false);
  protected readonly movable = computed(() => this.roster()?.participants.filter((p) => !p.trial) ?? []);
  protected readonly targets = computed<readonly MoveTarget[]>(() => this.roster()?.moveTargets ?? []);
  protected readonly moveWho = signal('');
  protected readonly moveTo = signal('');
  protected readonly moveReason = signal('');
  protected readonly moveReasonMissing = signal(false);
  protected readonly moveMessage = signal('');
  protected readonly moveNote = signal('');
  protected readonly moveFailed = signal(false);
  protected readonly targetText = (t: MoveTarget) => targetText(this.i18n, t);
  protected readonly targetFull = targetFull;
  /** A key per intent: a repeated click or a retry moves once; a new pick is a new intent. */
  private moveKey = crypto.randomUUID();

  protected readonly decided = computed(() =>
    this.decisions.items().filter((i) => i.status !== EnrolmentStatus.ENROLMENT_STATUS_PENDING),
  );
  protected readonly who = signal('');
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly note = signal('');
  protected readonly actionFailed = signal(false);
  /** The refusal was NOT_FOUND: the student does not see the offering's grid; the way forward is *Andere Stufe freischalten* (ADR-23). */
  protected readonly actionNotVisible = signal(false);
  protected readonly busy = signal(false);
  protected readonly picked = computed(() => this.roster()?.candidates.find((c) => c.studentId === this.who()));
  protected readonly drawnText = computed(() => {
    const r = this.roster();
    return r?.drawnOn ? this.i18n.t('epochs.od.draw.at', { date: numericDate(r.drawnOn), time: r.drawnAt }) : '';
  });
  /**
   * "8 bestätigt, 2 in den Ersatz Töpfern verschoben, 1 beim Coach. Alle sind informiert." once the draw ran: the
   * result of the run, which a later promotion or removal does not change.
   */
  protected readonly drawStatus = computed(() => {
    const d = this.roster()?.drawResult;
    if (!d || !this.offering()) return '';
    const parts = [this.i18n.t('epochs.od.drawStatus.confirmed', { n: d.confirmed })];
    if (d.moved) {
      parts.push(this.i18n.t('epochs.od.drawStatus.moved', { m: d.moved, names: d.movedTo.join(', ') }));
    }
    if (d.waitlisted > d.moved) {
      parts.push(this.i18n.t('epochs.od.drawStatus.coach', { k: d.waitlisted - d.moved }));
    }
    return `${parts.join(', ')}. ${this.i18n.t('epochs.od.drawStatus.told')}`;
  });
  protected readonly summary = computed(() => {
    const o = this.offering();
    return o
      ? this.i18n.t('epochs.od.summary', { w: o.waitlisted, r: o.requested, p: this.roster()?.pending ?? 0 })
      : '';
  });
  protected readonly teachers = computed(() => this.offering()?.teacherNames.join(', ') ?? '');
  protected readonly look = computed(() => {
    const o = this.offering();
    return o ? stateLook(o) : null;
  });
  protected readonly title = computed(() => {
    const o = this.offering();
    if (!o) return '';
    return o.fields?.groupLabel ? `${o.moduleTitle} · ${o.fields.groupLabel}` : o.moduleTitle;
  });
  protected readonly slotText = (o: Offering) => slotText(this.i18n, o);
  protected readonly roomText = (o: Offering) => roomText(this.i18n, o);
  protected readonly placesText = (o: Offering) => placesText(this.i18n, o);
  protected readonly priority = (o: Offering) => offeringPriority(this.i18n, o);
  protected readonly enrolledText = (o: Offering) => enrolledText(this.i18n, o);
  protected readonly workloadText = (o: Offering) => workloadText(this.i18n, o);

  constructor() {
    effect(() => {
      this.api.changes();
      void untracked(() => this.load());
    });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      this.roster.set(await this.enrolments.roster(this.id));
      if (this.admin()) this.decisions.merge(await this.decide.pending('', this.id, ''));
      this.failed.set(false);
    } catch (error) {
      console.warn('the offering did not load', error);
      this.failed.set(true);
    }
  }

  /** "Karin Tobler (Schulleitung), 12.10.2026: «Mit Ben und seinem Coach besprochen»". */
  protected decidedBy(item: PendingEnrolment): string {
    const who = this.i18n.t('epochs.od.wait.by', {
      name: item.decidedByName,
      role: this.i18n.t(ROLE_KEYS[item.decidedByRole] ?? 'shell.role.SCHOOL_ADMIN'),
      date: numericDate(item.decidedOn),
    });
    return item.decisionComment ? `${who}: «${item.decisionComment}»` : who;
  }

  protected decidedState(item: PendingEnrolment): string {
    // An acceptance that left no free place still reads *Angenommen*: the waitlist is the place, not the verdict.
    return this.i18n.t(
      item.status === EnrolmentStatus.ENROLMENT_STATUS_REJECTED
        ? 'epochs.decide.state.rejected'
        : 'epochs.decide.state.accepted',
    );
  }

  protected pick(id: string): void {
    this.who.set(id);
    this.note.set('');
    this.actionFailed.set(false);
    this.actionNotVisible.set(false);
  }

  /** Enrols the picked student over the maximum; a reason is required, nothing is saved without one. */
  protected async enrolOver(): Promise<void> {
    const student = this.who();
    if (!student || this.busy()) return;
    const reason = this.reason().trim();
    this.reasonMissing.set(reason === '');
    if (reason === '') return;
    await this.act(async () => {
      const answer = await this.enrolments.enrolOverMaximum(crypto.randomUUID(), this.id, student, reason);
      this.note.set(this.i18n.t('epochs.od.done.over', { name: this.picked()?.name ?? '' }));
      this.reason.set('');
      return answer;
    });
  }

  protected async addToWaitlist(): Promise<void> {
    const student = this.who();
    if (!student || this.busy()) return;
    await this.act(async () => {
      const name = this.picked()?.name ?? '';
      const answer = await this.enrolments.addToWaitlist(crypto.randomUUID(), this.id, student);
      this.note.set(this.i18n.t('epochs.od.done.waitlist', { name }));
      return answer;
    });
  }

  protected pickMove(field: 'who' | 'to', id: string): void {
    (field === 'who' ? this.moveWho : this.moveTo).set(id);
    this.moveKey = crypto.randomUUID();
    this.moveNote.set('');
    this.moveFailed.set(false);
  }

  /** Moves the picked participant; without a reason nothing is moved (*Ohne Begründung wird nicht verschoben.*). */
  protected async move(): Promise<void> {
    const student = this.moveWho();
    const target = this.targets().find((t) => t.offeringId === this.moveTo());
    if (!student || !target || this.busy()) return;
    const reason = this.moveReason().trim();
    this.moveReasonMissing.set(reason === '');
    if (reason === '') return;
    const name = this.movable().find((p) => p.studentId === student)?.name ?? '';
    this.busy.set(true);
    try {
      const answer = await this.enrolments.move(
        this.moveKey,
        this.id,
        student,
        target.offeringId,
        reason,
        this.moveMessage().trim(),
      );
      if (answer) this.roster.set(answer);
      this.moveNote.set(this.i18n.t('epochs.od.move.done', { name, title: target.title }));
      this.moveWho.set('');
      this.moveTo.set('');
      this.moveReason.set('');
      this.moveMessage.set('');
      this.moveFailed.set(false);
      this.moveKey = crypto.randomUUID();
    } catch (error) {
      console.warn('the student was not moved', error);
      this.moveNote.set('');
      this.moveFailed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  /** Several students were enrolled in one step (slice 2D.5): the page shows the roster the run left. */
  protected onSeveral(answer: GetOfferingEnrolmentsResponse): void {
    this.roster.set(answer);
  }

  /** The offering is cancelled: the page reads it again (*Abgesagt*, no participants any more). */
  protected readonly onCancelled = async (o: Offering): Promise<void> => {
    this.cancelledNote.set(this.i18n.t('epochs.cancel.done', { title: this.title() || o.moduleTitle }));
    await this.load();
  };

  private async act(run: () => Promise<GetOfferingEnrolmentsResponse | undefined>): Promise<void> {
    this.busy.set(true);
    try {
      const answer = await run();
      if (answer) this.roster.set(answer);
      this.who.set('');
      this.actionFailed.set(false);
    } catch (error) {
      console.warn('the enrolment did not save', error);
      this.note.set('');
      this.actionNotVisible.set(error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND);
      this.actionFailed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
