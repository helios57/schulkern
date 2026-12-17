import { Injectable, signal } from '@angular/core';

/**
 * The grades that also see a time grid (*Auch sichtbar für*, slice 2D.17), set by the panel of the feature epochs for the
 * scope line of the settings page, which cannot read them itself: the page shows *Spielhausen · Oberstufe · auch 4. Klasse*.
 */
@Injectable({ providedIn: 'root' })
export class GridRuleNotes {
  /** The grid and the grades its rules name, in the order of the list; none until the panel has loaded them. */
  readonly rules = signal<{ gridId: string; grades: readonly number[] }>({ gridId: '', grades: [] });
}
