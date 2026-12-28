import { firstValueFrom } from 'rxjs';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { expect, test } from '../../fixtures';
import { absences } from '../../fixtures/absences';
import { OUT, rides, routeNord, stopsOf } from '../../fixtures/bus';
import { withRpc } from '../../fixtures/catalog';
import { signInByLink, useSession } from '../../fixtures/login';
import { LEO, at, childId, day, expectGuests, key, mealCall, mealDay, subscribeLeo } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-03.S2 and E6: the lunch of an absent child (slice 6C.1; REQ-CUST-OPS-002, -003, -004; boards AbsenceReport, MealSubscription, Kitchen): it needs
// the features absences and meals; S2 needs the bus as well, for what the family still has to do herself.

const REASON = 'Fieber in der Nacht';
const SANDRA = 'sandra@example.ch';

test.describe('UJ-03 the lunch follows an absence', () => {
  test('after the cutoff the kitchen loses Leo live, the meal stays billed, and finance waives it @UJ-03.S2 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await at(server, '2026-11-02T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    const stop = stopsOf(await routeNord(karin, server, 16))[1]!;
    await rides(karin, server, LEO.name, [{ weekday: 4, direction: OUT, stopId: stop.id }], {
      year: 2026,
      month: 11,
      day: 2,
    });
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await subscribeLeo(page, server);
    await at(server, '2026-11-12T08:30');
    const elena = await newPage();
    await useSession(elena, 'elena');
    await expect(elena.getByTestId('kitchen.total-2')).toHaveText('1');
    await expectGuests(elena, [LEO.name]);

    // The absence and the lunch stand side by side in *Alltag*.
    await signInByLink(page, server, mail, seed.people.mirjam.email);
    await page.goto('/');
    await expect(page.getByTestId('shell.nav.meals')).toHaveCount(0);
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/absences');
    const form = page.getByTestId('absences.form');
    await form.getByTestId('absences.child').filter({ hasText: LEO.firstName }).click();
    await form.getByTestId('absences.span.am').click();
    const lunch = form.getByTestId('absences.effect').filter({ hasText: 'Mittagstisch' });
    await expect(lunch).toContainText('Bleibt angemeldet, weil nur ein Teil des Tages fehlt: Do 12.11.2026.');
    await expect(lunch.getByTestId('absences.effect.warning')).toHaveCount(0);
    await form.getByTestId('absences.span.day').click();
    await expect(lunch).toContainText('Abgemeldet: Do 12.11.2026.');
    await expect(lunch.getByTestId('absences.effect.warning')).toHaveText(
      'Der Annahmeschluss des Mittagstischs (08:00) ist vorbei.',
    );
    // The lunch follows by itself; the bus is what she still has to tell, in a part of its own.
    await expect(form.getByTestId('absences.effects').getByTestId('absences.effect')).toHaveCount(1);
    const tells = form.getByTestId('absences.tells');
    await expect(tells.getByRole('heading')).toHaveText('Das musst du noch tun');
    await expect(tells.getByTestId('absences.effect')).toHaveCount(1);
    await expect(tells.getByTestId('absences.effect')).toContainText('Schulbus');
    await form.getByTestId('absences.note').fill('38.8 °C Fieber');
    await shot('UJ-03.S2', 'AbsenceReport');
    await form.getByTestId('absences.send').click();
    await expect(page.getByTestId('absences.saved')).toHaveText('Leo ist abgemeldet: Do, 12.11.2026.');
    // What she still has to do stays after it and is read as a whole: no line leaves the banner.
    const todo = page.getByTestId('absences.todo');
    await expect(todo.getByRole('listitem')).toHaveCount(1);
    await expect(todo).toContainText('Schulbus');
    await expect(page.getByTestId('absences.todo.title')).toHaveText('Das musst du noch tun');
    // Below it what followed by itself: the lunch is gone and its deadline was missed, so it may be charged.
    const followed = page.getByTestId('absences.followed');
    await expect(followed.getByRole('heading')).toHaveText('Das folgt von selbst');
    await expect(followed.getByTestId('absences.effect')).toHaveCount(1);
    await expect(followed).toContainText('Abgemeldet: Do 12.11.2026.');
    await expect(followed.getByTestId('absences.effect.warning')).toHaveText(
      'Der Annahmeschluss des Mittagstischs (08:00) ist vorbei.',
    );
    await expect(followed).not.toContainText('Schulbus');
    expect(
      await todo.evaluate((banner) => {
        const line = document.createRange();
        line.selectNodeContents(banner.querySelector('li')!);
        return line.getBoundingClientRect().right <= banner.getBoundingClientRect().right;
      }),
      'the hint about the bus ends inside its banner',
    ).toBe(true);
    await shot('UJ-03.S2', 'AbsenceReport');

    // The kitchen follows live, and reads no reason.
    await expect(elena.getByTestId('kitchen.total-2')).toHaveText('0');
    await expect(elena.getByTestId('kitchen.nobody')).toBeVisible();
    await expect(elena.getByTestId('shell.main')).not.toContainText(/Leo|Fieber|Krankheit/);
    await shot('UJ-03.S2', 'Kitchen', elena);

    // The meal stays billed until Thomas waives it; then it stands in Mirjam's preview as not billed.
    await page.getByTestId('daily.tab-meals').click();
    await expect(page).toHaveURL('/meals');
    const thursday = mealDay(page, '12.11.2026');
    await expect(thursday).toContainText('Nach 08:00 abgemeldet');
    await expect(thursday.getByTestId('meals.day.signIn')).toHaveCount(0);
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 133.00');
    const thomas = await newPage();
    await useSession(thomas, 'thomas');
    await thomas.goto('/meals');
    await thomas.getByTestId('meals.list.row').filter({ hasText: LEO.name }).click();
    const waived = mealDay(thomas, '12.11.2026');
    await waived.getByTestId('meals.day.waive').click();
    await thomas.getByTestId('meals.waive.reason').fill(REASON);
    await thomas.getByTestId('meals.waive.save').click();
    await expect(thursday).toContainText('Kulanz: nicht verrechnet');
    await expect(page.getByTestId('meals.bill.total')).toHaveText('CHF 123.50');
    await shot('UJ-03.S2', 'MealSubscription');
    await karin.goto('/audit');
    const entry = karin.getByTestId('audit.row').first();
    await expect(entry.getByTestId('audit.change')).toHaveText('Mahlzeit vom 12.11.2026 nicht verrechnet (−CHF 9.50)');
    await expect(entry.getByTestId('audit.reason')).toContainText(REASON);
  });

  test('over a weekend and Whit Monday only the two school days lose their lunch @UJ-03.E6', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const reto = seed.roster.guardians.find((g) => g.name === 'Reto Wyss')!;
    const karin = await newPage();
    await useSession(karin, 'karin');
    const father = await newPage();
    await guardianAccepts(karin, father, server, mail, reto);
    await server.clock.set('2027-05-10T10:00:00+02:00');
    await server.quiesce();
    await signInByLink(page, server, mail, SANDRA);
    const studentId = await childId(page, server, 'Mael');
    await mealCall(page, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId,
      plan: {
        weekdays: [2, 5],
        menu: MealMenu.MEAL_MENU_VEGETARIAN,
        period: MealPeriod.MEAL_PERIOD_YEAR,
        firstDay: day(2027, 5, 11),
      },
    });
    await signInByLink(father, server, mail, reto.email);
    await father.goto('/absences');
    const form = father.getByTestId('absences.form');
    await form.getByTestId('absences.span.range').click();
    await form.getByTestId('absences.first').fill('14.05.2027');
    await form.getByTestId('absences.last').fill('18.05.2027');
    await expect(form.getByTestId('absences.counts')).toContainText(
      'Zählt für 2 Schultage: Fr, 14.05.2027 · Di, 18.05.2027.',
    );
    await expect(form.getByTestId('absences.effect').filter({ hasText: 'Mittagstisch' })).toContainText(
      'Abgemeldet: Fr 14.05.2027, Di 18.05.2027.',
    );
    await form.getByTestId('absences.note').fill('Magen-Darm');
    await shot('UJ-03.E6', 'AbsenceReport', father);
    await form.getByTestId('absences.send').click();
    await expect(father.getByTestId('absences.saved')).toHaveText(
      'Mael ist abgemeldet: Fr, 14.05.2027 bis Di, 18.05.2027.',
    );

    const cancelled = async () => {
      const { children } = await mealCall(page, server, 'getFamilyMeals', {});
      return children[0]!.days.filter((d) => d.cancelledAt).map((d) => `${d.day!.day}.${d.day!.month}.`);
    };
    expect(await cancelled()).toEqual(['14.5.', '18.5.']);
    await page.goto('/notifications');
    const notice = page.getByTestId('notifications.entry.what').first();
    await expect(notice).toHaveText('Mael ist abgemeldet: Fr 14.05.2027 bis Di 18.05.2027.');

    // He is well again on Tuesday: the lunch of that day is back.
    await withRpc(father, server, async ({ transport }) => {
      const m = absences.methods;
      const { absences: mine } = await firstValueFrom(transport.request(absences, m.getFamilyAbsences, {}));
      await firstValueFrom(
        transport.request(absences, m.changeAbsence, {
          idempotencyKey: key(),
          absenceId: mine[0]!.id,
          version: mine[0]!.version,
          backDay: day(2027, 5, 18),
          backAfternoon: false,
          categoryId: '',
          note: undefined,
          overrideReason: '',
        }),
      );
    });
    expect(await cancelled()).toEqual(['14.5.']);
  });
});
