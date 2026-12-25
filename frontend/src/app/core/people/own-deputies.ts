import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import type { GetOwnDeputiesResponse } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { CoachDeputies, DeputiesApi } from './coach-deputies';
import { PEOPLE_EVENT } from './people.api';

/** *Stellvertretung* under *Coachees* (board CoachPlans, issue 519; UJ-16.S95, S96): a coach enters, changes and ends her own deputy. */
@Component({
  selector: 'sk-own-deputies',
  imports: [CoachDeputies],
  providers: [DeputiesApi],
  template: `
    @if (data(); as d) {
      @if (d.coachees.length > 0 || d.deputies.length > 0) {
        <section class="sk-card" aria-labelledby="own-deputies" data-e2e="coach.ownDeputies">
          <h2 class="sk-h3 sk-m0" id="own-deputies">{{ i18n.t('people.classes.deputy.own') }}</h2>
          <sk-coach-deputies
            [own]="true"
            [coach]="me()"
            [deputies]="d.deputies"
            [teachers]="d.teachers"
            [coachees]="d.coachees"
            (changed)="load()"
          />
        </section>
      }
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OwnDeputies {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DeputiesApi);
  private readonly session = inject(SessionStore);
  protected readonly data = signal<GetOwnDeputiesResponse | null>(null);
  protected readonly me = computed(() => ({
    id: this.session.me()?.userId ?? '',
    name: `${this.session.me()?.firstName} ${this.session.me()?.lastName}`,
  }));

  constructor() {
    // The school admin opens the page too; she enters deputies under *Klassen und Coaches*.
    if (this.session.view() !== Role.ROLE_TEACHER) return;
    void this.load();
    const events = inject(EventStream, { optional: true });
    const subs = [
      events?.of(PEOPLE_EVENT).subscribe(() => void this.load()),
      events?.snapshots.subscribe(() => void this.load()),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  private latest = 0;
  protected async load(): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.own();
      if (call === this.latest) this.data.set(answer);
    } catch (error) {
      console.warn('the own deputies did not load', error); // the rest of the page works without them
    }
  }
}
