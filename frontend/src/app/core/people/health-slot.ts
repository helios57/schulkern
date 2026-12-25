import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import healthCss from '../../../styles/health.css' with { loader: 'file' };
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { loadStyles } from '../styles';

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
  protected readonly card = lazyCard(
    async () => {
      const [m] = await Promise.all([import('../../features/health/summary-card'), loadStyles(healthCss)]);
      return m.HealthSummary;
    },
    () => this.session.features().includes('health'),
  );
}
