import { NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  Injectable,
  computed,
  effect,
  inject,
  input,
  signal,
} from '@angular/core';
import { lazyCard } from '../../../core/lazy-card';
import { EventStream } from '../../../core/rpc/events';

/** The live event of every change of a special day, its offerings and enrolments. */
export const SPECIAL_EVENT = 'schulkern.epochs.v1.SpecialDaysChanged';

/** Which week a page shows: the usual one, or a special day in its place. The page provides it, the slot fills it. */
@Injectable()
export class SpecialChoice {
  /** The special day on the screen; empty for the usual week. */
  readonly shown = signal('');
  /** A special day holds today, so nothing of the usual week comes next. */
  readonly today = signal(false);
}

/**
 * The place of the special days in a week (issue 562): they load on their own, so the page does not wait for them, and only while the epoch has
 * one, so nobody loads them for a usual week (REQ-TECH-SYS-004).
 */
@Component({
  selector: 'sk-special-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (week(); as type) {
      <ng-container
        [ngComponentOutlet]="type"
        [ngComponentOutletInputs]="{ epochId: epochId(), studentId: studentId() }"
      />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SpecialSlot {
  readonly epochId = input.required<string>();
  /** The child whose week it is; empty for the student herself and for a teacher. */
  readonly studentId = input('');
  /** A released special day lies in the epoch, as far as the page knows. */
  readonly there = input(true);
  /** One was released, changed or deleted while the page was open. */
  private readonly heard = signal(false);
  private readonly on = computed(() => !!this.epochId() && (this.there() || this.heard()));
  protected readonly week = lazyCard(() => import('./special-week').then((m) => m.SpecialWeekCard), this.on);

  constructor() {
    const choice = inject(SpecialChoice);
    const live = inject(EventStream, { optional: true })
      ?.of(SPECIAL_EVENT)
      .subscribe(() => this.heard.set(true));
    inject(DestroyRef).onDestroy(() => live?.unsubscribe());
    // Another child or another epoch: her usual week until her special days are here.
    effect(() => {
      this.epochId();
      this.studentId();
      this.on();
      choice.shown.set('');
      choice.today.set(false);
    });
  }
}
