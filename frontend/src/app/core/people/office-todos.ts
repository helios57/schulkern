import { Injectable, computed, signal } from '@angular/core';

/**
 * The open work that the rows of the enabled features show on the dashboard (milestone 5B): each row says how much it has, so the
 * dashboard knows whether there is nothing to do. Core names no feature; a feature that is off has no row.
 */
@Injectable({ providedIn: 'root' })
export class OfficeTodos {
  private readonly counts = signal<Readonly<Record<string, number>>>({});
  readonly any = computed(() => Object.values(this.counts()).some((n) => n > 0));

  set(feature: string, count: number): void {
    this.counts.update((all) => ({ ...all, [feature]: count }));
  }
}
