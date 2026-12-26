import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';

/**
 * The place of the feature comm on the page of a child: the conferences with her parents, the short talks and the notes (slices 9B.40, 9B.45; UJ-04.S94 to S97), with the Leave of the page. Loaded with
 * its texts only while the school has the feature on; without it the place is empty.
 */
@Component({
  selector: 'sk-conference-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConferenceSlot {
  private readonly session = inject(SessionStore);
  readonly studentId = input.required<string>();
  protected readonly card = lazyCard(
    async () => (await import('../../features/comm/conference-notes')).ConferenceNotes,
    () => this.session.features().includes('comm'),
  );
}
