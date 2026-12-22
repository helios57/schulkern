import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { EmergencyContact } from '../../../gen/schulkern/core/v1/contacts';
import type { EmergencyCard } from '../../../gen/schulkern/health/v1/health';
import { I18n } from '../../core/i18n/i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { allergyText, callsOf } from './health';

/**
 * What a helper needs first on an emergency card (board EmergencyCard): the allergies, the emergency hint, or after a revoked consent only the
 * safety flag. What does not open is said, never left empty.
 */
@Component({
  selector: 'sk-card-important',
  imports: [Chip, Icon],
  template: `
    @if (flag()) {
      <div class="sk-hp-first" data-e2e="card.flag">{{ i18n.t('health.flag') }}</div>
      <p class="sk-sm sk-muted sk-m0">{{ i18n.t('health.card.flagText') }}</p>
    } @else {
      @for (a of allergies(); track a.text) {
        <div class="sk-cluster">
          <span class="sk-hp-first" data-e2e="card.allergy">{{ a.text }}</span>
          @if (a.severe) {
            <span skChip tone="danger"><sk-icon name="alert" />{{ i18n.t('health.life') }}</span>
          }
        </div>
      }
      @if (card().emergencyHint; as hint) {
        @if (hint.unreadable) {
          <p class="sk-error sk-m0" data-e2e="card.unreadable">{{ i18n.t('health.card.unreadable') }}</p>
        } @else if (hint.text) {
          <div data-e2e="card.hint">
            <div class="sk-xs sk-muted sk-strong">{{ i18n.t('health.field.hint') }}</div>
            <div class="sk-hp-second sk-wrap-anywhere" data-e2e="card.hint.text">{{ hint.text }}</div>
          </div>
        } @else if (allergies().length === 0) {
          <p class="sk-m0" data-e2e="card.nothing">{{ i18n.t('health.card.nothing') }}</p>
        }
      }
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CardImportant {
  protected readonly i18n = inject(I18n);
  readonly card = input.required<EmergencyCard>();
  protected readonly flag = computed(() => this.card().safetyFlag);
  protected readonly allergies = computed(() =>
    this.card().allergies.map((a) => ({ text: allergyText(this.i18n, a), severe: a.lifeThreatening })),
  );
}

/** Whom to call, in order, each number a button of its own. */
@Component({
  selector: 'sk-call-list',
  imports: [Button, Icon],
  template: `
    <ol class="sk-hp-calls">
      @for (c of rows(); track c.id) {
        <li data-e2e="card.contact">
          <span class="sk-rank">{{ c.n }}</span>
          <span class="sk-hp-person">
            <span class="sk-strong sk-block sk-wrap-anywhere" data-e2e="card.contact.name">{{ c.name }}</span>
            <span class="sk-xs sk-muted sk-block">{{ c.what }}</span>
          </span>
          @for (call of c.calls; track call.href) {
            <a
              skButton
              class="sk-num"
              [class.sk-hp-big]="large()"
              [href]="call.href"
              [attr.aria-label]="i18n.t('health.card.callName', { name: c.name, phone: call.text })"
              data-e2e="card.contact.phone"
              ><sk-icon name="phone" />{{ call.text }}</a
            >
            <!-- Buttons are not printed; on paper the number stands as text. -->
            <span class="sk-hp-printed sk-num sk-strong" data-e2e="card.contact.printed">{{ call.text }}</span>
          } @empty {
            <span class="sk-sm sk-muted">{{ i18n.t('health.card.noPhone') }}</span>
          }
        </li>
      }
    </ol>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CallList {
  protected readonly i18n = inject(I18n);
  readonly contacts = input.required<readonly EmergencyContact[]>();
  readonly large = input(false);
  protected readonly rows = computed(() =>
    this.contacts().map((c, i) => ({
      id: c.id,
      n: i + 1,
      name: c.name,
      what: c.relationship || (c.guardian ? this.i18n.t('health.contacts.guardian') : ''),
      calls: callsOf(c),
    })),
  );
}
