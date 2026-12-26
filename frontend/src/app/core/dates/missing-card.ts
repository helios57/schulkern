import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { KeptYearPart, YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { I18n, I18nKey } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { datesDictionary } from './dates.i18n';
import { CHILD_PARTS, PartText, partText } from './part-texts';
import { YearPartApi } from './parts.api';

/**
 * A part of the next school year on the page where the year is prepared (board Rollover; REQ-CUST-GOV-080, -085; UJ-07.S39, S41): whether the team has it
 * and who has not confirmed it. It holds nothing back. For the school admin alone.
 */
@Component({
  selector: 'sk-part-missing',
  imports: [Button, RouterLink],
  providers: [YearPartApi],
  template: `
    @if (kept(); as k) {
      <h3 class="sk-label sk-m0">{{ i18n.t(text('title'), { year: yearName() }) }}</h3>
      <p class="sk-sm sk-m0" [attr.data-e2e]="'schoolyear.' + name() + '.state'">
        @if (!k.released) {
          {{ i18n.t(text('not')) }}
        } @else if (names()) {
          {{ i18n.t('dates.preview.missing') }}: {{ names() }}. {{ i18n.t('dates.preview.missing.help') }}
        } @else {
          {{ i18n.t(text('none')) }}
        }
      </p>
      <a
        skButton
        [type]="null"
        class="sk-self-start"
        [routerLink]="name() === 'dates' ? '/dates/preview' : '/school-year/team/' + name()"
        [queryParams]="{ year: yearId() }"
        [attr.data-e2e]="'schoolyear.' + name() + '.open'"
        >{{ i18n.t(text('link')) }}</a
      >
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight', '[attr.data-e2e]': "'schoolyear.' + name()" },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PartMissing {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(YearPartApi);
  readonly yearId = input.required<string>();
  readonly yearName = input.required<string>();
  readonly name = input.required<'dates' | keyof typeof CHILD_PARTS>();
  private readonly part = computed(() => {
    const name = this.name();
    return name === 'dates' ? YearPart.YEAR_PART_DATES : CHILD_PARTS[name];
  });
  protected readonly kept = signal<KeptYearPart | undefined>(undefined);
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
      this.api.part = this.part();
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

  protected text(text: PartText): I18nKey {
    return partText(this.part(), text);
  }
}

/** What the team has early of the next school year, part by part. */
@Component({
  selector: 'sk-parts-missing',
  imports: [PartMissing],
  template: `
    @if (texts()) {
      <section class="sk-card sk-vstack" aria-labelledby="sy-parts" data-e2e="schoolyear.parts">
        <h2 class="sk-h3 sk-m0" id="sy-parts">{{ i18n.t('dates.parts.title') }}</h2>
        <p class="sk-sm sk-m0">{{ i18n.t('dates.parts.lead') }}</p>
        <ul class="sk-sy-parts">
          @for (name of names; track name) {
            <li><sk-part-missing [name]="name" [yearId]="yearId()" [yearName]="yearName()" /></li>
          }
        </ul>
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PartsMissing {
  protected readonly i18n = inject(I18n);
  readonly yearId = input.required<string>();
  readonly yearName = input.required<string>();
  protected readonly names = ['dates', 'coaches', 'classes'] as const;
  protected readonly texts = cardTexts(['dates', datesDictionary]);
}
