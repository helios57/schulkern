import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { SafetyFlag } from '../../../gen/schulkern/health/v1/health';
import { I18n } from '../../core/i18n/i18n';
import { checked, zurichDay } from '../../core/people/labels';
import { BackLink } from '../../core/back-link';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { CallList } from './card-parts';
import { refusedWith, studentLine } from './health';
import { HealthApi } from './health.api';

/**
 * *Sicherheitshinweis klären* (boards EmergencyCard, EmergencyCardPhone, states *Schulleitung: Folgeaufgabe*; slice 6A.1; UJ-06.E5): after a revoked
 * consent the school admin talks to the parents and confirms it; then the hint goes for everybody. She writes nothing, so no health detail can
 * slip in. Live: a new consent or another admin closes the to-do too.
 */
@Component({
  selector: 'sk-safety-flags-page',
  imports: [Button, CallList, Chip, Icon, RouterLink, BackLink],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a
          sk-back
          skButton
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          routerLink="/overview"
          data-e2e="flags.back"
          >{{ i18n.t('health.flags.back') }}</a
        >
        <h1 class="sk-h1 sk-m0">{{ i18n.t('health.flags.title') }}</h1>
      </div>
    </header>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="flags.failed">{{ i18n.t('health.failed') }}</p>
    }
    <div class="sk-vstack sk-hp-narrow">
      <div role="status">
        @if (done(); as text) {
          <div class="sk-row sk-row--info sk-hp-info" data-e2e="flags.done">
            <sk-icon name="check" /><span class="sk-grow sk-min0">{{ text }}</span>
          </div>
        }
      </div>
      @for (f of flags(); track f.id) {
        <section class="sk-card sk-vstack" [attr.aria-labelledby]="'fl-' + f.id" data-e2e="flags.item">
          <div class="sk-cluster">
            <h2 class="sk-h3 sk-grow sk-m0" [id]="'fl-' + f.id">{{ i18n.t('health.flags.talk') }}</h2>
            <span skChip tone="accent" data-e2e="flags.since"
              ><sk-icon name="clock" />{{ i18n.t('health.flags.since', { date: day(f.openedAt) }) }}</span
            >
          </div>
          <p class="sk-strong sk-m0" data-e2e="flags.student">{{ line(f) }}</p>
          <p class="sk-sm sk-m0" data-e2e="flags.text">
            {{
              i18n.t('health.flags.text', {
                by: by(f),
                name: f.student?.firstName ?? '',
                flag: i18n.t('health.flag'),
              })
            }}
          </p>
          <sk-call-list [contacts]="f.guardians" />
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="talked().has(f.id)"
              (change)="setTalked(f.id, checked($event))"
              data-e2e="flags.talked"
            /><span>{{ i18n.t('health.flags.talked') }}</span></label
          >
          @if (problem() === f.id) {
            <p class="sk-error sk-m0" role="alert" data-e2e="flags.talkMissing">
              {{ i18n.t('health.flags.talkMissing') }}
            </p>
          }
          <p class="sk-help sk-m0">{{ i18n.t('health.flags.help') }}</p>
          @if (f.revokedByName) {
            <div class="sk-notice-line" role="note">
              <sk-icon name="bell" /><span>{{ i18n.t('health.flags.told', { by: f.revokedByName }) }}</span>
            </div>
          }
          <div class="sk-actions sk-hp-end">
            <button skButton variant="primary" [disabled]="busy()" (click)="close(f)" data-e2e="flags.close">
              {{ i18n.t('health.flags.close') }}
            </button>
          </div>
        </section>
      }
      @if (loaded() && flags().length === 0) {
        <p class="sk-card sk-empty sk-m0" data-e2e="flags.none">{{ i18n.t('health.flags.none') }}</p>
      }
      <p class="sk-xs sk-muted sk-m0">{{ i18n.t('health.flags.why') }}</p>
    </div>
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SafetyFlagsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(HealthApi);
  protected readonly checked = checked;
  protected readonly day = zurichDay;
  protected readonly flags = signal<readonly SafetyFlag[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly talked = signal<ReadonlySet<string>>(new Set());
  /** The to-do whose talk is not confirmed. */
  protected readonly problem = signal('');
  protected readonly done = signal('');

  constructor() {
    effect(() => {
      this.api.health();
      untracked(() => void this.load());
    });
  }

  private latest = 0;

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const list = await this.api.flags();
      if (call !== this.latest) return;
      this.flags.set(list);
      this.loaded.set(true);
      this.failed.set(false);
    } catch (error) {
      console.warn('the to-dos did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected line(f: SafetyFlag): string {
    return studentLine(this.i18n, f.student);
  }

  protected by(f: SafetyFlag): string {
    return f.revokedByName || this.i18n.t('health.flags.somebody');
  }

  protected setTalked(id: string, on: boolean): void {
    this.problem.set('');
    this.talked.update((set) => new Set(on ? [...set, id] : [...set].filter((x) => x !== id)));
  }

  protected async close(f: SafetyFlag): Promise<void> {
    if (this.busy()) return;
    this.done.set('');
    if (!this.talked().has(f.id)) {
      this.problem.set(f.id);
      return;
    }
    this.busy.set(true);
    try {
      const answer = await this.api.closeFlag(crypto.randomUUID(), f.id, true);
      this.done.set(
        this.i18n.t('health.flags.done', { date: zurichDay(answer.closedAt), name: f.student?.firstName ?? '' }),
      );
    } catch (error) {
      console.warn('the to-do was not closed', error);
      if (refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'closed'))
        this.done.set(this.i18n.t('health.flags.already'));
      else this.failed.set(true);
    }
    await this.load();
    this.busy.set(false);
  }
}
