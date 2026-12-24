import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Allergen } from '../../../gen/schulkern/meals/v1/meals';
import { MenuDish, MenuWeek } from '../../../gen/schulkern/meals/v1/menu';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { SaveNote } from '../../core/settings/save-note';
import { Unsaved } from '../../core/unsaved';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { addDays, dayText, menuName, shortNames, weekdayOf } from './labels';
import { MealsTabs, inDaily } from './meals-tabs';
import {
  ALLERGENS,
  allergenName,
  allergensText,
  dayTitle,
  dishOf,
  grid,
  toggleAllergen,
  toggleNone,
  weekTitle,
  withDish,
} from './menu-plan';
import { MenuApi } from './menu.api';

/**
 * *Menüplan* (board MenuPlan; slice 3A.4, UJ-03.S5): the kitchen enters a dish per menu line and day with its allergens, saves a draft
 * and publishes the week; everyone else reads a published week, live. On the phone the kitchen edits one day at a time.
 */
@Component({
  selector: 'sk-menu-page',
  imports: [Button, Chip, DailyTabs, Icon, MealsTabs, SaveNote],
  templateUrl: './menu.page.html',
  host: { class: 'sk-page', '(window:beforeunload)': 'unload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MenuPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MenuApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly groups = ALLERGENS;
  protected readonly daily = inDaily(this.session);
  protected readonly edits = computed(() => this.session.view() === Role.ROLE_KITCHEN_STAFF);

  protected readonly week = signal<MenuWeek | undefined>(undefined);
  /** The dishes as typed; undefined while nothing was changed. */
  private readonly typed = signal<MenuDish[] | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly stale = signal(false);
  protected readonly error = signal('');
  protected readonly note = signal('');
  /** The day and menu line whose allergens are being chosen ("17.11.2026-2"); empty for none. */
  protected readonly picking = signal('');
  /** The day the phone shows ("17.11.2026"). */
  protected readonly tab = signal('');
  private readonly day = signal<LocalDate | undefined>(undefined);
  private asked = 0;
  private readonly unsaved = inject(Unsaved);
  /** Where the kitchen was going when unsaved dishes held her back; undefined while nothing is asked. */
  protected readonly leaving = signal<(() => void) | undefined>(undefined);

  protected readonly title = computed(() => weekTitle(this.week()?.monday));
  protected readonly days = computed(() => {
    const week = this.week();
    return week ? grid({ ...week, dishes: this.typed() ?? week.dishes }) : [];
  });
  protected readonly shown = computed(() => this.days().find((d) => d.id === this.tab()) ?? this.days()[0]);

  constructor() {
    inject(DestroyRef).onDestroy(this.unsaved.watch(() => this.mayLeave()));
    effect(() => {
      this.api.changes();
      const day = this.day();
      untracked(() => void this.load(day));
    });
  }

  /** Reads the week; what was typed stays, and saving it over a newer version says so. */
  private async load(day: LocalDate | undefined): Promise<void> {
    if (this.typed()) return;
    const n = ++this.asked;
    try {
      const week = await this.api.week(day);
      if (n !== this.asked || this.typed()) return;
      // Read before a save that has answered since: the page holds the newer state.
      const shown = this.week();
      if (shown && sameWeek(shown, week) && week.version < shown.version) return;
      this.week.set(week);
      this.failed.set(false);
    } catch {
      if (n === this.asked) this.failed.set(true);
    }
  }

  protected move(days: number): void {
    const monday = this.week()?.monday;
    if (!monday) return;
    this.leave(() => this.day.set(addDays(monday, days)));
  }

  /** Goes on at once, or asks first when dishes were typed and not saved. */
  private leave(go: () => void): void {
    if (this.typed()) this.leaving.set(go);
    else {
      this.discard();
      go();
    }
  }

  /** The guard of the route: another page waits for the answer too. */
  mayLeave(): boolean | Promise<boolean> {
    if (!this.typed() || this.unsaved.released) return true;
    return new Promise((resolve) => {
      this.answer = resolve;
      this.leaving.set(() => undefined);
    });
  }

  private answer?: (go: boolean) => void;

  /** *Weiter bearbeiten*. */
  protected stay(): void {
    this.leaving.set(undefined);
    this.answer?.(false);
    this.answer = undefined;
  }

  /** *Verwerfen*: what was typed is gone, and the way goes on. */
  protected drop(): void {
    const go = this.leaving();
    this.leaving.set(undefined);
    this.discard();
    go?.();
    this.answer?.(true);
    this.answer = undefined;
  }

  /** Closing or reloading the tab: the browser asks. */
  protected unload(event: BeforeUnloadEvent): void {
    if (this.typed() && !this.unsaved.released) event.preventDefault();
  }

  private discard(): void {
    this.typed.set(undefined);
    this.picking.set('');
    this.tab.set('');
    this.note.set('');
    this.error.set('');
    this.stale.set(false);
  }

  /** *Neuen Stand laden*: what someone else saved replaces what was typed. */
  protected async reload(): Promise<void> {
    this.discard();
    await this.load(this.week()?.monday);
  }

  private change(dish: MenuDish): void {
    this.note.set('');
    this.error.set('');
    this.typed.set(withDish(this.typed() ?? this.week()?.dishes ?? [], dish));
  }

  /** The dish as it stands now: two quick inputs both count, also before the first one is drawn. */
  private now(dish: MenuDish): MenuDish {
    return dishOf(this.typed() ?? this.week()?.dishes ?? [], dish.day!, dish.menu);
  }

  protected write(dish: MenuDish, text: string): void {
    this.change({ ...this.now(dish), dish: text });
  }

  protected flip(dish: MenuDish, a: Allergen): void {
    this.change(toggleAllergen(this.now(dish), a));
  }

  protected flipNone(dish: MenuDish): void {
    this.change(toggleNone(this.now(dish)));
  }

  protected async save(publish: boolean): Promise<void> {
    const week = this.week();
    if (!week || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.note.set('');
    try {
      const sent = this.typed();
      const saved = await this.api.saveWeek(week.monday!, sent ?? week.dishes, publish, week.version);
      // She went on to another week meanwhile: that one stays.
      if (!sameWeek(this.week(), saved)) return;
      this.week.set(saved);
      // What was typed while the save ran stays and is saved next, on the version that is stored now.
      if (this.typed() !== sent) return;
      this.typed.set(undefined);
      this.picking.set('');
      this.note.set(this.i18n.t(publish ? 'meals.menuplan.publishedNote' : 'meals.set.saved'));
    } catch (error) {
      if (!sameWeek(this.week(), week)) return;
      this.stale.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED);
      this.error.set(this.i18n.t(this.stale() ? 'meals.set.error.stale' : 'meals.error.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected menuLabel(dish: MenuDish): string {
    return menuName(this.i18n, dish.menu);
  }

  /** "Di 17.11.2026": the name of a tab begins with what it shows. */
  protected dayName(day: LocalDate): string {
    return dayText(this.i18n, day);
  }

  protected dayLabel(day: LocalDate): string {
    return dayTitle(this.i18n, day);
  }

  protected dayShort(day: LocalDate): string {
    return shortNames(this.i18n, [weekdayOf(day)]);
  }

  protected group(a: Allergen): string {
    return allergenName(this.i18n, a);
  }

  protected contents(dish: MenuDish): string {
    return allergensText(this.i18n, dish);
  }
}

function sameWeek(a: MenuWeek | undefined, b: MenuWeek): boolean {
  return numericDate(a?.monday) === numericDate(b.monday);
}
