import { ChangeDetectionStrategy, Component, effect, inject, input, output, signal, untracked } from '@angular/core';
import type { OutdatedEmergencyList } from '../../../gen/schulkern/health/v1/emergency_list';
import { I18n } from '../../core/i18n/i18n';
import { zurichDay } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { EmergencyListApi } from './emergency-list.api';

/** *Notfallliste Spielhausen, Mittelstufe ist nicht mehr aktuell: neu drucken*, and who printed it when. */
export function outdatedText(i18n: Pick<I18n, 't'>, o: OutdatedEmergencyList): { title: string; hint: string } {
  const places = [...o.places, ...(o.onlyImportant ? [i18n.t('health.list.only.short')] : [])].join(', ');
  return {
    title: i18n.t('health.list.outdated', { places: places || i18n.t('health.list.whole') }),
    hint: i18n.t(o.printedByName ? 'health.list.printedBy' : 'health.list.printedOn', {
      date: zurichDay(o.printedAt),
      name: o.printedByName,
    }),
  };
}

/**
 * The printed lists that say something else than today, for the office on the emergency list (board EmergencyList; UJ-06.S84): print it anew, or it does
 * not hang any more. Live.
 */
@Component({
  selector: 'sk-outdated-lists',
  imports: [Button, Icon],
  template: `
    @for (o of lists(); track o.printId) {
      <div class="sk-banner" role="status" data-e2e="emergencyList.outdated">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <span class="sk-strong" data-e2e="emergencyList.outdated.text">{{ text(o).title }}</span>
          <span class="sk-xs">{{ text(o).hint }}</span>
          @if (partly()(o)) {
            <span class="sk-sm" data-e2e="emergencyList.outdated.partly">{{ i18n.t('health.list.partly') }}</span>
          }
          <div class="sk-actions">
            <button
              skButton
              variant="primary"
              [disabled]="printing()"
              (click)="print.emit(o)"
              data-e2e="emergencyList.outdated.print"
            >
              {{ i18n.t('health.list.printAgain') }}
            </button>
            <button skButton [disabled]="busy()" (click)="gone(o)" data-e2e="emergencyList.outdated.gone">
              {{ i18n.t('health.list.gone') }}
            </button>
          </div>
        </div>
      </div>
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="emergencyList.outdated.failed">
        {{ i18n.t('health.saveFailed') }}
      </p>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OutdatedLists {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EmergencyListApi);
  readonly printing = input(false);
  /** Whether a print of hers would hold a child by name alone: it is no list to hang up then. */
  readonly partly = input.required<(list: OutdatedEmergencyList) => boolean>();
  readonly print = output<OutdatedEmergencyList>();
  protected readonly lists = signal<readonly OutdatedEmergencyList[]>([]);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.prints();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const { outdated } = await this.api.tasks();
      if (call === this.latest) this.lists.set(outdated);
    } catch (error) {
      console.warn('the printed lists did not load', error);
    }
  }

  protected text(o: OutdatedEmergencyList) {
    return outdatedText(this.i18n, o);
  }

  protected async gone(o: OutdatedEmergencyList): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      await this.api.takeDown(o.printId);
      await this.load();
    } catch (error) {
      console.warn('the printed list was not taken down', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
