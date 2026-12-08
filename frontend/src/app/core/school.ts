import { Injectable, signal } from '@angular/core';

/** What the server tells everyone about the school (GET /school.json): its name on every page. */
@Injectable({ providedIn: 'root' })
export class School {
  /** The school's name; empty until load() has answered. */
  readonly name = signal('');

  /** Loads the name before the first render. A server that does not answer leaves it empty. */
  async load(): Promise<void> {
    try {
      const response = await fetch('/school.json', { cache: 'no-cache' });
      if (!response.ok) return;
      const school = (await response.json()) as { name?: unknown };
      if (typeof school.name === 'string') this.name.set(school.name);
    } catch (error) {
      console.warn('The school could not be loaded', error);
    }
  }
}
