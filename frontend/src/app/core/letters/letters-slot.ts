import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { lazyCard } from '../lazy-card';

/** The place of *Briefe* on the page of a child: its card loads on its own, so the page does not wait for it (slice 9B.49). */
@Component({
  selector: 'sk-letters-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LettersSlot {
  readonly studentId = input.required<string>();
  protected readonly card = lazyCard(() => import('./letters-card').then((m) => m.LettersCard));
}
