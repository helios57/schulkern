import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { KeptYearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { datesDictionary } from './dates.i18n';
import { EarlyDatesApi } from './parts.api';

/**
 * Who of the team has not confirmed the dates of the next school year, on the page where the year is prepared (board Rollover; REQ-CUST-GOV-080; UJ-07.S39).
 * It holds nothing back. For the school admin alone.
 */
@Component({
  selector: 'sk-dates-missing',
  imports: [Button, RouterLink],
  providers: [EarlyDatesApi],
  template: `
    @if (shown(); as k) {
      <section class="sk-card sk-vstack" aria-labelledby="sy-dates" data-e2e="schoolyear.dates">
        <h2 class="sk-h3 sk-m0" id="sy-dates">{{ i18n.t('dates.preview.title', { year: yearName() }) }}</h2>
        <p class="sk-sm sk-m0" data-e2e="schoolyear.dates.state">
          @if (!k.released) {
            {{ i18n.t('dates.preview.missing.not') }}
          } @else if (names()) {
            {{ i18n.t('dates.preview.missing') }}: {{ names() }}. {{ i18n.t('dates.preview.missing.help') }}
          } @else {
            {{ i18n.t('dates.preview.missing.none') }}
          }
        </p>
        <a
          skButton
          [type]="null"
          class="sk-self-start"
          routerLink="/dates/preview"
          [queryParams]="{ year: yearId() }"
          data-e2e="schoolyear.dates.open"
          >{{ i18n.t('dates.preview.missing.link') }}</a
        >
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DatesMissing {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EarlyDatesApi);
  readonly yearId = input.required<string>();
  readonly yearName = input.required<string>();
  private readonly texts = cardTexts(['dates', datesDictionary]);
  private readonly kept = signal<KeptYearPart | undefined>(undefined);
  protected readonly shown = computed(() => (this.texts() ? this.kept() : undefined));
  protected readonly names = computed(() =>
    this.kept()
      ?.readers.filter((r) => r.open || r.changed > 0)
      .map((r) => r.name)
      .join(', '),
  );

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const id = this.yearId();
      const call = ++latest;
      untracked(
        () =>
          void this.api
            .get(id)
            .then((answer) => call === latest && this.kept.set(answer.kept))
            .catch((error: unknown) => console.warn('who has not confirmed did not load', error)),
      );
    });
  }
}
