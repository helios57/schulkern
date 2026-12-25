import {
  ChangeDetectionStrategy,
  Component,
  ViewContainerRef,
  effect,
  inject,
  output,
  untracked,
  viewChild,
} from '@angular/core';
import mealsCss from '../../../styles/meals.css' with { loader: 'file' };
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { loadStyles } from '../styles';
import { mealExportOn } from './features';

/**
 * The cards that other features bring to the office's *Exporte* (ADR-24: a feature never imports another, so core places them). Each
 * loads its own code, and only while its feature is on.
 */
@Component({
  selector: 'sk-export-cards',
  template: `<ng-container #host />`,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ExportCards {
  private readonly session = inject(SessionStore);
  private readonly host = viewChild.required('host', { read: ViewContainerRef });
  private readonly meals = lazyCard(
    async () => {
      const [m] = await Promise.all([import('../../features/meals/export-card'), loadStyles(mealsCss)]);
      return m.MealExportCard;
    },
    () => mealExportOn(this.session.features()),
  );
  /** One of the cards has exported something: the page reads its history again. */
  readonly exported = output<void>();

  constructor() {
    effect(() => {
      const [host, type] = [this.host(), this.meals()];
      untracked(() => {
        host.clear();
        if (!type) return;
        const card = host.createComponent(type);
        card.setInput('history', false);
        card.instance.exported.subscribe(() => this.exported.emit());
      });
    });
  }
}
