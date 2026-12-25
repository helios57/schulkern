import { ChangeDetectionStrategy, Component, ElementRef, computed, inject, input, viewChild } from '@angular/core';
import de from '../../../i18n/de-CH/search.json';
import en from '../../../i18n/en/search.json';
import fr from '../../../i18n/fr-CH/search.json';
import it from '../../../i18n/it-CH/search.json';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n, Locale } from '../i18n/i18n';
import { value } from '../people/labels';
import { ListSearch } from './search';

/** Its few texts come with it, so a page of any area can hold it without a dictionary to load. */
const TEXTS: Record<Locale, typeof de> = { 'de-CH': de, 'fr-CH': fr, 'it-CH': it, en };

let next = 0;

/**
 * The search field of every list with people (REQ-CUST-GOV-078; ListSearch holds what is typed): below it how many of how many are found, and when it is
 * nobody the words for it with the way back to the whole list. The page itself says what an empty list without a search means.
 */
@Component({
  selector: 'sk-people-search',
  imports: [Button, Icon],
  template: `
    <label class="sk-label" [attr.for]="id">{{ texts().label }}</label>
    <input
      #field
      class="sk-input"
      type="search"
      autocomplete="off"
      maxlength="100"
      [attr.id]="id"
      [attr.aria-describedby]="id + '-found'"
      [placeholder]="hint() || texts()[by()]"
      [value]="search().text()"
      (input)="search().text.set(value($event))"
      [attr.data-e2e]="name()"
    />
    <span class="sk-help sk-num" role="status" [attr.id]="id + '-found'" data-e2e="search.found">{{ found() }}</span>
    @if (search().on() && shown() === 0) {
      <span class="sk-row" data-e2e="search.none">
        <sk-icon name="search" /><span class="sk-grow">{{ texts().none }}</span>
        <button skButton type="button" (click)="clear()" data-e2e="search.clear">{{ texts().clear }}</button>
      </span>
    }
  `,
  host: {
    class: 'sk-field',
    role: 'search',
    '[style.width.%]': '100',
    '[style.max-width.rem]': '26',
    '[attr.data-print]': 'printed()',
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PeopleSearch {
  private readonly i18n = inject(I18n);
  readonly search = input.required<ListSearch>();
  /** What the list can be searched by, for the hint in the field. */
  readonly by = input<'children' | 'adults' | 'all' | 'names'>('children');
  /** Another hint, for a list that can be searched by more. */
  readonly hint = input('');
  /** How many rows the page shows, and how many there are without the search; left out by a page that says both itself. */
  readonly shown = input<number>();
  readonly of = input<number>();
  /** The data-e2e of the field. */
  readonly name = input('search');
  protected readonly value = value;
  protected readonly id = `sk-search-${next++}`;
  private readonly field = viewChild.required<ElementRef<HTMLInputElement>>('field');
  protected readonly texts = computed(() => TEXTS[this.i18n.locale()]);
  protected readonly found = computed(() =>
    this.search().on() && this.shown() !== undefined && this.of() !== undefined
      ? this.texts().found.replace('{n}', `${this.shown()}`).replace('{of}', `${this.of()}`)
      : '',
  );

  /** What the head of a printout says of the search: the print sheet leaves the field out, and the shell writes the head (writePrintHead). */
  protected readonly printed = computed(() =>
    this.search().on()
      ? [this.texts().printed.replace('{text}', this.search().said()), this.found()].filter(Boolean).join(', ')
      : null,
  );

  /** Empties the search; the button goes, so the focus moves to the field. */
  clear(): void {
    this.search().text.set('');
    this.field().nativeElement.focus();
  }
}
