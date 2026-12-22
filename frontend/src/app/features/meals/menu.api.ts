import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import {
  GetMyStaffMealsResponse,
  GetStaffMealOverviewResponse,
  MenuDish,
  MenuServiceDefinition,
  MenuWeek,
  StaffMeal,
  StaffMealServiceDefinition,
} from '../../../gen/schulkern/meals/v1/menu';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';
import { RetryKeys } from './retry-keys';

const EVENTS = [
  'schulkern.meals.v1.MenuChanged',
  'schulkern.meals.v1.StaffMealsChanged',
  'schulkern.meals.v1.MealSettingsChanged',
  SETTINGS_CHANGED,
];

/** What a staff member books on one day: her own menu, her guest's, or both. */
export interface StaffBooking {
  day: LocalDate;
  siteId: string;
  ownMenu: MealMenu;
  guestMenu: MealMenu;
  guest: string;
}

/**
 * The weekly menu and the meals of the staff (MenuService and StaffMealService, slice 3A.4; boards MenuPlan and StaffMeals). `changes`
 * moves with every live change and every reload the stream asks for.
 */
@Injectable()
export class MenuApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly menu = MenuServiceDefinition;
  private readonly staff = StaffMealServiceDefinition;
  private readonly keys = new RetryKeys();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  async week(day: LocalDate | undefined): Promise<MenuWeek> {
    return (await firstValueFrom(this.transport.request(this.menu, this.menu.methods.getMenuWeek, { day }))).week!;
  }

  async saveWeek(monday: LocalDate, dishes: MenuDish[], publish: boolean, version: bigint): Promise<MenuWeek> {
    const content = { monday, dishes, publish, version };
    const answer = await this.keys.send('saveMenuWeek', content, (idempotencyKey) =>
      firstValueFrom(this.transport.request(this.menu, this.menu.methods.saveMenuWeek, { idempotencyKey, ...content })),
    );
    return answer.week!;
  }

  mine(): Promise<GetMyStaffMealsResponse> {
    return firstValueFrom(this.transport.request(this.staff, this.staff.methods.getMyStaffMeals, {}));
  }

  async book(booking: StaffBooking): Promise<StaffMeal[]> {
    const answer = await this.keys.send('bookStaffMeals', booking, (idempotencyKey) =>
      firstValueFrom(
        this.transport.request(this.staff, this.staff.methods.bookStaffMeals, { idempotencyKey, ...booking }),
      ),
    );
    return answer.meals;
  }

  async cancel(staffMealId: string): Promise<StaffMeal[]> {
    const answer = await this.keys.send('cancelStaffMeal', { staffMealId }, (idempotencyKey) =>
      firstValueFrom(
        this.transport.request(this.staff, this.staff.methods.cancelStaffMeal, { idempotencyKey, staffMealId }),
      ),
    );
    return answer.meals;
  }

  overview(month: LocalDate | undefined, siteId: string): Promise<GetStaffMealOverviewResponse> {
    return firstValueFrom(
      this.transport.request(this.staff, this.staff.methods.getStaffMealOverview, { month, siteId }),
    );
  }
}
