import { injectOwnNavigation } from '../../../core/own-navigation';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../../../core/rpc/session.store';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { GetSelfModuleResponse, SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Attempt } from '../../../core/rpc/attempt';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { BackLink } from '../../../core/back-link';
import { Chip } from '../../../ui/chip';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { date } from '../teacher/offering-labels';
import { PlanModel, bound, confirmedHint, epochOver, nowTheCoach, tenths } from './plan';
import { WhoEnrols, asksWhom } from './who-enrols';
import { PlanApi } from './plan.api';
import { TimeLogCard } from './time-log';
import { NO_WINDOW, SELF_WORKLOADS, WindowChoice, selfWindows, windowKey, windowOf } from './self-module';
import { SelfModuleApi } from './self-module.api';

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/** The self module with its state; empty for a new proposal. */
const stateOf = (s: SelfModule | undefined) => (s ? `${s.id}/${s.state}` : '');

/**
 * The self module of a student (board SelfModule, slice 2D.1; UJ-02.S3, UJ-15.S21, S23, E10): the form to
 * propose one (title, goals, agreements, weekly hours, a free window or *Ohne feste Zeit*), its states
 * *Vorgeschlagen*, *Überarbeitung verlangt* and *Angenommen* with the coach's comment, and the weekly hours of
 * the plan with and without it. A guardian proposes for a child without a login with the same form. Live.
 */
