import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Directive, Injectable, inject, input, signal } from '@angular/core';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';

/** A phone number that was tapped: about which child, and whose: the ID or the name of the person, empty for the child's own. */
export interface Call {
  studentId: string;
  whose: string;
}

/** The last call from a page, until the feature comm has asked about it. Provided by the page, together with Leave. */
@Injectable()
export class Calls {
  readonly last = signal<Call | undefined>(undefined);
}

/** Around the phone numbers of one person: a tap on one of them is remembered, and the link does what it always does. */
@Directive({ selector: '[skCalls]', host: { '(click)': 'tapped($event)' } })
export class CallLinks {
  private readonly calls = inject(Calls);
  /** The child it is about. */
  readonly skCalls = input.required<string>();
  readonly callsGuardian = input('');

  protected tapped(event: Event): void {
    if (event.target instanceof Element && event.target.closest('a[href^="tel:"]'))
      this.calls.last.set({ studentId: this.skCalls(), whose: this.callsGuardian() });
  }
}

/** The place of the question *Gespräch notieren?* of the feature comm (slice 9B.45; UJ-04.S97); loaded with the first tap, empty without the feature. */
@Component({
  selector: 'sk-call-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (card(); as type) {
      <ng-container [ngComponentOutlet]="type" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CallSlot {
  private readonly session = inject(SessionStore);
  private readonly calls = inject(Calls);
  private called = false;
  protected readonly card = lazyCard(
    async () => (await import('../../features/comm/call-note')).CallNote,
    () => this.session.features().includes('comm') && (this.called ||= !!this.calls.last()),
  );
}
