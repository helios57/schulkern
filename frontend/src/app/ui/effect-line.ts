import { ChangeDetectionStrategy, Component } from '@angular/core';
import { Icon } from './icon';

/**
 * The effect line (`sk-notice-line`): next to a form's save button it says who the change will
 * inform before anyone saves (ADR-23, "always communicated"; boards PersonEdit, Classes):
 *
 *   <sk-effect-line>Ändern sich Rechte eines Elternteils, wird dieser Elternteil informiert.</sk-effect-line>
 */
@Component({
  selector: 'sk-effect-line',
  imports: [Icon],
  template: `<sk-icon name="bell" /><span><ng-content /></span>`,
  host: { class: 'sk-notice-line', role: 'note' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EffectLine {}