@Component({
  selector: 'sk-self-module-page',
  imports: [Chip, Field, Icon, Input, RouterLink, TimeLogCard, WhoEnrols, BackLink],
  templateUrl: './self-module.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SelfModulePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SelfModuleApi);
  private readonly plan = inject(PlanApi);
  private readonly router = inject(Router);
  private readonly go = injectOwnNavigation();
  private readonly route = inject(ActivatedRoute);
  private readonly session = inject(SessionStore);

  /** The self module in the address; empty for a new proposal. */
  protected readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  protected readonly data = signal<GetSelfModuleResponse | undefined>(undefined);
  protected readonly model = signal<PlanModel | undefined>(undefined);
  protected readonly coach = signal('');
  /** The caller may change the plan, who enrols the student, and her coach (issue 423). */
  protected readonly canAct = signal(true);
  protected readonly enrolledBy = signal(EnrolledBy.ENROLLED_BY_UNSPECIFIED);
  protected readonly coachId = signal('');
  /** The coach records it for a student whom only she enrols: it counts at once. */
  protected readonly records = computed(() => this.plan.behalf() !== '');
  protected readonly behalfParams = computed(() => (this.records() ? { student: this.plan.behalf() } : null));
  protected readonly child = computed(() => this.plan.children().find((c) => c.studentId === this.plan.child()));
  protected readonly failed = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  /** Just sent in this visit: the status line says the coach sees it at once. */
  protected readonly sent = signal(
    !!(this.router.getCurrentNavigation()?.extras.state as { sent?: boolean } | undefined)?.sent,
  );
  protected readonly tried = signal(false);

  protected readonly title = signal('');
  protected readonly goals = signal('');
  protected readonly commit = signal('');
  protected readonly ws = signal(SELF_WORKLOADS[0]!);
  protected readonly win = signal<WindowChoice>(NO_WINDOW);
  /** What the form was last filled from: the self module and its state, so a live reload keeps what is typed. */
  private readonly filledFrom = signal('');
  /** One key per attempt to send the form: a double tap or a retry proposes once. */
  private readonly attempt = new Attempt();

  protected readonly state = SelfModuleState;
  protected readonly workloads = SELF_WORKLOADS;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly sm = computed(() => this.data()?.selfModule);
  protected readonly isNew = computed(() => !this.id());
  /** The coach asked for a revision and the caller may send it. */
  private readonly revising = computed(
    () => this.sm()?.state === SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED && !!this.data()?.canAct,
  );
  protected readonly editing = computed(
    () =>
      !this.binding() &&
      ((this.isNew() && this.canAct() && !this.asks()) ||
        // Only once the form is filled: what is typed before would be replaced.
        (this.revising() && this.filledFrom() === stateOf(this.sm()))),
  );
  /** The coach confirmed the plan: the student and her guardians propose and revise no more (slice 2D.6). */
  protected readonly binding = computed(() => bound(this.model()?.plan, this.plan.behalf()));
  /** After the window the family proposes nothing any more: the page says whom to ask (UJ-02.E6). */
  protected readonly asks = computed(
    () =>
      this.isNew() &&
      asksWhom(this.epoch(), {
        canAct: this.canAct(),
        bound: this.binding(),
        staff: this.records(),
        decides: true,
        child: this.child(),
      }),
  );
  /** The way forward on a confirmed plan: ask the coach. */
  protected readonly boundHint = computed(() => {
    if (!this.binding() || !this.canAct() || epochOver(this.epoch())) return '';
    if (!this.isNew() && !this.revising()) return '';
    return confirmedHint(this.i18n, this.child());
  });
  /** The proposal is for a child: the texts say *das Selbstmodul* instead of *dein Selbstmodul*. */
  protected readonly forChild = computed(() => !!this.plan.child());
  protected readonly epoch = computed(() => this.data()?.epoch ?? this.model()?.grid.epoch);
  protected readonly over = computed(() => this.i18n.t('plan.self.over', { n: this.epoch()?.number ?? '' }));
  protected readonly heading = computed(() =>
    this.isNew()
      ? this.i18n.t(this.records() ? 'plan.self.record' : 'plan.self.title.new')
      : (this.sm()?.fields?.title ?? this.i18n.t('plan.self.title.new')),
  );
  protected readonly coachName = computed(() => this.data()?.coachName || this.coach());
  protected readonly stage = computed<'draft' | 'proposed' | 'revision' | 'approved'>(() => {
    switch (this.sm()?.state) {
      case SelfModuleState.SELF_MODULE_STATE_PROPOSED:
        return 'proposed';
      case SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED:
        return 'revision';
      case SelfModuleState.SELF_MODULE_STATE_APPROVED:
        return 'approved';
      default:
        return 'draft';
    }
  });
  protected readonly steps = computed(() => {
    const at = { draft: 0, revision: 0, proposed: 1, approved: 2 }[this.stage()];
    return (['plan.self.step.propose', 'plan.self.step.review', 'plan.self.step.approved'] as const).map((key, i) => ({
      label: this.i18n.t(key),
      done: i < at,
      current: i === at,
      stage: i,
    }));
  });
  protected readonly wsText = computed(() =>
    this.i18n.t('plan.self.field.ws.option', {
      n: tenths(this.editing() ? this.ws() : (this.sm()?.fields?.workloadTenths ?? 0), this.decimal()),
    }),
  );
  protected readonly wsOptions = computed(() =>
    SELF_WORKLOADS.map((w) => ({
      tenths: w,
      label: this.i18n.t('plan.self.field.ws.option', { n: tenths(w, this.decimal()) }),
      on: this.ws() === w,
    })),
  );
  protected readonly windows = computed(() => {
    const own = this.sm() ? windowKey(this.sm()!.fields?.weekday ?? 0, this.sm()!.fields?.window ?? 0) : NO_WINDOW;
    return [
      { key: NO_WINDOW, label: this.i18n.t('plan.self.field.window.none') },
      ...selfWindows(this.model(), own).map((w) => ({
        key: w.key,
        label: this.windowLabel(w.weekday, w.startsAt, w.endsAt),
      })),
    ];
  });
  /** The window of the proposal as the reader sees it. */
  protected readonly windowText = computed(() => {
    const f = this.sm()?.fields;
    return f?.weekday
      ? this.windowLabel(f.weekday, this.sm()!.startsAt, this.sm()!.endsAt)
      : this.i18n.t('plan.self.field.window.none');
  });
  protected readonly closing = computed(() => {
    const d = this.epoch()?.dates;
    if (!d?.closingFirstDay || !d.closingLastDay) return '';
    const from = date(d.closingFirstDay, false);
    const to = date(d.closingLastDay, false);
    return d.closingFirstDay.month === d.closingLastDay.month ? `${from.slice(0, 3)}–${to}` : `${from}–${to}`;
  });
  protected readonly total = computed(() => this.model()?.plan.totalTenths ?? 0);
  protected readonly totalText = computed(() => tenths(this.total(), this.decimal()));
  protected readonly target = computed(() =>
    this.i18n.t('plan.self.hours.target', {
      min: tenths(this.model()?.plan.targetMinTenths ?? 0, this.decimal()),
      max: tenths(this.model()?.plan.targetMaxTenths ?? 0, this.decimal()),
    }),
  );
  protected readonly percent = computed(() => {
    const max = this.model()?.plan.targetMaxTenths ?? 0;
    return max > 0 ? Math.min(100, Math.round((100 * this.total()) / max)) : 0;
  });
  protected readonly hint = computed(() => {
    const m = this.model();
    const own = this.sm()?.fields?.workloadTenths ?? 0;
    if (this.stage() === 'approved') {
      const missing = Math.max(0, (m?.plan.targetMinTenths ?? 0) - this.total());
      return `${this.i18n.t('plan.self.hours.hint.approved', { ws: tenths(own, this.decimal()) })} ${
        missing > 0
          ? this.i18n.t('plan.hint.missing', { n: tenths(missing, this.decimal()) })
          : this.i18n.t('plan.hint.reached')
      }`;
    }
    const asked = this.editing() ? this.ws() : own;
    return this.i18n.t('plan.self.hours.hint.waiting', { total: tenths(this.total() + asked, this.decimal()) });
  });
  protected readonly statusLine = computed(() => {
    const s = this.sm();
    if (!s) return this.i18n.t('plan.self.status.draft');
    if (this.sent() && this.stage() === 'proposed')
      return this.i18n.t('plan.self.status.sent', { coach: this.coachName() });
    return this.i18n.t('plan.self.status.submitted', { date: date(s.submittedOn, true), time: s.submittedAt });
  });
  protected readonly decidedOn = computed(() => date(this.sm()?.decidedOn, true));
  protected readonly where = computed(() => {
    const f = this.sm()?.fields;
    return f?.weekday
      ? this.i18n.t('plan.self.where.window', { window: this.windowText() })
      : this.i18n.t('plan.self.where.nofixed');
  });
  protected readonly titleMissing = computed(() => this.tried() && !this.title().trim());

  constructor() {
    const student = this.route.snapshot.queryParamMap.get('student') ?? '';
    if (student && this.session.view() === Role.ROLE_GUARDIAN) this.plan.child.set(student);
    else if (student) this.plan.actFor(student);
    effect(() => {
      this.id();
      this.api.changes();
      this.plan.changes();
      untracked(() => void this.load());
    });
  }

  private windowLabel(weekday: number, start: string, end: string): string {
    return this.i18n.t('plan.self.field.window.option', { day: this.i18n.t(LONG_DAYS[weekday - 1]!), start, end });
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    const id = this.id();
    try {
      await this.plan.ensureChildren();
      let epochId = this.isNew() ? (this.route.snapshot.queryParamMap.get('epoch') ?? '') : '';
      if (id) {
        const answer = await this.api.get(id);
        this.data.set(answer);
        epochId = answer.epoch?.id ?? '';
        // The plan calls name the student of the self module: a child of a guardian, or her own plan.
        if (this.plan.children().some((c) => c.studentId === answer.selfModule?.studentId))
          this.plan.child.set(answer.selfModule?.studentId ?? '');
      } else this.data.set(undefined);
      const grid = await this.plan.grid(epochId);
      const answer = await this.plan.plan(grid.epoch?.id ?? '');
      this.coach.set(answer.coachName);
      this.canAct.set(answer.canAct);
      this.enrolledBy.set(answer.enrolledBy);
      this.coachId.set(answer.coachUserId);
      if (answer.plan) this.model.set(new PlanModel(grid, answer.plan));
      this.fill();
      this.failed.set(false);
    } catch (e) {
      console.warn('the self module did not load', e);
      this.failed.set(true);
    }
  }

  /** Fills the form from the self module, once for each state it is in; a new proposal starts empty. */
  private fill(): void {
    const s = this.sm();
    const key = stateOf(s);
    if (key === this.filledFrom()) return;
    this.filledFrom.set(key);
    this.title.set(s?.fields?.title ?? '');
    this.goals.set(s?.fields?.goals ?? '');
    this.commit.set(s?.fields?.commitments ?? '');
    this.ws.set(s?.fields?.workloadTenths ?? SELF_WORKLOADS[0]!);
    this.win.set(windowKey(s?.fields?.weekday ?? 0, s?.fields?.window ?? 0));
    this.tried.set(false);
  }

  protected value(event: Event): string {
    return (event.target as HTMLInputElement | HTMLTextAreaElement).value;
  }

  /** *Vorschlag einreichen* / *Überarbeitung einreichen*: a title is the only must (UJ-15.E10). */
  protected async submit(): Promise<void> {
    if (this.busy()) return;
    if (!this.title().trim()) {
      this.tried.set(true);
      return;
    }
    const { weekday, window } = windowOf(this.win());
    const fields = {
      title: this.title().trim(),
      goals: this.goals(),
      commitments: this.commit(),
      workloadTenths: this.ws(),
      weekday,
      window,
    };
    this.busy.set(true);
    try {
      const key = this.attempt.keyFor(`${this.plan.child()}|${this.id() || 'new'}`, JSON.stringify(fields));
      const done = this.isNew()
        ? await this.api.propose(key, this.plan.child(), this.model()?.grid.epoch?.id ?? '', fields)
        : await this.api.resubmit(key, this.id(), fields);
      this.attempt.done();
      this.error.set(false);
      this.sent.set(true);
      if (done && this.isNew())
        await this.go(() => ({
          commands: ['/plan/self-module', done.id],
          extras: { replaceUrl: true, queryParams: this.behalfParams(), state: { sent: true } },
        }));
      else await this.load();
    } catch (e) {
      // The coach confirmed the plan meanwhile: the reload shows the hint instead of the form.
      if (nowTheCoach(e)) await this.load();
      this.error.set(!nowTheCoach(e));
    } finally {
      this.busy.set(false);
    }
  }
}
