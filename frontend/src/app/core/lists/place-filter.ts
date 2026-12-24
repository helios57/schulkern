import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  input,
  output,
  viewChildren,
} from '@angular/core';
import { Field, Input } from '../../ui/field';
import { I18n, I18nKey } from '../i18n/i18n';
import { value } from '../people/labels';

/** A site or a level by its name. */
export interface Place {
  readonly id: string;
  readonly name: string;
}

/** What a list is narrowed to; an empty ID is all. */
export interface PlaceChoice {
  readonly siteId: string;
  readonly levelId: string;
}

/** The levels that exist at a site (every level for all sites): those that somebody of the list has there. */
export function levelsAt(levels: readonly Place[], pairs: readonly PlaceChoice[], siteId: string): readonly Place[] {
  if (!siteId) return levels;
  const there = new Set(pairs.filter((p) => p.siteId === siteId).map((p) => p.levelId));
  return levels.filter((l) => there.has(l.id));
}

/** The choice as it can be shown: a site or a level that the list does not have (any more, or at that site) is all. */
export function shownChoice(
  choice: PlaceChoice,
  sites: readonly Place[],
  levels: readonly Place[],
  pairs: readonly PlaceChoice[],
): PlaceChoice {
  const siteId = sites.length > 1 && sites.some((s) => s.id === choice.siteId) ? choice.siteId : '';
  const offered = levels.length > 1 ? levelsAt(levels, pairs, siteId) : [];
  return { siteId, levelId: offered.some((l) => l.id === choice.levelId) ? choice.levelId : '' };
}

/** "Lernwil · Alle Stufen": what a printout of a list is narrowed to; a school with one site or one level has no word for it. */
export function placeLine(
  i18n: I18n,
  choice: PlaceChoice,
  there: { readonly sites: readonly Place[]; readonly levels: readonly Place[] } | undefined,
): string {
  const name = (places: readonly Place[], id: string, all: I18nKey) =>
    places.length > 1 ? (places.find((p) => p.id === id)?.name ?? i18n.t(all)) : '';
  return [
    name(there?.sites ?? [], choice.siteId, 'lists.filter.allSites'),
    name(there?.levels ?? [], choice.levelId, 'lists.filter.allLevels'),
  ]
    .filter(Boolean)
    .join(' · ');
}

/**
 * The filter of the school's lists (REQ-CUST-GOV-050; UJ-17.S120): the site first, then the levels that exist there, each also *Alle*. It holds no
 * state: the page gives it what there is and what is chosen, and takes what somebody picks, always a pair that fits together. A school with one
 * site or one level sees no choice for it. Fields of the page (a day, a part of the day) stand in the same row: put them inside the element.
 */
@Component({
  selector: 'sk-place-filter',
  imports: [Field, Input],
  template: `
    @if (sites().length > 1) {
      <sk-field class="sk-place-pick" [label]="i18n.t('lists.filter.site')">
        <select #field skInput (change)="pickSite(value($event))" data-e2e="lists.filter.site">
          <option value="" [selected]="shown().siteId === ''">{{ i18n.t('lists.filter.allSites') }}</option>
          @for (s of sites(); track s.id) {
            <option [value]="s.id" [selected]="shown().siteId === s.id">{{ s.name }}</option>
          }
        </select>
      </sk-field>
    }
    @if (levels().length > 1) {
      <sk-field class="sk-place-pick" [label]="i18n.t('lists.filter.level')">
        <select #field skInput (change)="pickLevel(value($event))" data-e2e="lists.filter.level">
          <option value="" [selected]="shown().levelId === ''">{{ i18n.t('lists.filter.allLevels') }}</option>
          @for (l of offered(); track l.id) {
            <option [value]="l.id" [selected]="shown().levelId === l.id">{{ l.name }}</option>
          }
        </select>
      </sk-field>
    }
    <ng-content />
  `,
  host: { class: 'sk-place-filter', role: 'group', '[attr.aria-label]': "i18n.t('lists.filter.label')" },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlaceFilter {
  protected readonly i18n = inject(I18n);
  protected readonly value = value;

  /** The sites and the levels of the list, in the order to show. */
  readonly sites = input.required<readonly Place[]>();
  readonly levels = input.required<readonly Place[]>();
  /** Which level exists at which site: a pair for everybody on the list will do. */
  readonly pairs = input.required<readonly PlaceChoice[]>();
  readonly choice = input.required<PlaceChoice>();
  readonly picked = output<PlaceChoice>();

  protected readonly shown = computed(() => shownChoice(this.choice(), this.sites(), this.levels(), this.pairs()));
  protected readonly offered = computed(() => levelsAt(this.levels(), this.pairs(), this.shown().siteId));

  private readonly fields = viewChildren<ElementRef<HTMLSelectElement>>('field');

  /** The page did not take what was picked: the fields stand on what is chosen again, as the browser moved them with the click. */
  restore(): void {
    for (const { nativeElement: field } of this.fields())
      field.value = field.dataset['e2e'] === 'lists.filter.site' ? this.shown().siteId : this.shown().levelId;
  }

  /** Another site keeps the level when it exists there too. */
  protected pickSite(siteId: string): void {
    this.picked.emit(shownChoice({ siteId, levelId: this.shown().levelId }, this.sites(), this.levels(), this.pairs()));
  }

  protected pickLevel(levelId: string): void {
    this.picked.emit({ siteId: this.shown().siteId, levelId });
  }
}
