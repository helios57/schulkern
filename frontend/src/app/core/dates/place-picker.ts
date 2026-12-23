import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import type { NamedPlace, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import { I18n } from '../i18n/i18n';

/**
 * The places as the boxes show them, null for the whole school: a level at every site is that level at each of them, and in a school with one site a date of
 * that site is one of the whole school. A place that is gone has no box.
 */
export function spread(places: readonly SchoolPlace[], sites: readonly NamedPlace[]): SchoolPlace[] | null {
  if (places.length === 0) return null;
  const here = places.filter((p) => !p.gone);
  if (sites.length < 2)
    return here.some((p) => !p.levelId) ? null : here.map((p) => ({ siteId: '', levelId: p.levelId }));
  return here.flatMap((p) => (p.siteId ? [p] : sites.map((s) => ({ siteId: s.id, levelId: p.levelId }))));
}

/** The places after a click on a level at a site; without a level it is the box of the whole site. */
export function toggled(places: readonly SchoolPlace[], siteId: string, levelId: string): SchoolPlace[] {
  const others = places.filter((p) => p.siteId !== siteId);
  const here = places.filter((p) => p.siteId === siteId);
  const had = here.some((p) => p.levelId === levelId);
  if (!levelId) return had ? others : [...others, { siteId, levelId: '' }];
  const levels = here.filter((p) => p.levelId && p.levelId !== levelId);
  return [...others, ...levels, ...(had ? [] : [{ siteId, levelId }])];
}

/**
 * *Wo* (board DateForm; REQ-CUST-COMM-020): the whole school, or for each site all its levels or some of them. `places` is null for the whole school and a
 * list, empty while nothing is ticked, for the rest. A school with one site chooses levels alone.
 */
@Component({
  selector: 'sk-place-picker',
  template: `
    <fieldset class="sk-dt-set">
      <legend class="sk-label">{{ legend() }}</legend>
      <label class="sk-check"
        ><input
          type="checkbox"
          [checked]="places() === null"
          (change)="picked.emit(places() === null ? [] : null)"
          data-e2e="places.all"
        />{{ all() }}</label
      >
      @if (places(); as list) {
        @for (s of groups(); track s.id) {
          <div class="sk-dt-site" role="group" [attr.aria-label]="s.name || legend()" data-e2e="places.site">
            @if (s.id) {
              <label class="sk-check sk-strong"
                ><input
                  type="checkbox"
                  [checked]="has(s.id, '')"
                  (change)="picked.emit(toggled(list, s.id, ''))"
                  data-e2e="places.wholeSite"
                />{{ i18n.t('dates.where.site', { site: s.name }) }}</label
              >
            }
            @if (!has(s.id, '')) {
              <div class="sk-dt-levels">
                @for (l of levels(); track l.id) {
                  <label class="sk-check"
                    ><input
                      type="checkbox"
                      [checked]="has(s.id, l.id)"
                      (change)="picked.emit(toggled(list, s.id, l.id))"
                      data-e2e="places.level"
                    />{{ l.name }}</label
                  >
                }
              </div>
            }
          </div>
        }
      }
      @if (wrong()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="places.wrong">{{ i18n.t('dates.error.places') }}</p>
      }
    </fieldset>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlacePicker {
  protected readonly i18n = inject(I18n);
  protected readonly toggled = toggled;
  readonly legend = input.required<string>();
  /** The words of the box for everywhere. */
  readonly all = input.required<string>();
  readonly sites = input.required<readonly NamedPlace[]>();
  readonly levels = input.required<readonly NamedPlace[]>();
  readonly places = input.required<readonly SchoolPlace[] | null>();
  readonly wrong = input(false);
  readonly picked = output<SchoolPlace[] | null>();

  protected readonly groups = computed(() => (this.sites().length > 1 ? this.sites() : [{ id: '', name: '' }]));

  protected has(siteId: string, levelId: string): boolean {
    return this.places()?.some((p) => p.siteId === siteId && p.levelId === levelId) ?? false;
  }
}
