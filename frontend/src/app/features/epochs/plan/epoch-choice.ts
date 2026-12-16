import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import type { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { I18n } from '../../../core/i18n/i18n';
import { choosable, epochTag } from './plan';

/**
 * The epoch choice of the planner and the search list (slice 2D.21; UJ-15.S40, E29): the epochs of the school year that
 * have not ended, each with what it takes now, *Einschreibung offen*, *Fenster geschlossen* or *Einschreibung ab …*. A
 * single epoch needs no choice.
 */
@Component({
  selector: 'sk-epoch-choice',
  templateUrl: './epoch-choice.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EpochChoice {
  protected readonly i18n = inject(I18n);
  /** The epochs of the school year, by number. */
  readonly epochs = input.required<readonly Epoch[]>();
  /** The ID of the epoch on the screen. */
  readonly current = input.required<string>();
  /** The ID of the epoch picked. */
  readonly chosen = output<string>();

  protected readonly options = computed(() => choosable(this.epochs()).map((e) => ({ epoch: e, tag: epochTag(e) })));
}
