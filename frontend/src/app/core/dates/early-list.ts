import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { cardTexts } from '../lazy-card';
import { datesDictionary } from './dates.i18n';
import { EarlyPart, PartEntry } from './early-part';

/** A part of the next school year on the page of another area, the class or the coach list, with the texts it needs there; whoever shows it loads its styles (UJ-07.S41, S42). */
@Component({
  selector: 'sk-early-list',
  imports: [EarlyPart],
  template: `
    @if (texts()) {
      <sk-early-part [part]="part()" [yearId]="yearId()" [yearName]="yearName()" [entries]="entries()" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EarlyList {
  readonly part = input.required<YearPart>();
  readonly yearId = input.required<string>();
  readonly yearName = input.required<string>();
  readonly entries = input.required<readonly PartEntry[]>();
  protected readonly texts = cardTexts(['dates', datesDictionary]);
}
