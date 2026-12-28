import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Injectable, effect, inject, input, signal } from '@angular/core';
import { lazyCard } from '../../../core/lazy-card';

/** Which week a page shows: the usual one, or a special day in its place. The page provides it, the slot fills it. */
@Injectable()
export class SpecialChoice {
  /** The special day on the screen; empty for the usual week. */
  readonly shown = signal('');
  /** A special day holds today, so nothing of the usual week comes next. */
  readonly today = signal(false);
}

/** The place of the special days in a week (issue 562): they load on their own, so the page does not wait for them. */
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
  protected readonly week = lazyCard(
    () => import('./special-week').then((m) => m.SpecialWeekCard),
    () => !!this.epochId(),
  );

  constructor() {
    const choice = inject(SpecialChoice);
    // Another child or another epoch: her usual week until her special days are here.
    effect(() => {
      this.epochId();
      this.studentId();
      choice.shown.set('');
      choice.today.set(false);
    });
  }
}
