import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { PastConference } from '../../../gen/schulkern/comm/v1/conference_rounds';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { numericDate } from '../../core/people/labels';
import { roundsDictionary } from './comm.i18n';
import { RoundsApi } from './rounds.api';

/**
 * The conferences with the parents of a child that have taken place, with the day and the team (REQ-CUST-COMM-027; UJ-04.S94), for her team, her coach and
 * the office; without one there is no card.
 */
@Component({
  selector: 'sk-past-conferences',
  providers: [RoundsApi],
  template: `
    @if (ready() && list().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="pd-t-cf" data-e2e="person.conferences">
        <h2 class="sk-h3 sk-m0" id="pd-t-cf">{{ i18n.t('rounds.past') }}</h2>
        @for (c of list(); track $index) {
          <div class="sk-row" data-e2e="person.conference">
            <span class="sk-grow sk-min0">
              <span class="sk-strong sk-block sk-num">{{ title(c) }}</span>
              <span class="sk-sm sk-block">{{ i18n.t('rounds.past.team', { names: c.team.join(', ') }) }}</span>
              @if (c.guardianNames.length > 0) {
                <span class="sk-sm sk-muted">{{
                  i18n.t('rounds.past.with', { names: c.guardianNames.join(', ') })
                }}</span>
              }
            </span>
          </div>
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PastConferences {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RoundsApi);
  readonly studentId = input.required<string>();
  protected readonly ready = cardTexts(['rounds', roundsDictionary]);
  protected readonly list = signal<readonly PastConference[]>([]);

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.studentId();
      const call = ++latest;
      untracked(() =>
        this.api.past(id).then(
          (list) => {
            if (call === latest) this.list.set(list);
          },
          () => {
            // Whoever is not in her team has no such card.
            if (call === latest) this.list.set([]);
          },
        ),
      );
    });
  }

  protected title(c: PastConference): string {
    return [`${numericDate(c.day)}, ${c.startsAt}`, c.roundName].filter((t) => t).join(' · ');
  }
}
