import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  afterNextRender,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { GetRollCallChildResponse } from '../../../gen/schulkern/safety/v1/roll_call';
import { StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { value } from '../../core/people/labels';
import { newestOf } from '../../core/rpc/live-api';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { RollApi } from './roll.api';

/**
 * The small window on the name of a child (board RollCall; UJ-09.S99): whom to call, who may fetch her and who may not, the important information for whoever
 * may read it, the time at which she arrived, and the way to her page.
 */
@Component({
  selector: 'sk-child-window',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  template: `
    <section
      class="sk-fb-dialog sk-roll-window"
      role="dialog"
      aria-modal="true"
      aria-labelledby="rc-name"
      data-e2e="roll.child"
    >
      <header class="sk-row">
        <div class="sk-grow sk-min0">
          <h2 #head class="sk-h2 sk-m0" id="rc-name" tabindex="-1" data-e2e="roll.child.name">
            {{ child()?.fullName ?? name() }}
          </h2>
          @if (child(); as c) {
            <p class="sk-sm sk-muted sk-m0">{{ c.className }}</p>
          }
        </div>
        <button
          skButton
          variant="ghost"
          [attr.aria-label]="i18n.t('roll.child.close')"
          (click)="closed.emit()"
          data-e2e="roll.child.close"
        >
          <sk-icon name="close" />
        </button>
      </header>
      @if (failed(); as why) {
        <p class="sk-error sk-m0" role="alert" data-e2e="roll.child.failed">{{ i18n.t(why) }}</p>
      }
      @if (child(); as c) {
        @if (c.notTo.length > 0) {
          <p class="sk-card sk-as-case sk-m0" role="note" data-e2e="roll.child.notTo">
            <strong>{{ i18n.t('roll.child.notTo', { names: c.notTo.join(', ') }) }}</strong>
          </p>
        }
        <section class="sk-vstack sk-vstack--tight">
          <h3 class="sk-h3 sk-m0">{{ i18n.t('roll.child.persons') }}</h3>
          <ul class="sk-list">
            @for (p of c.persons; track $index) {
              <li data-e2e="roll.child.person">
                <span class="sk-list-main">
                  <span class="sk-list-title">{{ p.name }}</span>
                  @if (p.role) {
                    <span class="sk-list-meta">{{ p.role }}</span>
                  }
                  @if (p.mayFetch) {
                    <span skChip tone="ok" class="sk-self-start" data-e2e="roll.child.fetch">{{
                      i18n.t('roll.child.fetch')
                    }}</span>
                  }
                </span>
                @for (n of p.phones; track n) {
                  <a skButton [type]="null" [href]="'tel:' + n"><sk-icon name="phone" />{{ formatPhone(n) }}</a>
                }
              </li>
            } @empty {
              <li>{{ i18n.t('roll.child.nobody') }}</li>
            }
          </ul>
        </section>
        @if (c.mayOpenInfo) {
          <section class="sk-vstack sk-vstack--tight">
            <h3 class="sk-h3 sk-m0">{{ i18n.t('roll.child.info') }}</h3>
            @if (c.infoOpened) {
              <p class="sk-m0" data-e2e="roll.child.info">
                {{ c.infoUnreadable ? i18n.t('roll.child.info.unreadable') : c.info || i18n.t('roll.child.info.none') }}
              </p>
            } @else {
              <button
                skButton
                class="sk-self-start"
                [disabled]="opening()"
                (click)="open()"
                data-e2e="roll.child.info.open"
              >
                {{ i18n.t('roll.child.info.open') }}
              </button>
              <p class="sk-xs sk-muted sk-m0">{{ i18n.t('roll.child.info.logged') }}</p>
            }
          </section>
        }
      }
      @if (mayTick()) {
        <form class="sk-row sk-roll-late" novalidate (submit)="$event.preventDefault(); save()">
          <sk-field
            class="sk-grow"
            [label]="i18n.t('roll.child.arrived')"
            [error]="wrong() ? i18n.t('roll.time.error') : ''"
          >
            <input
              skInput
              class="sk-num"
              inputmode="numeric"
              autocomplete="off"
              [placeholder]="i18n.t('roll.child.arrived.hint')"
              [value]="typed()"
              (input)="typed.set(value($event)); wrong.set(false)"
              data-e2e="roll.child.arrived"
            />
          </sk-field>
          <button skButton type="submit" data-e2e="roll.child.arrived.save">
            {{ i18n.t('roll.child.arrived.save') }}
          </button>
        </form>
      }
      @if (child()?.hasPage) {
        <a
          skButton
          class="sk-self-start"
          [type]="null"
          [routerLink]="[office ? '/people' : '/student', studentId()]"
          data-e2e="roll.child.page"
          >{{ i18n.t('roll.child.page') }}</a
        >
      }
    </section>
  `,
  host: { class: 'sk-fb-layer', '(keydown.escape)': 'closed.emit()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildWindow {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RollApi);
  private readonly view = inject(SessionStore).view();
  /** The office opens the page with everything, a teacher the one that she reads. */
  protected readonly office = this.view === Role.ROLE_SECRETARY || this.view === Role.ROLE_SCHOOL_ADMIN;
  protected readonly value = value;
  protected readonly formatPhone = formatPhone;

  readonly studentId = input.required<string>();
  /** The name as the list shows it, until the window knows the whole one. */
  readonly name = input('');
  /** She may be ticked: the window takes the time at which she arrived. */
  readonly mayTick = input(false);
  readonly arrived = input('');
  readonly closed = output<void>();
  /** She is there since this time, "HH:MM". */
  readonly late = output<string>();

  protected readonly child = signal<GetRollCallChildResponse | undefined>(undefined);
  protected readonly failed = signal<'' | 'roll.child.failed' | 'roll.child.denied'>('');
  protected readonly opening = signal(false);
  protected readonly typed = signal('');
  protected readonly wrong = signal(false);
  private readonly head = viewChild.required<ElementRef<HTMLElement>>('head');
  private readonly loads = newestOf();

  constructor() {
    afterNextRender(() => this.head().nativeElement.focus());
    effect(() => {
      const id = this.studentId();
      untracked(() => {
        this.typed.set(this.arrived());
        void this.load(id, false);
      });
    });
  }

  private async load(id: string, openInfo: boolean): Promise<void> {
    const newest = this.loads();
    this.failed.set('');
    try {
      const child = await this.api.child(id, openInfo);
      if (newest()) this.child.set(child);
    } catch (error) {
      if (!newest() || error instanceof StepUpCancelled) return;
      console.warn('the window of a child did not load', error);
      this.failed.set((error as Error).message === 'student' ? 'roll.child.denied' : 'roll.child.failed');
    }
  }

  protected async open(): Promise<void> {
    this.opening.set(true);
    await this.load(this.studentId(), true);
    this.opening.set(false);
  }

  protected save(): void {
    const time = this.typed().trim();
    this.wrong.set(!/^([01]\d|2[0-3]):[0-5]\d$/.test(time));
    if (!this.wrong()) this.late.emit(time);
  }
}
