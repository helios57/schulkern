import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { PickupRestriction } from '../../../gen/schulkern/core/v1/pickup';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { firstName, restrictionDays } from './restriction-text';

/**
 * The red banner of a pickup restriction (boards Guardians and PersonDetail; REQ-CUST-SAFE-012): who may not collect the child, until when,
 * and by which decision. With `handOver` it says what the person at the door does. Whoever it names never gets it from the server.
 */
@Component({
  selector: 'sk-restriction-banner',
  imports: [Icon],
  template: `
    <div class="sk-banner sk-pk-ban" role="group" data-e2e="pickup.banner">
      <sk-icon name="alert" />
      <div class="sk-grow sk-min0">
        <strong data-e2e="pickup.banner.title">{{ title() }}</strong>
        <div class="sk-sm sk-num" data-e2e="pickup.banner.meta">{{ meta() }}</div>
        @if (handOver()) {
          <p class="sk-sm sk-m0" data-e2e="pickup.banner.act">{{ i18n.t('family.banner.act', { child: first() }) }}</p>
        }
        <ng-content />
      </div>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RestrictionBanner {
  protected readonly i18n = inject(I18n);
  readonly restriction = input.required<PickupRestriction>();
  readonly handOver = input(false);
  protected readonly first = computed(() => firstName(this.restriction().studentName));
  protected readonly title = computed(() =>
    this.i18n.t('family.banner.title', { person: this.restriction().personName, child: this.first() }),
  );
  protected readonly meta = computed(() =>
    this.i18n.t('family.banner.meta', {
      days: restrictionDays(this.i18n, this.restriction()),
      reference: this.restriction().reference,
    }),
  );
}
