import { firstValueFrom, takeWhile, toArray } from 'rxjs';
import { EventServiceDefinition } from '../../../frontend/src/gen/schulkern/events/v1/events';
import {
  MealMenu,
  MealPeriod,
  MealServiceDefinition,
  SubscribeMealsRequest,
} from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { reportAll, withdrawOne } from '../../fixtures/absences';
import { withRpc } from '../../fixtures/catalog';
import { linkChildren } from '../../fixtures/guardians';
import { signIn, useSession } from '../../fixtures/login';
import { day, key } from '../../fixtures/meals';
import { losesNetwork } from '../../fixtures/offline';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-03.E4: the kitchen without a network while thirty absences come in (slice 6C.2; REQ-TECH-SYS-011, REQ-TECH-RPC-005; board Kitchen): it needs the
// features absences and meals.

const CHILDREN = 30;
const TODAY = day(2027, 1, 12);

test.describe('UJ-03 the kitchen is offline', () => {
  test('thirty absences reach it in order when it is back, each once @UJ-03.E4', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    // One mother of thirty children who all eat today: so thirty reports need one sign-in.
    const karin = await newPage();
    await useSession(karin, 'karin');
    const names = seed.roster.students.slice(0, CHILDREN).map((s) => s.name);
    const students = await linkChildren(karin, server, seed.people.mirjam, names);
    await withRpc(karin, server, async ({ transport }) => {
      const subscribe = MealServiceDefinition.methods.subscribeMeals;
      for (const studentId of students.values()) {
        const plan = {
          weekdays: [2],
          menu: MealMenu.MEAL_MENU_VEGETARIAN,
          period: MealPeriod.MEAL_PERIOD_YEAR,
          firstDay: TODAY,
        };
        const request = SubscribeMealsRequest.fromPartial({ idempotencyKey: key(), studentId, plan });
        await firstValueFrom(transport.request(MealServiceDefinition, subscribe, request));
      }
    });
    await server.clock.set('2027-01-12T07:30:00+01:00');
    await server.quiesce();
    await signIn(page, server, mail, seed.people.mirjam.email);
    const elena = await newPage();
    const network = await losesNetwork(elena);
    await useSession(elena, 'elena');
    const count = elena.getByTestId('kitchen.total-2');
    await expect(count).toHaveText(String(CHILDREN));

    // Where the kitchen's stream stands before it loses the network.
    const rpc = await rawRpc(elena.request, server.url);
    const from = (lastSeenPubSeq: bigint) =>
      rpc.transport.request(EventServiceDefinition, EventServiceDefinition.methods.subscribe, { lastSeenPubSeq });
    const { head } = await firstValueFrom(from(0n));
    await network.lose();
    await expect(elena.getByTestId('shell.connection.lost')).toBeVisible();
    const live = elena.getByTestId('kitchen.live');
    await expect(live).toHaveCount(0);
    await reportAll(page, server, [...students.values()], TODAY);
    await server.clock.advance('30s');
    await server.quiesce();
    await expect(count).toHaveText(String(CHILDREN));

    // Back online the list follows without a reload.
    await network.find();
    await expect(count).toHaveText('0');
    await expect(elena.getByTestId('kitchen.nobody')).toBeVisible();
    await expect(live).toBeVisible();
    await shot('UJ-03.E4', 'Kitchen', elena);

    // The stream that resumes where it stood gets the events of each report, in the order in which they were saved, and none twice.
    const last = (await firstValueFrom(from(0n))).head;
    let seen = head;
    const batches = await firstValueFrom(
      from(head).pipe(
        takeWhile((b) => (seen = b.head) < last, true),
        toArray(),
      ),
    );
    expect(seen).toBe(last);
    const events = batches.flatMap((b) => b.events);
    // Each of them is one for the kitchen list and one for the lunch list, which the kitchen reads too.
    const each = ['schulkern.meals.v1.KitchenChanged', 'schulkern.meals.v1.LunchListChanged'];
    expect(events.map((e) => e.type)).toEqual(Array(CHILDREN).fill(each).flat());
    const order = events.map((e) => e.publishedSeq);
    expect(order).toEqual([...new Set(order)].sort((a, b) => Number(a - b)));
    expect(batches.some((b) => b.snapshotRequired)).toBe(false);
    rpc.close();

    // The network goes between a change and the list it asks for: the old count never calls itself live, and the new one comes with the network.
    const gone = network.loseAfter('schulkern.meals.v1.KitchenChanged');
    await withdrawOne(page, server);
    await gone;
    await expect(elena.getByTestId('shell.connection.lost')).toBeVisible();
    await expect(count).toHaveText('0');
    await expect(live).toHaveCount(0);
    await network.find();
    await expect(count).toHaveText('1');
    await expect(live).toBeVisible();
  });
});
