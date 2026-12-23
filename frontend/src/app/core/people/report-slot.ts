import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Type, effect, inject, signal, untracked } from '@angular/core';
import { SessionStore } from '../rpc/session.store';

/**
 * The place of the feature learning on a teacher's start page (slice 6B.7; UJ-02.S87): the line with her open fields is loaded only while the
 * school has the feature on; without it the place is empty.
 */
@Component({
  selector: 'sk-report-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (line(); as type) {
      <ng-container [ngComponentOutlet]="type" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportSlot {
  private readonly session = inject(SessionStore);
  protected readonly line = signal<Type<unknown> | null>(null);

  constructor() {
    effect(() => {
      const on = this.session.features().includes('learning');
      if (!on) this.line.set(null);
      else if (!untracked(this.line)) {
        void import('../../features/learning/open-line').then((m) => this.line.set(m.OpenLine));
      }
    });
  }
}
