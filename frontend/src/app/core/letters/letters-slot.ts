import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { lazyCard } from '../lazy-card';

/** The place of *Schulgemeinde* and *Briefe* on the page of a child: the cards load on their own, so the page does not wait for them (slices 9B.49, 9B.50). */
@Component({
  selector: 'sk-letters-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (commune(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LettersSlot {
  readonly studentId = input.required<string>();
  protected readonly commune = lazyCard(() => import('./commune-card').then((m) => m.CommuneCard));
  protected readonly card = lazyCard(() => import('./letters-card').then((m) => m.LettersCard));
}
