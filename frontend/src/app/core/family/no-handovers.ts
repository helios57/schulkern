import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import type { GuardianLink, NotTo } from '../../../gen/schulkern/core/v1/people';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { value } from '../people/labels';
import { PickupApi } from './pickup.api';

/**
 * Whom the child is not handed over to, on her page in the office (board PersonDetail; REQ-CUST-SAFE-012; UJ-10.S50): the notes, and the form for
 * one more, a guardian of hers or a name. It is a hint for whoever hands her over: it blocks nothing and tells nobody.
 */
@Component({
  selector: 'sk-no-handovers',
  imports: [Button, Chip, Field, Icon, Input],
  template: `
    <section class="sk-card sk-vstack" aria-labelledby="pd-not-to" data-e2e="noHandover">
      <h2 class="sk-h3 sk-m0" id="pd-not-to">{{ i18n.t('family.notTo.title') }}</h2>
      <p class="sk-sm sk-muted sk-m0">{{ i18n.t('family.notTo.lead') }}</p>
      @for (n of notTo(); track n.id) {
        <div class="sk-cluster">
          <span skChip tone="danger" class="sk-pd-forbidden" data-e2e="noHandover.name"
            ><sk-icon name="alert" />{{ i18n.t('people.person.notTo', { name: n.name }) }}</span
          >
          <button
            skButton
            variant="ghost"
            [disabled]="busy()"
            (click)="send(api.remove(n.id))"
            [attr.aria-label]="i18n.t('family.notTo.remove.of', { name: n.name })"
            data-e2e="noHandover.remove"
          >
            {{ i18n.t('family.notTo.remove') }}
          </button>
        </div>
      }
      <form class="sk-vstack" novalidate (submit)="$event.preventDefault(); add()">
        @if (free().length > 0) {
          <sk-field [label]="i18n.t('family.notTo.who')">
            <select skInput (change)="guardian.set(value($event))" data-e2e="noHandover.guardian">
              <option value="" [selected]="!chosen()">{{ i18n.t('family.notTo.other') }}</option>
              @for (g of free(); track g.guardianId) {
                <option [value]="g.guardianId" [selected]="chosen() === g.guardianId">{{ g.name }}</option>
              }
            </select>
          </sk-field>
        }
        @if (!chosen()) {
          <sk-field [label]="i18n.t('family.notTo.name')">
            <input
              skInput
              maxlength="120"
              autocomplete="off"
              [value]="name()"
              (input)="name.set(value($event))"
              data-e2e="noHandover.person"
            />
          </sk-field>
        }
        @if (failed()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="noHandover.failed">
            {{ i18n.t('people.person.actionFailed') }}
          </p>
        }
        <div>
          <button skButton type="submit" [disabled]="busy() || (!chosen() && !name().trim())" data-e2e="noHandover.add">
            {{ i18n.t('family.notTo.add') }}
          </button>
        </div>
      </form>
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NoHandovers {
  protected readonly i18n = inject(I18n);
  protected readonly api = inject(PickupApi);
  protected readonly value = value;

  readonly studentId = input.required<string>();
  /** The notes that stand; the page reads them again after a change. */
  readonly notTo = input.required<readonly NotTo[]>();
  readonly guardians = input.required<readonly GuardianLink[]>();

  protected readonly guardian = signal('');
  protected readonly name = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  /** The guardians without a note. */
  protected readonly free = computed(() =>
    this.guardians().filter((g) => !this.notTo().some((n) => n.name === g.name)),
  );
  protected readonly chosen = computed(() =>
    this.free().some((g) => g.guardianId === this.guardian()) ? this.guardian() : '',
  );

  protected async add(): Promise<void> {
    const guardianId = this.chosen();
    const personName = guardianId ? '' : this.name().trim();
    if (!guardianId && !personName) return;
    if (!(await this.send(this.api.add({ studentId: this.studentId(), guardianId, personName })))) return;
    this.guardian.set('');
    this.name.set('');
  }

  /** Whether a change was saved. */
  protected async send(change: Promise<void>): Promise<boolean> {
    this.busy.set(true);
    this.failed.set(false);
    try {
      await change;
      return true;
    } catch (error) {
      console.warn('whom the child is not handed to was not saved', error);
      this.failed.set(true);
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
