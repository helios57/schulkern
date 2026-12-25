import { Role } from '../../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { SessionStore } from '../../../core/rpc/session.store';
import { weekLabel } from '../plan/plan-texts';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Candidate } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { GetTeacherOfferingResponse, OfferingParticipant } from '../../../../gen/schulkern/epochs/v1/teacher';
import { OfferingFeedback } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { BackLink } from '../../../core/back-link';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { CompletionPanel } from './completion.panel';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { FeedbackPanel } from './feedback.panel';
import { ListDownloads } from '../exports/list-downloads';
import { DecisionCard } from '../decide/decision-card';
import { RequestList } from '../../../core/requests/request-list';
import { DecisionList } from '../decide/decisions';
import { SeveralPanel } from '../office/several-panel';
import { offeringTitle, tenths } from '../plan/plan';
import { date, slotText } from './offering-labels';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { offeringPriority } from '../priority';
import { TeacherApi } from './teacher.api';

/**
 * One of the teacher's offerings (board TeacherModule, slice 2C.2; UJ-16.S8): the header with time, room and
 * places, the participants (the list grows live) and the enrolments waiting for a decision. The lists as CSV
 * and PDF, the tab *Abschluss* (slice 2F.1) with the completions; the learning goals join with their slice. Live. *Schülerinnen und Schüler hinzufügen* and
 * *Ganze Klasse hinzufügen* (slice 2D.20; UJ-16.S36, S37, E30) for the offering's teachers and the school admin with every
 * student, for a class teacher with the students of her own class and for a coach with her coachees (slice 2E.10; UJ-16.S45, E37), *Ganze Klasse hinzufügen* not for a coach.
 */
