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
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import type { ReadHealthInSingleCaseResponse } from '../../../gen/schulkern/health/v1/health';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { value, zurichDateTime } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { MAX_REASON, allergyText, refusedWith, studentLine, studentName } from './health';
import { HealthApi } from './health.api';

/** How long what was read stays on the page before the reason is asked for again. */
export const SHOWN_MS = 10 * 60 * 1000;

/**
 * *Gesundheitsangaben im Einzelfall* (boards EmergencyCard, EmergencyCardPhone, states *Schulleitung: Einzelfall*; slice 6A.1; UJ-06.S27): the school admin
 * says why, confirms with the second factor, and reads allergies, hint and note. Her name and the reason stand in the access log. After
 * ten minutes, or when the family changes something, the page asks again.
 */
@Component({
  selector: 'sk-single-case-page',
  imports: [Button, Field, Icon, Input, RouterLink, BackLink],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a
          sk-back
          skButton
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          [routerLink]="['/people', id()]"
          data-e2e="case.back"
          >{{ back() }}</a
        >
        <h1 class="sk-h1 sk-m0">{{ i18n.t('health.case.title') }}</h1>
      </div>
    </header>
    @if (answer(); as a) {
      <div class="sk-vstack sk-hp-narrow">
        <section class="sk-card sk-vstack" aria-labelledby="ca-read" data-e2e="case.read">
          <h2 class="sk-h3 sk-m0" id="ca-read" data-e2e="case.student">{{ line() }}</h2>
          <dl class="sk-kv">
            <dt>{{ i18n.t('health.field.allergies') }}</dt>
            <dd class="sk-strong" data-e2e="case.allergies">{{ allergies() }}</dd>
            <dt>{{ i18n.t('health.field.hint') }}</dt>
            <dd class="sk-wrap-anywhere" data-e2e="case.hint">{{ text(a.emergencyHint) }}</dd>
            <dt>{{ i18n.t('health.card.note') }}</dt>
            <dd class="sk-wrap-anywhere sk-hp-text" data-e2e="case.note">{{ text(a.parentsNote) }}</dd>
          </dl>
        </section>
        <div class="sk-row sk-row--info sk-hp-info" role="status">
          <sk-icon name="check" /><span class="sk-grow sk-min0 sk-num" data-e2e="case.logged">{{ logged() }}</span>
        </div>
      </div>
    } @else if (missing()) {
      <p class="sk-card sk-empty sk-hp-narrow" role="alert" data-e2e="case.missing">
        {{ i18n.t('health.case.missing') }}
      </p>
    } @else {
      <form
        class="sk-card sk-vstack sk-hp-narrow"
        aria-labelledby="ca-why"
        (submit)="$event.preventDefault(); read()"
        novalidate
        data-e2e="case.ask"
      >
        <h2 class="sk-h3 sk-m0" id="ca-why">{{ i18n.t('health.case.why') }}</h2>
        <p class="sk-sm sk-m0">{{ i18n.t('health.case.lead') }}</p>
        <sk-field
          [label]="i18n.t('health.case.reason')"
          [help]="i18n.t('health.case.reasonHelp')"
          [error]="tried() && !reason().trim() ? i18n.t('health.case.reasonMissing') : undefined"
        >
          <input
            skInput
            type="text"
            autocomplete="off"
            [attr.maxlength]="maxReason"
            [value]="reason()"
            (input)="reason.set(value($event))"
            data-e2e="case.reason"
          />
        </sk-field>
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="case.failed">{{ i18n.t('health.failed') }}</p>
        }
        <div class="sk-actions sk-hp-end">
          <a skButton [routerLink]="['/people', id()]" data-e2e="case.cancel">{{ i18n.t('health.cancel') }}</a>
          <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="case.confirm">
            {{ i18n.t('health.case.read') }}
          </button>
        </div>
      </form>
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SingleCasePage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  private readonly stepUp = inject(StepUp);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly maxReason = MAX_REASON;
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  protected readonly reason = signal('');
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly missing = signal(false);
  protected readonly answer = signal<ReadHealthInSingleCaseResponse | null>(null);
  protected readonly line = computed(() => studentLine(this.i18n, this.answer()?.student));
  protected readonly back = computed(() => studentName(this.answer()?.student) || this.i18n.t('health.flags.person'));
  protected readonly allergies = computed(() => {
    const a = this.answer();
    if (a?.safetyFlag) return this.i18n.t('health.flag');
    return a?.allergies.map((x) => allergyText(this.i18n, x)).join(', ') || this.i18n.t('health.field.nothing');
  });
  protected readonly logged = computed(() =>
    this.i18n.t('health.case.logged', {
      at: zurichDateTime(this.answer()?.readAt),
      name: this.session.name(),
      reason: this.reason().trim(),
    }),
  );
  private timer: ReturnType<typeof setTimeout> | undefined;
  private latest = 0;

  constructor() {
    effect(() => {
      const change = this.api.health();
      if (!change || !untracked(this.answer) || (change.studentId && change.studentId !== untracked(this.id))) return;
      this.forget();
    });
    // Another child: what was read about the one before leaves the page with her reason.
    effect(() => {
      this.id();
      untracked(() => {
        this.latest++;
        this.busy.set(false);
        this.missing.set(false);
        this.failed.set(false);
        this.forget();
      });
    });
    inject(DestroyRef).onDestroy(() => {
      this.latest++;
      clearTimeout(this.timer);
    });
  }

  protected text(field: { text: string; unreadable: boolean } | undefined): string {
    if (field?.unreadable) return this.i18n.t('health.unreadable');
    return field?.text || this.i18n.t('health.field.nothing');
  }

  /** What was read leaves the page, and with it the reason: the next look needs its own. */
  private forget(): void {
    clearTimeout(this.timer);
    this.answer.set(null);
    this.reason.set('');
    this.tried.set(false);
  }

  protected async read(): Promise<void> {
    this.tried.set(true);
    const reason = this.reason().trim();
    if (!reason || this.busy()) return;
    const [id, call] = [this.id(), ++this.latest];
    this.busy.set(true);
    this.failed.set(false);
    try {
      const answer = await this.stepUp.run(() => this.api.singleCase(id, reason), 'health.stepup.action');
      if (call !== this.latest) return;
      this.answer.set(answer);
      this.timer = setTimeout(() => this.forget(), SHOWN_MS);
    } catch (error) {
      if (call !== this.latest || error instanceof StepUpCancelled) return;
      console.warn('the health data did not open', error);
      this.missing.set(refusedWith(error, GrpcStatus.NOT_FOUND));
      this.failed.set(!this.missing());
    } finally {
      if (call === this.latest) this.busy.set(false);
    }
  }
}
