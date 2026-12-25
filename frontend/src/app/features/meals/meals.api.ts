import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  GetFamilyMealsResponse,
  GetKitchenDayResponse,
  GetStudentMealsResponse,
  ListMealSubscriptionsResponse,
  MealMenu,
  MealPlan,
  MealSettings,
  MealStudent,
  MealServiceDefinition,
  QuoteMealsResponse,
  SaveMealSettingsResponse,
  StudentMeals,
} from '../../../gen/schulkern/meals/v1/meals';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';
import { RetryKeys } from './retry-keys';

/** The live events of the lunch: a child's lunch changed (her guardians, finance, the office), the count or the day changed, or what the list
 * shows of a child, her tags too (the kitchen), the menu with its allergens, the lunch settings were saved, and the school's, whose sites the lunch names (everyone). */
const EVENTS = [
  'schulkern.meals.v1.StudentMealsChanged',
  'schulkern.meals.v1.KitchenChanged',
  'schulkern.core.v1.KitchenListChanged',
  'schulkern.meals.v1.MenuChanged',
  'schulkern.meals.v1.MealSettingsChanged',
  SETTINGS_CHANGED,
];

/**
 * The school lunch (MealService, slice 3A.1; boards MealSubscription and Kitchen). `changes` moves with every live change and every
 * reload the stream asks for, so an open page reads again.
 */
@Injectable()
export class MealsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MealServiceDefinition;
  private readonly keys = new RetryKeys();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  family(): Promise<GetFamilyMealsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getFamilyMeals, {}));
  }

  subscriptions(): Promise<ListMealSubscriptionsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listMealSubscriptions, {}));
  }

  student(studentId: string): Promise<GetStudentMealsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getStudentMeals, { studentId }));
  }

  /** What a plan costs; with the subscription it would change, whose reduction stays. */
  quote(studentId: string, plan: MealPlan, subscriptionId: string): Promise<QuoteMealsResponse> {
    const request = { studentId, plan, subscriptionId };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.quoteMeals, request));
  }

  subscribe(studentId: string, plan: MealPlan, message: string): Promise<StudentMeals> {
    const content = { studentId, plan, message };
    return this.command('subscribeMeals', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.subscribeMeals, { idempotencyKey, ...content }),
    );
  }

  change(studentId: string, subscriptionId: string, plan: MealPlan, message: string): Promise<StudentMeals> {
    const content = { studentId, subscriptionId, plan, message };
    return this.command('changeMeals', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.changeMeals, { idempotencyKey, ...content }),
    );
  }

  /** A single meal on a day without one, or signing in again for a cancelled day. */
  add(studentId: string, day: LocalDate, menu: MealMenu): Promise<StudentMeals> {
    const content = { studentId, day, menu };
    return this.command('addMeal', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.addMeal, { idempotencyKey, ...content }),
    );
  }

  async settings(): Promise<MealSettings> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getMealSettings, {})))
      .settings!;
  }

  /** *Stimmt so*: the weekdays an import chose are right. */
  confirmWeekdays(studentId: string, subscriptionId: string): Promise<StudentMeals> {
    const content = { studentId, subscriptionId };
    return this.command('confirmWeekdays', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.confirmWeekdays, { idempotencyKey, ...content }),
    );
  }

  /** Saves the settings; prices and weekdays hold from the day on, without one from the next open day, and the billing from the month on. */
  saveSettings(
    settings: MealSettings,
    validFrom: LocalDate | undefined,
    billingFrom: LocalDate | undefined,
  ): Promise<SaveMealSettingsResponse> {
    return this.keys.send('saveMealSettings', { settings, validFrom, billingFrom }, (idempotencyKey) =>
      firstValueFrom(
        this.transport.request(this.service, this.service.methods.saveMealSettings, {
          idempotencyKey,
          settings,
          validFrom,
          billingFrom,
        }),
      ),
    );
  }

  end(studentId: string, lastDay: LocalDate, message: string): Promise<StudentMeals> {
    const content = { studentId, lastDay, message };
    return this.command('endMeals', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.endMeals, {
        idempotencyKey,
        withdrawSubscriptionId: '',
        resumeSubscriptionId: '',
        ...content,
      }),
    );
  }

  /** *Anmeldung zurücknehmen*: a planned subscription is gone, and the one before it goes on. */
  withdraw(studentId: string, withdrawSubscriptionId: string): Promise<StudentMeals> {
    const content = { studentId, withdrawSubscriptionId, resumeSubscriptionId: '', lastDay: undefined };
    return this.command('withdrawMeals', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.endMeals, { idempotencyKey, message: '', ...content }),
    );
  }

  /** *Ende aufheben*: staff take back the end of a subscription. */
  goOn(studentId: string, resumeSubscriptionId: string): Promise<StudentMeals> {
    const content = { studentId, resumeSubscriptionId, withdrawSubscriptionId: '', lastDay: undefined };
    return this.command('goOnMeals', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.endMeals, { idempotencyKey, message: '', ...content }),
    );
  }

  /** The students of the school, for *Kind anmelden*. */
  async students(): Promise<MealStudent[]> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.listMealStudents, {})))
      .students;
  }

  cancel(studentId: string, day: LocalDate): Promise<StudentMeals> {
    const content = { studentId, day };
    return this.command('cancelMeal', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.cancelMeal, { idempotencyKey, ...content }),
    );
  }

  waive(studentId: string, day: LocalDate, reason: string, message: string): Promise<StudentMeals> {
    const content = { studentId, day, reason, message };
    return this.command('waiveMeal', content, (idempotencyKey) =>
      this.transport.request(this.service, this.service.methods.waiveMeal, { idempotencyKey, ...content }),
    );
  }

  /** A command on one child's lunch, which answers with her lunch as it is now. */
  private async command(
    name: string,
    content: object,
    call: (idempotencyKey: string) => Observable<{ student?: StudentMeals | undefined }>,
  ): Promise<StudentMeals> {
    return (await this.keys.send(name, content, (key) => firstValueFrom(call(key)))).student!;
  }

  kitchen(day: LocalDate | undefined, siteId: string): Promise<GetKitchenDayResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getKitchenDay, { day, siteId }));
  }
}
