import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SingleFlight } from '../../../core/rpc/single-flight';
import { GetSelfModuleResponse, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { BackLink } from '../../../core/back-link';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { tenths } from '../plan/plan';
import { Attempt } from '../../../core/rpc/attempt';
import { SelfModuleApi } from '../plan/self-module.api';
import { DAYS, date } from '../teacher/offering-labels';
import { initials } from './coach';
import { TimeLogCard } from '../plan/time-log';
import { SelfCompletion } from './self-completion';

const LONG_DAYS: readonly I18nKey[] = ['plan.day.1', 'plan.day.2', 'plan.day.3', 'plan.day.4', 'plan.day.5'];

/**
 * The coach's review of a self module (board SelfModuleReview, slice 2D.1; UJ-02.S3, UJ-15.S23, UJ-16.E5): the
 * proposal, its effect on the weekly hours of the student, and the decision: *Annehmen* (the comment is
 * optional) or *Zurückweisen zur Überarbeitung* (the comment is required). Live: the student's resubmission
 * and another decider's decision show at once. The school admin decides here too (slice 2D.8): she comes from
 * the student's plan and goes back to it.
 */
@Component({
  selector: 'sk-self-module-review-page',
  imports: [Chip, Icon, RouterLink, SelfCompletion, TimeLogCard, BackLink],
  templateUrl: './self-module-review.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SelfModuleReviewPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SelfModuleApi);
  private readonly route = inject(ActivatedRoute);
  private readonly session = inject(SessionStore);
  /** One key per attempt to decide: a double tap or a retry decides once. */
  private readonly attempt = new Attempt();

  private readonly id = toSignal(this.route.paramMap.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  protected readonly data = signal<GetSelfModuleResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  protected readonly error = signal(false);
  protected readonly busy = signal(false);
  protected readonly comment = signal('');
  protected readonly missing = signal(false);
  /** What this visit decided: the status line reads it even after a reload brought the new state. */
  protected readonly state = SelfModuleState;
  private readonly decimal = computed(() => (this.i18n.locale() === 'en' ? '.' : ','));

  protected readonly sm = computed(() => this.data()?.selfModule);
  protected readonly first = computed(() => this.data()?.firstName ?? '');
  protected readonly stage = computed<'proposed' | 'revision' | 'approved'>(() => {
    switch (this.sm()?.state) {
      case SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED:
        return 'revision';
      case SelfModuleState.SELF_MODULE_STATE_APPROVED:
        return 'approved';
      default:
        return 'proposed';
    }
  });
  protected readonly ws = computed(() => this.sm()?.fields?.workloadTenths ?? 0);
  protected readonly wsText = computed(() => this.i18n.t('plan.ws', { n: tenths(this.ws(), this.decimal()) }));
  protected readonly windowText = computed(() => {
    const f = this.sm()?.fields;
    return f?.weekday
      ? this.i18n.t('plan.self.field.window.option', {
          day: this.i18n.t(LONG_DAYS[f.weekday - 1]!),
          start: this.sm()!.startsAt,
          end: this.sm()!.endsAt,
        })
      : this.i18n.t('plan.self.field.window.none');
  });
  protected readonly over = computed(() =>
    this.i18n.t('plan.self.review.over', { n: this.data()?.epoch?.number ?? '' }),
  );
  protected readonly submitted = computed(() => {
    const s = this.sm();
    return s
      ? this.i18n.t('plan.self.review.card.sub', {
          class: this.data()?.className ?? '',
          date: date(s.submittedOn, true),
          time: s.submittedAt,
        })
      : '';
  });
  /** The plan's total without and with the self module, in tenths. */
  protected readonly without = computed(() =>
    this.stage() === 'approved' ? (this.data()?.totalTenths ?? 0) - this.ws() : (this.data()?.totalTenths ?? 0),
  );
  protected readonly withIt = computed(() => this.without() + this.ws());
  protected readonly withoutText = computed(() => tenths(this.without(), this.decimal()));
  protected readonly withText = computed(() => tenths(this.withIt(), this.decimal()));
  protected readonly withoutPercent = computed(() => this.percent(this.without()));
  protected readonly withPercent = computed(() => this.percent(this.withIt()));
  protected readonly note = computed(() => {
    const d = this.data();
    if (!d) return '';
    const parts = [
      d.targetMinTenths > this.withIt()
        ? this.i18n.t('plan.self.review.note.below', {
            min: tenths(d.targetMinTenths, this.decimal()),
            max: tenths(d.targetMaxTenths, this.decimal()),
            missing: tenths(d.targetMinTenths - this.withIt(), this.decimal()),
          })
        : this.i18n.t('plan.self.review.note.reached', {
            min: tenths(d.targetMinTenths, this.decimal()),
            max: tenths(d.targetMaxTenths, this.decimal()),
          }),
      this.i18n.t(this.withIt() >= d.minimumTenths ? 'plan.self.review.note.min.ok' : 'plan.self.review.note.min.low', {
        minimum: tenths(d.minimumTenths, this.decimal()),
      }),
    ];
    if (this.stage() !== 'approved') parts.push(this.i18n.t('plan.self.review.note.later'));
    return parts.join(' ');
  });
  protected readonly status = computed(() =>
    this.stage() === 'approved'
      ? this.i18n.t('plan.self.review.status.approved', {
          first: this.first(),
          ws: tenths(this.ws(), this.decimal()),
          total: tenths(this.data()?.totalTenths ?? 0, this.decimal()),
        })
      : this.i18n.t('plan.self.review.status.revision', {
          first: this.first(),
          total: tenths(this.data()?.totalTenths ?? 0, this.decimal()),
        }),
  );
  /** *Zeitfenster schon belegt: Theater (Do 11:00–12:00)*: the choices of the plan the window clashes with (ADR-23: a warning). */
  protected readonly clash = computed(() => {
    const list = this.data()?.clashWith ?? [];
    return list.length === 0
      ? ''
      : `${this.i18n.t('plan.search.clash')} ${list
          .map((c) =>
            this.i18n.t('plan.clash.item', {
              title: c.title,
              day: this.i18n.t(DAYS[c.weekday - 1]!),
              start: c.startsAt,
              end: c.endsAt,
            }),
          )
          .join(', ')}`;
  });
  protected readonly initials = computed(() => initials(this.data()?.studentName ?? ''));
  /** The school admin came from the student's plan and goes back to it; the coach to her coachees. */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly backPath = computed(() => (this.admin() ? '/plan' : '/coachees'));
  protected readonly backQuery = computed(() => (this.admin() && this.sm() ? { student: this.sm()!.studentId } : null));
  protected readonly backText = computed(() =>
    this.admin()
      ? this.i18n.t('plan.self.review.backPlan', { first: this.first() })
      : this.i18n.t('plan.self.review.back'),
  );
  protected readonly decidedAt = computed(() => `${date(this.sm()?.decidedOn, true)}, ${this.sm()?.decidedAt ?? ''}`);

  constructor() {
    effect(() => {
      this.id();
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  private percent(value: number): number {
    const max = this.data()?.targetMaxTenths ?? 0;
    return max > 0 ? Math.min(100, Math.round((100 * value) / max)) : 0;
  }

  /** One load at a time, and one more after it: an older answer never takes the place of a newer one. */
  private readonly loads = new SingleFlight(() => this.read());

  private load(): Promise<void> {
    return this.loads.run();
  }

  private async read(): Promise<void> {
    try {
      this.data.set(await this.api.get(this.id()));
      this.failed.set(false);
      this.denied.set(false);
    } catch (e) {
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.denied.set(true);
      else this.failed.set(true);
    }
  }

  protected typed(event: Event): void {
    this.comment.set((event.target as HTMLTextAreaElement).value);
    this.missing.set(false);
  }

  /** *Annehmen* (comment optional) or *Zurückweisen zur Überarbeitung* (comment required, UJ-16.E5). */
  protected async decide(approve: boolean): Promise<void> {
    const s = this.sm();
    if (!s || this.busy() || s.state !== SelfModuleState.SELF_MODULE_STATE_PROPOSED) return;
    const comment = this.comment().trim();
    if (!approve && !comment) {
      this.missing.set(true);
      return;
    }
    this.busy.set(true);
    try {
      await this.api.decide(this.attempt.keyFor(s.id, `${approve}|${comment}`), s.id, approve, comment);
      this.attempt.done();
      this.error.set(false);
      await this.load();
    } catch {
      this.error.set(true);
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}
