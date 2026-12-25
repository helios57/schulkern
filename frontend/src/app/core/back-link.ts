import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { Icon } from '../ui/icon';
import { WayBack } from './way-back';

/**
 * The arrow back of a page: `<a sk-back routerLink="/settings">Einstellungen</a>` (REQ-TECH-RPC-008, issue 432). The link and its text name the
 * page above, for a page that was opened directly. Whoever came from another page of Schulkern reads that one's name and gets back to it as
 * she left it (`WayBack`).
 */
@Component({
  // eslint-disable-next-line @angular-eslint/component-selector -- the arrow stays the link it is, with its address and its button style
  selector: 'a[sk-back]',
  imports: [Icon],
  template: `<sk-icon name="back" />
    @if (wayBack.from(); as name) {
      <span>{{ name }}</span>
    } @else {
      <ng-content />
    }`,
  // Where the frame has the arrow to the notices, that of the page is the same once more.
  host: { class: 'sk-back', '[hidden]': 'wayBack.toNotices() && !frame()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BackLink {
  protected readonly wayBack = inject(WayBack);
  /** The arrow of the frame (shell.html). */
  readonly frame = input(false);
}
