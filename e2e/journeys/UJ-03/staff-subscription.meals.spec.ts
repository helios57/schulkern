import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MealWeekdaysBy } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { StaffMealServiceDefinition } from '../../../frontend/src/gen/schulkern/meals/v1/staff';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { awayFor, dayWithout, ownId } from '../../fixtures/lunch-staff';
import { SITES, day, expectGuests, key, lunchSites, mealCall } from '../../fixtures/meals';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.S90 (slice 7B.6; REQ-CUST-OPS-014, REQ-CUST-GOV-055): the lunch of the staff by weekday, and nobody cooks for whoever is away. Boards StaffMeals and
// Kitchen.

const LUKAS = seed.people.lukas.name;

test('Lukas eats every Tuesday and Thursday, swaps one of them himself, and nobody cooks for him while he is away @UJ-03.S90 @phone', async ({
  page: lukas,
  server,
  newPage,
  shot,
}) => {
  await server.clock.set('2027-01-11T10:00:00+01:00');
  const [karin, andrea, elena] = [await newPage(), await newPage(), await newPage()];
  await useSession(karin, 'karin');
  const sites = await lunchSites(karin, server);
  const { settings } = await mealCall(karin, server, 'getMealSettings', {});
  await mealCall(karin, server, 'saveMealSettings', {
    idempotencyKey: key(),
    settings: {
      ...settings,
      weekdaysBy: MealWeekdaysBy.MEAL_WEEKDAYS_BY_OFFICE,
      sites: settings!.sites.map((s) => ({ ...s, weekdays: [1, 2, 4, 5] })),
    },
  });
  await useSession(lukas, 'lukas');
  await lukas.getByTestId('shell.nav.meals').click();
  await expect(lukas.getByTestId('staff.form')).toBeVisible();
  await expect(lukas.getByTestId('staff.weekly')).toHaveCount(0);

  await useSession(andrea, 'andrea');
  await andrea.goto('/meals/staff');
  await expect(andrea.getByTestId('staff.people')).toContainText('Noch niemand ist angemeldet.');
  await andrea.getByTestId('staff.people.add').selectOption({ label: LUKAS });
  const form = andrea.getByTestId('staff.people').getByTestId('staff.weekly');
  await form.getByTestId('staff.weekly.edit').click();
  await form.getByTestId('staff.weekly.day-2').check();
  await form.getByTestId('staff.weekly.day-4').check();
  await form.getByTestId('staff.weekly.menu-2').click();
  await form.getByTestId('staff.weekly.site').selectOption({ label: SITES.lernwil });
  await form.getByTestId('staff.weekly.first').fill('12.01.2027');
  await expect(form.getByTestId('staff.weekly.told')).toHaveText(`${LUKAS} wird informiert.`);
  await shot('UJ-03.S90', 'StaffMeals', andrea);
  await form.getByTestId('staff.weekly.save').click();
  await expect(andrea.getByTestId('staff.people.row')).toContainText([`${LUKAS}`]);
  await expect(andrea.getByTestId('staff.people.row')).toContainText('Di, Do · Lernwil · Vegetarisch');
  // January costs the flat rate of the staff for two weekdays.
  await expect(andrea.getByTestId('staff.people.amount')).toHaveText('CHF 37.50');

  // He is told, and his page has it live, with what the office enters and what he does himself.
  const his = lukas.getByTestId('staff.weekly');
  await expect(his.getByTestId('staff.weekly.line')).toHaveText(
    'Dienstag, Donnerstag · Lernwil · Vegetarisch · ab 12.01.2027',
  );
  await expect(his).toContainText('Die Wochentage trägt das Sekretariat ein.');
  await expect(his.getByTestId('staff.weekly.edit')).toHaveCount(0);
  await expect(lukas.locator('main')).toContainText(
    'Abmelden geht bis 08:00 am selben Tag, damit die Küche richtig zählt.',
  );
  const days = his.getByTestId('staff.weekly.meal');
  await days.filter({ hasText: 'Do 14.01.2027' }).getByTestId('staff.weekly.toggle').click();
  await expect(days.filter({ hasText: 'Do 14.01.2027' })).toContainText('Abgemeldet');
  await lukas.getByTestId('staff.date').fill('15.01.2027');
  await lukas.getByTestId('staff.site').selectOption({ label: SITES.lernwil });
  await lukas.getByTestId('staff.own.menu-2').click();
  await lukas.getByTestId('staff.book').click();
  await expect(lukas.getByTestId('staff.meal')).toContainText(['Fr 15.01.2027 · Lernwil · Vegetarisch']);
  await shot('UJ-03.S90', 'StaffMeals', lukas);
  await expect(andrea.getByTestId('staff.people.amount')).toHaveText('CHF 37.50');

  // Whoever enters the weekdays by hand is refused: they are the office's.
  const rpc = await rawRpc(lukas.request, server.url);
  const { saveStaffSubscription } = StaffMealServiceDefinition.methods;
  const request = saveStaffSubscription.requestType.fromPartial({
    idempotencyKey: key(),
    weekdays: [1],
    menu: 1,
    siteId: sites[SITES.lernwil]!,
    firstDay: day(2027, 1, 18),
  });
  expect(
    await codeOf(firstValueFrom(rpc.transport.request(StaffMealServiceDefinition, saveStaffSubscription, request))),
  ).toBe(GrpcStatus.FAILED_PRECONDITION);
  rpc.close();

  // Away the week after: the kitchen counts him on Tuesday and Friday, not on Thursday, and in that week on no day.
  await awayFor(andrea, server, await ownId(lukas), day(2027, 1, 18), day(2027, 1, 22));
  // The office signs him in and off for a single day on the page, and he is told; also somebody of the staff plan without a login.
  await form.getByTestId('staff.weekly.single.date').fill('29.01.2027');
  await form.getByTestId('staff.weekly.single.site').selectOption({ label: SITES.lernwil });
  await form.getByTestId('staff.weekly.single.menu-2').click();
  await form.getByTestId('staff.weekly.single.on').click();
  const singles = form.getByTestId('staff.weekly.single');
  await expect(singles).toContainText([/Fr 15\.01\.2027/, /Fr 29\.01\.2027 · Lernwil · Vegetarisch/]);
  await expect(lukas.getByTestId('staff.meal')).toContainText([/Fr 15\.01\.2027/, /Fr 29\.01\.2027/]);
  await shot('UJ-03.S90', 'StaffMeals', andrea);
  await singles.filter({ hasText: '29.01.2027' }).getByTestId('staff.weekly.single.off').click();
  await expect(singles).toHaveCount(1);
  await expect(lukas.getByTestId('staff.meal')).toHaveCount(1);
  // The office takes a day out of his weekdays, too: he is told of it below.
  await dayWithout(andrea, server, await ownId(lukas), day(2027, 1, 28));
  await expect(days.filter({ hasText: 'Di 19.01.2027' })).toContainText('Abwesend');
  await expect(days.filter({ hasText: 'Di 19.01.2027' }).getByTestId('staff.weekly.toggle')).toHaveCount(0);
  await useSession(elena, 'elena');
  const eats = async (d: number) =>
    (await mealCall(elena, server, 'getKitchenDay', { day: day(2027, 1, d) })).guests.length;
  expect(await Promise.all([12, 14, 15, 19, 21, 26].map(eats))).toEqual([1, 0, 1, 0, 0, 1]);
  await server.clock.set('2027-01-12T07:00:00+01:00');
  await server.quiesce();
  await elena.goto('/kitchen');
  await expectGuests(elena, [LUKAS]);
  await shot('UJ-03.S90', 'Kitchen', elena);
  await lukas.goto('/notifications');
  await expect(lukas.getByTestId('notifications.entry.what').first()).toHaveText(
    'Das Sekretariat hat dein Mittagessen am Do 28.01.2027 abgemeldet.',
  );
  await expect(lukas.locator('main')).toContainText(
    'Das Sekretariat hat dich für das Mittagessen am Fr 29.01.2027 angemeldet.',
  );
  await expect(lukas.locator('main')).toContainText(
    'Du bist ab Di 12.01.2027 jede Woche für das Mittagessen angemeldet: Dienstag, Donnerstag.',
  );
});
