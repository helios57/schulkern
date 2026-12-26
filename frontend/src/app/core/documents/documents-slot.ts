import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { lazyCard } from '../lazy-card';

/** The place of *Dokumente* on the page of a child or of a member of the team: its card loads on its own, so the page does not wait for it (slices 9B.47, 9B.48). */
@Component({
  selector: 'sk-documents-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container
        [ngComponentOutlet]="type"
        [ngComponentOutletInputs]="{ studentId: studentId(), userId: userId() }"
      />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DocumentsSlot {
  readonly studentId = input('');
  readonly userId = input('');
  protected readonly card = lazyCard(() => import('./documents-card').then((m) => m.DocumentsCard));
}
