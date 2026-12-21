import { Injectable, signal } from '@angular/core';

/**
 * The coaching settings of the grid on the page *Zeitfenster* (slice 2F.9c; REQ-CUST-ACAD-054), set by the panel of the
 * feature epochs for the rows and the week preview of the page, which cannot read them itself: a window that coaching may
 * lie in carries the mark *Coaching wählbar*.
 */
@Injectable({ providedIn: 'root' })
export class CoachingNotes {
  /** The grid, whether Coaching-Termine are on there and its marked windows (IDs); nothing until the panel has loaded them. */
  readonly marks = signal<{ gridId: string; enabled: boolean; windowIds: ReadonlySet<string> }>({
    gridId: '',
    enabled: false,
    windowIds: new Set(),
  });
}
