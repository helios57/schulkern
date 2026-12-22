import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Type, effect, inject, input, signal, untracked } from '@angular/core';
import { SessionStore } from '../rpc/session.store';

/**
 * The place of the feature health on a student's page (slice 6A.1; UJ-06.S21, S27): its card is loaded only while the school has the feature
 * on; without it the place is empty. The feature decides what the reader sees.
 */
@Component({
  selector: 'sk-health-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HealthSlot {
  private readonly session = inject(SessionStore);
  readonly studentId = input.required<string>();
  protected readonly card = signal<Type<unknown> | null>(null);

  constructor() {
    effect(() => {
      const on = this.session.features().includes('health');
      if (!on) this.card.set(null);
      else if (!untracked(this.card)) {
        void import('../../features/health/summary-card').then((m) => this.card.set(m.HealthSummary));
      }
    });
  }
}
