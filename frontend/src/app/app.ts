import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterOutlet } from '@angular/router';

/** The root: the bare shell before sign-in (core/shell/bare.ts), the signed-in shell after (core/shell/shell.ts). */
@Component({
  selector: 'sk-root',
  imports: [RouterOutlet],
  template: `<router-outlet />`,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class App {}
