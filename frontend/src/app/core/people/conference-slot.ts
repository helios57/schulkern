import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { I18n } from '../i18n/i18n';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';

/**
 * The place of the feature comm on the page of a child: the conferences with her parents that have taken place (slice 9B.40; UJ-04.S94). Loaded with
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
  private readonly i18n = inject(I18n);
  readonly studentId = input.required<string>();
  protected readonly card = lazyCard(
    async () => {
      const m = await import('../../features/comm/past-conferences');
      await this.i18n.register('rounds', m.roundsDictionary);
      return m.PastConferences;
    },
    () => this.session.features().includes('comm'),
  );
}
