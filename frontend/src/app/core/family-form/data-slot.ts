import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, Type, inject, input, signal } from '@angular/core';
import { EventStream } from '../rpc/events';

/** The place of *Angaben der Familie* on the page of a child: its card loads on its own, so the page does not wait for it (slice 9B.18). */
@Component({
  selector: 'sk-child-data-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="{ studentId: studentId() }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildDataSlot {
  readonly studentId = input.required<string>();
  protected readonly card = signal<Type<unknown> | null>(null);

  constructor() {
    void this.load();
    // The network was away while the card loaded: it comes with the connection.
    const back = inject(EventStream, { optional: true })?.snapshots.subscribe(() => void this.load());
    inject(DestroyRef).onDestroy(() => back?.unsubscribe());
  }

  private async load(): Promise<void> {
    if (this.card()) return;
    try {
      this.card.set((await import('./data-card')).ChildDataCard);
    } catch (error) {
      console.warn('the data of a child did not load', error);
    }
  }
}
