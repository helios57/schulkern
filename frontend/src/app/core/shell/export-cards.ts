import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ViewContainerRef,
  afterNextRender,
  inject,
  output,
  viewChild,
} from '@angular/core';
import mealsCss from '../../../styles/meals.css' with { loader: 'file' };
import { I18n } from '../i18n/i18n';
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
  private readonly i18n = inject(I18n);
  private readonly page = inject(DestroyRef);
  private readonly host = viewChild.required('host', { read: ViewContainerRef });
  /** One of the cards has exported something: the page reads its history again. */
  readonly exported = output<void>();

  constructor() {
    afterNextRender(() => void this.load());
  }

  private async load(): Promise<void> {
    if (!mealExportOn(this.session.features())) return;
    const [{ MealExportCard }, { mealsDictionary }] = await Promise.all([
      import('../../features/meals/export-card'),
      import('../../features/meals/meals.i18n'),
      loadStyles(mealsCss),
    ]);
    await this.i18n.register('meals', mealsDictionary);
    if (this.page.destroyed) return; // she has left the page while the card was loading
    const card = this.host().createComponent(MealExportCard);
    card.setInput('history', false);
    card.instance.exported.subscribe(() => this.exported.emit());
  }
}
