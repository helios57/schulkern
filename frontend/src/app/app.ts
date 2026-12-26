import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { PushNotice } from './core/account/push-notice';
import { SessionEnd } from './core/session-end';

/**
 * The root: the bare shell before sign-in (core/shell/bare.ts), the signed-in shell after (core/shell/shell.ts), and over both the question before
 * entries are lost that nobody else has (SessionEnd).
 */
@Component({
  selector: 'sk-root',
  imports: [NgComponentOutlet, RouterOutlet],
  template: `
    <router-outlet />
    @if (sessionEnd.question(); as q) {
      <ng-container [ngComponentOutlet]="sessionEnd.sheet()" [ngComponentOutletInputs]="{ question: q }" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class App {
  protected readonly sessionEnd = inject(SessionEnd);

  constructor() {
    // A tapped push finds the page also before the sign-in.
    inject(PushNotice);
  }
}
