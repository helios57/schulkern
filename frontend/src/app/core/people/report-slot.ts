import { NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  Type,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { SessionStore } from '../rpc/session.store';

/**
 * The place of the feature learning on the start page of whoever writes in year reports, the line with her open fields (slice 6B.7; UJ-02.S87), and with `studentId` on the page of a child,
 * her finished year reports (slice 6B.9; UJ-02.E89). Loaded only while the school has the feature on; without it the place is empty.
 */
@Component({
  selector: 'sk-report-slot',
  imports: [NgComponentOutlet],
  template: `
    @if (line(); as type) {
      <ng-container [ngComponentOutlet]="type" [ngComponentOutletInputs]="inputs()" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportSlot {
  private readonly session = inject(SessionStore);
  readonly studentId = input('');
  protected readonly inputs = computed(() => (this.studentId() ? { studentId: this.studentId() } : {}));
  protected readonly line = signal<Type<unknown> | null>(null);

  constructor() {
    effect(() => {
      const on = this.session.features().includes('learning');
      if (!on) this.line.set(null);
      else if (!untracked(this.line)) {
        if (untracked(this.studentId))
          void import('../../features/learning/student-reports').then((m) => this.line.set(m.StudentReports));
        else void import('../../features/learning/open-line').then((m) => this.line.set(m.OpenLine));
      }
    });
  }
}
