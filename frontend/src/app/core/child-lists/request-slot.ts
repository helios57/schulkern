import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';

/** The place of the feature comm below a list with own fields: the questions to the parents (slice 9B.22; UJ-17.S213). Without the feature the team fills the list in itself. */
@Component({
  selector: 'sk-request-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="inputs()" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RequestSlot {
  private readonly session = inject(SessionStore);
  readonly listId = input.required<string>();
  readonly siteId = input.required<string>();
  readonly levelId = input.required<string>();
  /** The opening of the page, for the log. */
  readonly openingId = input.required<string>();
  protected readonly inputs = computed(() => ({
    listId: this.listId(),
    siteId: this.siteId(),
    levelId: this.levelId(),
    openingId: this.openingId(),
  }));
  protected readonly card = lazyCard(
    async () => (await import('../../features/comm/list-request-card')).ListRequestCard,
    () => this.session.features().includes('comm'),
  );
}
