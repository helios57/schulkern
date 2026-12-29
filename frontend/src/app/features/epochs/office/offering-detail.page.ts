import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { SessionStore } from '../../../core/rpc/session.store';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GetOfferingEnrolmentsResponse } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { DecideApi } from '../decide/decide.api';
import { DecisionCard } from '../decide/decision-card';
import { DecisionList } from '../decide/decisions';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { numericDate } from '../../../core/people/labels';
import { BackLink } from '../../../core/back-link';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { ListDownloads } from '../exports/list-downloads';
import { ModulesApi } from '../teacher/modules.api';
import { roomText, slotText } from '../teacher/offering-labels';
import { enrolledText, placesText, stateLook, workloadText } from './catalog';
import { EnrolmentsApi } from './enrolments.api';
import { CancelPanel } from './cancel-panel';
import { SeveralPanel } from './several-panel';
import { rulesText } from './enrolments';

/**
 * One offering for the office (board OfferingDetail; slice 2A.7): its state, time, room, teachers,
 * places and enrolments, live; the school admin opens the offering form from here. Slice 2B.6 adds the
 * participants, the waitlist in lottery order and the time of the draw (UJ-02.S9). Slice 2D.3 adds, for the school admin,
 * cancelling the offering (UJ-17.S40, E18).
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
  protected readonly rulesText = (o: Offering) => rulesText(this.i18n, o.ruleCount);

  /** The school admin changes enrolments; the secretary only reads (PROFILES §3). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly max = computed(() => this.offering()?.fields?.maxParticipants ?? 0);
  protected readonly over = computed(() => this.max() > 0 && (this.offering()?.enrolled ?? 0) > this.max());
  /** The school admin acts on a released offering: add, cancel (slices 2D.3, 2D.5). */
  protected readonly actions = computed(
    () => this.admin() && this.offering()?.status === OfferingStatus.OFFERING_STATUS_RELEASED,
  );
  protected readonly isCancelled = computed(() => this.offering()?.status === OfferingStatus.OFFERING_STATUS_CANCELLED);
  protected readonly cancelledNote = signal('');

  protected readonly decided = computed(() =>
    this.decisions.items().filter((i) => i.status !== EnrolmentStatus.ENROLMENT_STATUS_PENDING),
  );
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

  /** Several students were enrolled in one step (slice 2D.5): the page shows the roster the run left. */
  protected onSeveral(answer: GetOfferingEnrolmentsResponse): void {
    this.roster.set(answer);
  }

  /** The offering is cancelled: the page reads it again (*Abgesagt*, no participants any more). */
  protected readonly onCancelled = async (o: Offering): Promise<void> => {
    this.cancelledNote.set(this.i18n.t('epochs.cancel.done', { title: this.title() || o.moduleTitle }));
    await this.load();
  };
}
