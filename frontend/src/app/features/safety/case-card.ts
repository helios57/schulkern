import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { MissingCase } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { MissingApi } from './missing.api';
import { afterText, seenText, toldText } from './missing-text';

/**
 * An open case as it stands on every page until somebody has acted (boards Dashboard, Home; UJ-09.S89, S91): for a school admin that the parents do not know
 * yet, with the button; for the coach and whoever ended the alarm without it; for a parent who was told the question whether the child is with her.
 */
@Component({
  selector: 'sk-case-card',
  imports: [Button, RouterLink],
  template: `
    @let c = case();
    <section class="sk-card sk-vstack sk-as-case" role="alert" data-e2e="missing.card">
      @if (c.asParent) {
        <h2 class="sk-h2 sk-m0">{{ i18n.t('missing.parent.title', { name: c.firstName }) }}</h2>
        <p class="sk-m0">{{ i18n.t('missing.parent.text', { after: after(), time: c.since }) }}</p>
        @if (seen(); as text) {
          <p class="sk-m0 sk-strong" data-e2e="missing.card.seen">{{ text }}</p>
        }
        @if (c.police) {
          <p class="sk-m0" data-e2e="missing.card.police">{{ i18n.t('missing.police.since', { time: c.police }) }}</p>
        }
        @for (a of c.answers; track a.name) {
          <p class="sk-m0" role="status" data-e2e="missing.card.answered">
            {{ i18n.t(a.withMe ? 'missing.answered.with' : 'missing.answered.not', { time: a.clock }) }}
          </p>
        }
        <div class="sk-actions">
          <button skButton variant="primary" [disabled]="busy()" (click)="answer(true)" data-e2e="missing.withMe">
            {{ i18n.t('missing.withMe', { name: c.firstName }) }}
          </button>
          <button skButton [disabled]="busy()" (click)="answer(false)" data-e2e="missing.notWithMe">
            {{ i18n.t('missing.notWithMe') }}
          </button>
          @if (c.schoolPhone) {
            <a skButton [type]="null" [href]="phone()">{{ i18n.t('missing.call.school') }}</a>
          }
        </div>
      } @else {
        <h2 class="sk-h2 sk-m0" data-e2e="missing.card.title">
          {{
            i18n.t(c.nobodyReached ? 'missing.unreached' : c.parentsWait ? 'missing.waits' : 'missing.missing', {
              name: c.fullName,
              className: c.className,
            })
          }}
        </h2>
        <p class="sk-m0" data-e2e="missing.card.text">
          {{ i18n.t('missing.since', { time: c.since, after: after() }) }}
          {{
            c.parentsWait
              ? i18n.t('missing.informed', { who: told() })
              : i18n.t('missing.parentsTold', { time: c.parentsTold })
          }}
        </p>
        @if (seen(); as text) {
          <p class="sk-m0 sk-strong" data-e2e="missing.card.seen">{{ text }}</p>
        }
        @if (c.takenBy) {
          <p class="sk-m0" data-e2e="missing.card.taken">
            {{ i18n.t('missing.taken', { name: c.takenBy, time: c.taken }) }}
          </p>
        }
        @if (c.nobodyReached) {
          <p class="sk-m0 sk-strong">{{ i18n.t('missing.unreached.call') }}</p>
        }
        @if (c.parentsWait && !c.nobodyReached && c.police) {
          <p class="sk-m0 sk-strong" data-e2e="missing.card.police">
            {{ i18n.t('missing.police.ask', { time: c.police, name: c.policeBy }) }}
          </p>
        }
        <div class="sk-actions">
          @if (c.mayTell && !c.nobodyReached) {
            <button skButton variant="danger" [disabled]="busy()" (click)="tell()" data-e2e="missing.tell">
              {{ i18n.t('missing.tell') }}
            </button>
          }
          <a skButton [type]="null" [routerLink]="['/missing', c.id]" data-e2e="missing.open">{{
            i18n.t('missing.open')
          }}</a>
        </div>
      }
      @if (failed()) {
        <p class="sk-error sk-m0" role="alert">{{ i18n.t('missing.error') }}</p>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CaseCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MissingApi);
  readonly case = input.required<MissingCase>();
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly phone = computed(() => `tel:${this.case().schoolPhone}`);
  protected readonly after = computed(() => afterText(this.i18n, this.case()));
  protected readonly told = computed(() => toldText(this.i18n, this.case()));
  protected readonly seen = computed(() => seenText(this.i18n, this.case()));

  private async run(what: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await what();
      this.api.changes.update((n) => n + 1);
    } catch (error) {
      console.warn('the case did not change', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }

  protected tell(): Promise<void> {
    return this.run(() => this.api.tellParents(this.case().id));
  }
  protected answer(withMe: boolean): Promise<void> {
    return this.run(() => this.api.answer(this.case().id, withMe));
  }
}