@Component({
  selector: 'sk-teacher-offering-page',
  imports: [
    BackLink,
    Chip,
    CompletionPanel,
    DecisionCard,
    FeedbackPanel,
    Icon,
    ListDownloads,
    PeopleSearch,
    RequestList,
    RouterLink,
    SeveralPanel,
  ],
  providers: [EvaluationApi],
  templateUrl: './offering.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TeacherOfferingPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(TeacherApi);

  private readonly route = inject(ActivatedRoute);
  /** The offering's ID from the address. */
  protected readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  protected readonly data = signal<GetTeacherOfferingResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  protected readonly decisions = new DecisionList();
  /** The tab *Abschluss* (slice 2F.1) instead of the participants. */
  protected readonly completionTab = signal(
    ['completion', 'feedback'].includes(this.route.snapshot.queryParamMap.get('tab') ?? ''),
  );
  /** The tab *Rückmeldung* (slice 2F.12) was chosen. */
  private readonly feedbackChosen = signal(this.route.snapshot.queryParamMap.get('tab') === 'feedback');
  private readonly evaluation = inject(EvaluationApi);
  /** The feedback of the offering: its rows are the participants on a feedback level (REQ-CUST-ACAD-051). */
  protected readonly feedback = signal<OfferingFeedback | undefined>(undefined);
  protected readonly hasFeedback = computed(() => (this.feedback()?.rows.length ?? 0) > 0);
  /** *Abschluss* stays unless every participant is on a feedback level. */
  protected readonly hasSheets = computed(() => !this.hasFeedback() || (this.feedback()?.withSheet ?? 0) > 0);
  protected readonly feedbackTab = computed(
    () => this.completionTab() && this.hasFeedback() && (this.feedbackChosen() || !this.hasSheets()),
  );
  protected readonly sheetTab = computed(() => this.completionTab() && !this.feedbackTab());
  /** The students a panel offers: read when the first panel opens and after each run, not on every live reload. */
  protected readonly pool = signal<readonly Candidate[]>([]);
  private poolAsked = false;
  protected readonly st = EnrolmentStatus;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  private readonly session = inject(SessionStore);
  protected readonly offering = computed(() => this.data()?.offering);
  protected readonly title = computed(() => {
    const o = this.offering();
    return o ? offeringTitle(o) : '';
  });
  protected readonly over = computed(() => {
    const d = this.data();
    const o = d?.offering;
    return d?.epoch && o
      ? this.i18n.t('epochs.tm.over', {
          n: d.epoch.number,
          when: slotText(this.i18n, o),
          room: o.roomName || this.i18n.t('epochs.tm.noRoom'),
          ws: o.workloadTenths > 0 ? tenths(o.workloadTenths, this.decimal()) : '0',
        })
      : '';
  });
  /** The offering has a minimum and the confirmed students reach it. */
  protected readonly minReached = computed(() => {
    const o = this.offering();
    const min = o?.fields?.minParticipants ?? 0;
    return !!o && min > 0 && o.enrolled >= min;
  });
  protected readonly priority = (o: Offering) => offeringPriority(this.i18n, o);
  protected readonly places = computed(() => {
    const o = this.offering();
    if (!o) return '';
    const max = o.fields?.maxParticipants ?? 0;
    // More confirmed students than places (a maximum lowered with a reason, slice 2D.2): "11 / 6".
    if (max > 0 && o.enrolled > max) return this.i18n.t('epochs.tm.places.over', { n: o.enrolled, max });
    return max > 0
      ? this.i18n.t('epochs.tm.places.of', { n: o.enrolled, max })
      : this.i18n.t('epochs.tm.places.n', { n: o.enrolled });
  });
  protected readonly search = new ListSearch();
  protected readonly of = computed(() => this.data()?.participants.length ?? 0);
  private readonly found = computed(() =>
    this.search.find(this.data()?.participants ?? [], (p) => [p.name, p.className, p.coachName]),
  );
  protected readonly confirmed = computed(() =>
    this.found().filter((p) => p.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
  );
  protected readonly others = computed(() =>
    this.found().filter((p) => p.status !== EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
  );

  /** What the participants wrote into their plans for the week of today, by student (issue 426): only for the teachers of the offering. */
  protected readonly written = signal<ReadonlyMap<string, string>>(new Map());
  protected readonly textWeek = signal('');

  constructor() {
    effect(() => {
      this.api.changes();
      this.id();
      void untracked(() => this.load());
    });
    effect(() => {
      this.api.changes();
      const id = this.id();
      const teaches = !!this.offering()?.ownText && !this.data()?.readOnly && this.session.view() === Role.ROLE_TEACHER;
      untracked(() => void this.loadTexts(teaches ? id : ''));
    });
    const texts = this.evaluation.follow({ offering: (id) => id === this.id() }, inject(DestroyRef));
    effect(() => {
      this.evaluation.changes();
      texts();
      this.api.changes();
      const id = this.id();
      untracked(() => void this.loadFeedback(id));
    });
  }

  private async loadTexts(id: string): Promise<void> {
    if (!id) {
      this.written.set(new Map());
      return this.textWeek.set('');
    }
    try {
      const answer = await this.api.offeringTexts(id);
      if (id !== this.id()) return;
      this.written.set(new Map(answer.texts.map((t) => [t.studentId, t.text])));
      this.textWeek.set(answer.week && answer.texts.length > 0 ? weekLabel(answer.week) : '');
    } catch (e) {
      console.warn('the texts of the participants did not load', e);
    }
  }

  private async loadFeedback(id: string): Promise<void> {
    if (!id) return;
    try {
      const f = await this.evaluation.feedback(id);
      if (id === this.id()) this.feedback.set(f);
    } catch (e) {
      // The page says itself when the offering cannot be read; without the feedback the tab *Abschluss* stays.
      console.warn('the feedback did not load', e);
    }
  }

  protected show(tab: 'people' | 'sheet' | 'feedback'): void {
    this.completionTab.set(tab !== 'people');
    this.feedbackChosen.set(tab === 'feedback');
  }

  private async load(): Promise<void> {
    try {
      const withPool = this.poolAsked;
      const d = await this.api.offering(this.id(), withPool);
      this.data.set(d);
      // An answer to a read made before the panel opened has no students: it must not empty the list.
      if (withPool) this.pool.set(d.pool);
      this.decisions.merge(d.pending);
      this.failed.set(false);
      this.denied.set(false);
    } catch (e) {
      const denied =
        e instanceof GrpcError && (e.code === GrpcStatus.PERMISSION_DENIED || e.code === GrpcStatus.NOT_FOUND);
      // An offering that is gone for her (cancelled, or no longer hers) shows no participants any more.
      if (denied) this.data.set(undefined);
      this.denied.set(denied);
      this.failed.set(!denied);
    }
  }

  protected epochDates(): string {
    const e = this.data()?.epoch;
    return e ? `${date(e.dates?.firstDay, false)}–${date(e.dates?.lastDay, true)}` : '';
  }

  /** The trial row whose *Ausschreiben* waits for the confirmation (its enrolment ID). */
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly decideFailed = signal(false);

  /** *Definitiv einschreiben* (the normal rules run) or, after the confirmation, *Ausschreiben* of a trial (slice 2F.8). */
  protected async decideTrial(p: OfferingParticipant, convert: boolean): Promise<void> {
    if (this.busy() || !p.canDecideTrial) return;
    this.busy.set(true);
    try {
      if (convert) await this.api.convertTrial(crypto.randomUUID(), p.studentId, p.enrolmentId);
      else await this.api.withdraw(crypto.randomUUID(), p.studentId, p.enrolmentId);
      this.decideFailed.set(false);
      this.removing.set('');
    } catch {
      this.decideFailed.set(true);
    } finally {
      this.busy.set(false);
    }
    await this.load();
  }

  /** A run saved: the participants and the waiting decisions are read again. */
  protected enrolled(): void {
    void this.load();
  }

  /** A panel opens: the students it offers are read once, and with every later read. */
  protected opening(): void {
    if (this.poolAsked) return;
    this.poolAsked = true;
    void this.load();
  }

  protected decided(item: Parameters<DecisionList['decided']>[0]): void {
    this.decisions.decided(item);
  }
}
