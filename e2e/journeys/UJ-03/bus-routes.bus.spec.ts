import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SaveBusRouteRequest, SetStudentRidesRequest } from '../../../frontend/src/gen/schulkern/bus/v1/routes';
import { expect, test } from '../../fixtures';
import { OUT, bus, rides, routeNord, saveNextYear, stopsOf } from '../../fixtures/bus';
import { withRpc } from '../../fixtures/catalog';
import { signIn, signInByLink, useSession, storedFactor } from '../../fixtures/login';
import { commitShown, dryRun, openImport } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';

// UJ-03, the master data of the school bus (slice 6C.0; REQ-CUST-OPS-006; boards BusRoutes, BusRiders, Notifications): the school admin
// keeps the lines, the office who rides when. The clock stands on Monday 2027-01-11, 08:00.

const beat = seed.people.beat;
const SANDRA = 'sandra@example.ch';

test.describe('UJ-03 the lines of the school bus and who rides', () => {
  test('the school admin enters a line with its stops, orders them and names the driver @UJ-03.S70 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await page.getByTestId('settings.bus').click();
    await expect(page).toHaveURL('/settings/bus');
    await expect(page.getByTestId('bus.routes.empty')).toBeVisible();
    await page.getByTestId('bus.route.add').click();

    // Nothing entered: every field says what is missing, and nothing is saved.
    const form = page.getByTestId('bus.route.form');
    await form.getByTestId('bus.route.save').click();
    await expect(form).toContainText('Bitte einen Namen angeben.');
    await expect(form.getByTestId('bus.stop')).toContainText('Bitte die Haltestelle benennen.');
    await expect(form.getByTestId('bus.route.failed')).toContainText('Weiter oben stimmt eine Eingabe noch nicht.');

    await form.getByTestId('bus.route.name').fill('Route Nord');
    await form.getByTestId('bus.route.seats').fill('16');
    await form.getByTestId('bus.route.driver').selectOption({ label: beat.name });
    await form.getByTestId('bus.route.arrives').fill('0750');
    await form.getByTestId('bus.route.home.day-3').uncheck();
    await form.getByTestId('bus.route.departs').fill('15:50');
    const stop = (n: number) => form.getByTestId('bus.stop').nth(n);
    const fill = async (n: number, name: string, out: string, home: string) => {
      await stop(n).getByTestId('bus.stop.name').fill(name);
      await stop(n).getByTestId('bus.stop.out').fill(out);
      await stop(n).getByTestId('bus.stop.home').fill(home);
    };
    await fill(0, 'Dorfplatz', '07:28', '15:58');
    await form.getByTestId('bus.stop.add').click();
    await fill(1, 'Hofmatt Abzweigung', '07:20', '16:10');
    await stop(1).getByTestId('bus.stop.up').click();
    await expect(stop(0).getByTestId('bus.stop.name')).toHaveValue('Hofmatt Abzweigung');
    await expect(form.getByTestId('bus.route.effect')).toContainText('werden informiert');
    await shot('UJ-03.S70', 'BusRoutes');
    await form.getByTestId('bus.route.save').click();

    await expect(page.getByTestId('bus.saved')).toHaveText('Die Linie ist gespeichert.');
    const route = page.getByTestId('bus.route');
    await expect(route.getByTestId('bus.route.facts')).toHaveText(
      `0 Kinder fahren mit · 16 Plätze · ${beat.name} fährt`,
    );
    await expect(route.getByTestId('bus.route.way')).toHaveText([
      'Hin Mo, Di, Mi, Do, Fr, an der Schule 07:50',
      'Zurück Mo, Di, Do, Fr, ab der Schule 15:50',
    ]);
    await expect(route.getByTestId('bus.route.stop')).toHaveText([
      /Hofmatt Abzweigung\s*07:20\s*16:10/,
      /Dorfplatz\s*07:28\s*15:58/,
    ]);
    await shot('UJ-03.S70', 'BusRoutes');

    // The driver is told; the audit trail names the change.
    const driver = await newPage();
    await signIn(driver, server, mail, beat.email);
    await driver.goto('/notifications');
    await expect(driver.getByTestId('notifications.entry.what').first()).toHaveText(
      'Du fährst jetzt die Linie Route Nord.',
    );

    // From February on the bus is at the Dorfplatz two minutes later: a timetable is prepared, and until then the old one holds.
    await route.getByTestId('bus.route.edit').click();
    await form.getByTestId('bus.route.from').fill('01.02.2027');
    await stop(1).getByTestId('bus.stop.out').fill('07:30');
    await shot('UJ-03.S70', 'BusRoutes');
    await form.getByTestId('bus.route.save').click();
    await expect(route.getByTestId('bus.timetable.when')).toHaveText(['Bis 31.01.2027:', 'Ab 01.02.2027:']);
    await expect(route.getByTestId('bus.route.stop')).toHaveText([
      /Hofmatt Abzweigung\s*07:20/,
      /Dorfplatz\s*07:28/,
      /Hofmatt Abzweigung\s*07:20/,
      /Dorfplatz\s*07:30/,
    ]);
    await expect(driver.getByTestId('notifications.entry.what').first()).toHaveText(
      'Deine Linie Route Nord ändert sich ab 01.02.2027.',
    );
    // Somebody who opens the line of today again reads what stays.
    await route.getByTestId('bus.route.edit').click();
    await expect(form.getByTestId('bus.route.later')).toContainText('Ab 01.02.2027 gilt schon ein anderer Fahrplan.');
    await form.getByTestId('bus.route.from').fill('01.02.2027');
    await expect(form.getByTestId('bus.route.replaced')).toHaveText(
      'Ab 01.02.2027 ist schon ein Fahrplan eingetragen. Er wird durch diesen ersetzt.',
    );
    await form.getByTestId('bus.route.remove').click();
    await expect(form.getByTestId('bus.route.sure')).toContainText('Soll diese Linie wirklich nicht mehr fahren?');
    await form.getByTestId('bus.route.cancel').click();
    await page.goto('/audit');
    await expect(page.getByTestId('shell.main')).toContainText('Linie des Schulbusses');
  });

  test('the office enters where Mael boards, and both households and the driver learn it @UJ-03.S71 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    let driverId = '';
    await withRpc(page, server, async (rpc) => {
      driverId = (await firstValueFrom(rpc.transport.request(bus, bus.methods.listBusRoutes, {}))).drivers[0]!.userId;
    });
    await routeNord(page, server, 16, driverId);

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.getByTestId('shell.nav.daily').click();
    await expect(andrea).toHaveURL('/bus');
    await expect(andrea.getByTestId('bus.riders.empty')).toContainText('Hier fährt noch niemand mit.');
    await andrea.getByTestId('bus.riders.search').fill('Mael');
    await expect(andrea.getByTestId('bus.rider.title')).toHaveText(['Mael Wyss']);
    await expect(andrea.getByTestId('bus.rider.none')).toBeVisible();
    await andrea.getByTestId('bus.rider.edit').click();

    const form = andrea.getByTestId('bus.rider.form');
    await expect(form.getByTestId('bus.rider.from')).toHaveValue('11.01.2027');
    await form.getByTestId('bus.rider.from').fill('18.01.2027');
    await expect(form).toContainText('Leer: bis Ende Schuljahr, 02.07.2027.');
    // Reto on Monday and Tuesday, Sandra from Wednesday to Friday; there is no bus home on Wednesday.
    const pick = (way: 'out' | 'home', day: number, label: string) =>
      form.getByTestId(`bus.rider.${way}-${day}`).selectOption({ label });
    await pick('out', 1, '07:35 Thun Bahnhof (Route Nord)');
    await pick('home', 1, '15:55 Thun Bahnhof (Route Nord)');
    await form.getByTestId('bus.rider.copy').click();
    for (const day of [1, 2]) {
      await pick('out', day, '07:20 Hofmatt Abzweigung (Route Nord)');
      await pick('home', day, '16:10 Hofmatt Abzweigung (Route Nord)');
    }
    await expect(form.getByTestId('bus.rider.home-3').locator('option')).toHaveText(['keine Fahrt']);
    await expect(form.getByTestId('bus.rider.effect')).toHaveText(
      'Die Eltern von Mael Wyss und die Person am Steuer werden informiert.',
    );
    await form.getByTestId('bus.rider.message').fill('Wie besprochen.');
    await shot('UJ-03.S71', 'BusRiders', andrea);
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toHaveText('Die Busfahrten von Mael Wyss sind gespeichert.');
    await andrea.getByTestId('bus.riders.search').fill('');
    await expect(andrea.getByTestId('bus.rider.title')).toHaveText(['Mael Wyss']);
    await expect(andrea.getByTestId('bus.rider.plan')).toHaveText(
      /Ab 18\.01\.2027:\s+Mo, Di hin 07:20 ab Hofmatt Abzweigung \(Route Nord\); Mi, Do, Fr hin 07:35 ab Thun Bahnhof \(Route Nord\); Mo, Di zurück 16:10 bis Hofmatt Abzweigung \(Route Nord\); Do, Fr zurück 15:55 bis Thun Bahnhof \(Route Nord\)/,
    );
    await shot('UJ-03.S71', 'BusRiders', andrea);

    // Sandra reads it in the portal; her email names neither Mael nor a stop.
    await server.quiesce();
    // The driver has one for the line and one for the rides.
    for (const [address, count] of [
      [SANDRA, 1],
      [beat.email, 2],
    ] as const) {
      const mails = await mail.to(address);
      expect(mails, `the emails to ${address}`).toHaveLength(count);
      for (const m of mails) {
        expect(m.text).toContain('Schulbus');
        expect(m.subject + m.text).not.toMatch(/Mael|Thun|Hofmatt|Route/);
      }
    }
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry.what').first()).toHaveText(
      /^So fährt Mael mit dem Schulbus: Ab 18\.01\.2027 bis Ende Schuljahr \(02\.07\.2027\): .*Thun Bahnhof.*Nachricht: «Wie besprochen\.»$/,
    );
    await shot('UJ-03.S71', 'Notifications', sandra);
    const driver = await newPage();
    await signIn(driver, server, mail, beat.email);
    await driver.goto('/notifications');
    await expect(driver.getByTestId('notifications.entry.what').first()).toHaveText(
      'Linie Route Nord: Die Fahrten von Mael Wyss ändern sich ab 18.01.2027.',
    );

    // One week in between: the form says what holds again after it, and the notices name both days.
    await andrea.getByTestId('bus.rider.edit').click();
    await form.getByTestId('bus.rider.from').fill('01.02.2027');
    await form.getByTestId('bus.rider.last').fill('05.02.2027');
    await form.getByTestId('bus.rider.clear').click();
    await pick('out', 1, '07:28 Dorfplatz (Route Nord)');
    await form.getByTestId('bus.rider.copy').click();
    await expect(form.getByTestId('bus.rider.later')).toContainText('Danach gilt wieder:');
    await expect(form.getByTestId('bus.rider.later.week')).toHaveText([
      /^Ab 06\.02\.2027: Mo, Di hin 07:20 ab Hofmatt/,
    ]);
    await shot('UJ-03.S71', 'BusRiders', andrea);
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toBeVisible();
    await expect(andrea.getByTestId('bus.rider.plan')).toHaveText([
      /18\.01\.2027 bis 31\.01\.2027:/,
      /01\.02\.2027 bis 05\.02\.2027:\s+Mo, Di, Mi, Do, Fr hin 07:28 ab Dorfplatz/,
      /Ab 06\.02\.2027:/,
    ]);
    await expect(sandra.getByTestId('notifications.entry.what').first()).toHaveText(
      /^So fährt Mael mit dem Schulbus: Vom 01\.02\.2027 bis 05\.02\.2027: .*Dorfplatz.*\. Ab 08\.02\.2027 bis Ende Schuljahr \(02\.07\.2027\): .*Hofmatt/,
    );
    await expect(driver.getByTestId('notifications.entry.what').first()).toHaveText(
      'Linie Route Nord: Die Fahrten von Mael Wyss ändern sich vom 01.02.2027 bis 05.02.2027.',
    );

    // The week of January opens as it was entered; saved unchanged, everything stays and nobody is told.
    const heard = await sandra.getByTestId('notifications.entry.what').count();
    await andrea.getByTestId('bus.rider.edit').click();
    await expect(form.getByTestId('bus.rider.from')).toHaveValue('18.01.2027');
    await expect(form.getByTestId('bus.rider.last')).toHaveValue('31.01.2027');
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toBeVisible();
    await expect(andrea.getByTestId('bus.rider.plan')).toHaveText([
      /18\.01\.2027 bis 31\.01\.2027:\s+Mo, Di hin 07:20 ab Hofmatt/,
      /01\.02\.2027 bis 05\.02\.2027:\s+Mo, Di, Mi, Do, Fr hin 07:28 ab Dorfplatz/,
      /Ab 06\.02\.2027:\s+Mo, Di hin 07:20 ab Hofmatt/,
    ]);

    // A coming week comes into the form by its first day or from the list of what is entered for later, and stays as it is, too.
    await andrea.getByTestId('bus.rider.edit').click();
    await form.getByTestId('bus.rider.from').fill('01.02.2027');
    await expect(form.getByTestId('bus.rider.last')).toHaveValue('05.02.2027');
    await expect(form.getByTestId('bus.rider.replaced')).toContainText(
      /An diesem Tag gilt bisher: .*01\.02\.2027 bis 05\.02\.2027.*Dorfplatz/,
    );
    const chosen = (day: number) => form.getByTestId(`bus.rider.out-${day}`).locator('option:checked');
    await expect(chosen(5)).toHaveText('07:28 Dorfplatz (Route Nord)');
    await shot('UJ-03.S71', 'BusRiders', andrea);
    // What she has changed goes only after a second click.
    await form.getByTestId('bus.rider.out-5').selectOption({ label: 'keine Fahrt' });
    await form.getByTestId('bus.rider.later.open').click();
    await expect(form.getByTestId('bus.rider.leaving')).toContainText(
      'Was du in dieser Woche geändert hast, ist noch nicht gespeichert.',
    );
    await form.getByTestId('bus.rider.leaving.stay').click();
    await expect(chosen(5)).toHaveText('keine Fahrt');
    await form.getByTestId('bus.rider.later.open').click();
    await form.getByTestId('bus.rider.leaving.open').click();
    await expect(form.getByTestId('bus.rider.from')).toHaveValue('06.02.2027');
    await expect(form.getByTestId('bus.rider.from')).toBeFocused();
    await expect(form.getByTestId('bus.rider.last')).toHaveValue('');
    await expect(chosen(1)).toHaveText('07:20 Hofmatt Abzweigung (Route Nord)');
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toBeVisible();
    await expect(andrea.getByTestId('bus.rider.plan')).toHaveCount(3);
    await server.quiesce();
    await sandra.reload();
    await expect(sandra.getByTestId('notifications.entry.what')).toHaveCount(heard);
  });

  test('in the new school year the office takes over who rode last year @UJ-03.S74 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const nord = await routeNord(page, server, 16);
    const stopId = stopsOf(nord)[0]!.id;
    await rides(page, server, 'Mael Wyss', [
      { weekday: 1, direction: OUT, stopId },
      { weekday: 2, direction: OUT, stopId },
    ]);
    await rides(page, server, 'Leo Keller', [{ weekday: 1, direction: OUT, stopId: stopsOf(nord)[1]!.id }]);
    await rides(page, server, 'Lara Wenger', [{ weekday: 1, direction: OUT, stopId }]);
    await saveNextYear(page, server);
    // From the new year on the bus does not stop at the Dorfplatz any more.
    await withRpc(page, server, async (rpc) => {
      const [table] = nord.timetables;
      const route = {
        ...nord,
        timetables: [
          {
            ...table!,
            fromDay: { year: 2027, month: 8, day: 16 },
            stops: table!.stops.filter((s) => s.name !== 'Dorfplatz'),
          },
        ],
      };
      const request = SaveBusRouteRequest.fromPartial({ idempotencyKey: crypto.randomUUID(), route });
      expect((await firstValueFrom(rpc.transport.request(bus, bus.methods.saveBusRoute, request))).affected).toEqual(
        [],
      );
    });

    // The new year has begun: the office signs in again and imports the roster, which puts everybody into a class of this year.
    await server.clock.set('2027-08-20T08:00:00+02:00');
    await server.quiesce();
    const andrea = await newPage();
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await signIn(andrea, server, mail, seed.people.andrea.email);
    await openImport(andrea);
    await dryRun(andrea);
    await commitShown(andrea);

    await andrea.goto('/bus');
    await expect(andrea.getByTestId('bus.riders.lastYear')).toContainText(
      '3 Kinder sind letztes Schuljahr mitgefahren und haben für dieses noch keinen Eintrag.',
    );
    await andrea.getByTestId('bus.riders.lastYear.show').click();
    const child = (name: string) => andrea.getByTestId('bus.rider').filter({ hasText: name });
    await expect(andrea.getByTestId('bus.rider')).toHaveCount(3);
    // Lara does not ride any more: the office says so once.
    await child('Lara Wenger').getByTestId('bus.rider.stop').click();
    await expect(andrea.getByTestId('bus.saved')).toHaveText('Lara Wenger fährt dieses Schuljahr nicht mit.');
    await expect(andrea.getByTestId('bus.rider')).toHaveCount(2);
    const mael = child('Mael Wyss');
    await expect(mael.getByTestId('bus.rider.none')).toBeVisible();
    await expect(mael.getByTestId('bus.rider.lastYear')).toContainText(
      'Mo, Di hin 07:20 ab Hofmatt Abzweigung (Route Nord)',
    );
    await shot('UJ-03.S74', 'BusRiders', andrea);
    await mael.getByTestId('bus.rider.edit').click();
    const form = andrea.getByTestId('bus.rider.form');
    await expect(form.getByTestId('bus.rider.from')).toHaveValue('20.08.2027');
    await expect(form.getByTestId('bus.rider.last')).toHaveValue('');
    await expect(form).toContainText('Leer: bis Ende Schuljahr, 07.07.2028.');
    for (const day of [1, 2])
      await expect(form.getByTestId(`bus.rider.out-${day}`).locator('option:checked')).toHaveText(
        '07:20 Hofmatt Abzweigung (Route Nord)',
      );
    await shot('UJ-03.S74', 'BusRiders', andrea);
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toBeVisible();

    // Where the bus does not stop any more, a stop is chosen anew; a week ends with the school year, and the page says so.
    await child('Leo Keller').getByTestId('bus.rider.edit').click();
    const day = form.getByTestId('bus.rider.day-1');
    await expect(day).toContainText('Hier hält der Bus nicht mehr. Bitte neu wählen, auch «keine Fahrt» geht.');
    await expect(form.getByTestId('bus.rider.out-1').locator('option:checked')).toContainText('Dorfplatz');
    await form.getByTestId('bus.rider.save').click();
    await expect(form.getByTestId('bus.rider.failed')).toBeVisible();
    await shot('UJ-03.S74', 'BusRiders', andrea);
    await form.getByTestId('bus.rider.out-1').selectOption({ label: '07:35 Thun Bahnhof (Route Nord)' });
    await expect(day).not.toContainText('Hier hält der Bus nicht mehr.');
    await form.getByTestId('bus.rider.last').fill('31.08.2028');
    await expect(form).toContainText('Das Schuljahr endet am 07.07.2028, und die Woche mit ihm.');
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.saved')).toHaveText(
      'Die Busfahrten von Leo Keller sind gespeichert. Das Schuljahr endet am 07.07.2028, und die Woche mit ihm.',
    );
    await expect(andrea.getByTestId('bus.riders.lastYear')).toHaveCount(0);
    await andrea.goto('/bus');
    await expect(andrea.getByTestId('bus.rider.plan')).toHaveText([
      /Mo hin 07:35 ab Thun Bahnhof/,
      /Mo, Di hin 07:20 ab Hofmatt Abzweigung/,
    ]);
  });

  test('a stop in use goes: the page names the children first, and an old form saves nothing @UJ-03.E70', async ({
    page,
    newTab,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const nord = await routeNord(page, server, 16);
    await rides(page, server, 'Mael Wyss', [
      { weekday: 1, direction: OUT, stopId: stopsOf(nord)[0]!.id },
      { weekday: 4, direction: OUT, stopId: stopsOf(nord)[1]!.id },
    ]);
    const second = await newTab();
    for (const tab of [page, second]) {
      await tab.goto('/settings/bus');
      await tab.getByTestId('bus.route.edit').click();
    }

    // The bus of this Monday morning has left: a change of today holds from the next trip on.
    const form = page.getByTestId('bus.route.form');
    await form.getByTestId('bus.stop').nth(0).getByTestId('bus.stop.remove').click();
    await expect(form.getByTestId('bus.stop.name').first()).toHaveValue('Dorfplatz');
    await form.getByTestId('bus.stop').nth(0).getByTestId('bus.stop.out').fill('07:30');
    await form.getByTestId('bus.route.save').click();
    await expect(form.getByTestId('bus.affected.rider')).toHaveText([
      /Mael Wyss\s*, .*: Ab 14\.01\.2027: Mo hin: 07:20 Hofmatt Abzweigung fällt weg; Ab 14\.01\.2027: Do hin: 07:28 Dorfplatz → 07:30 Dorfplatz/,
    ]);
    await shot('UJ-03.E70', 'BusRoutes');
    await form.getByTestId('bus.affected.confirm').click();
    await expect(page.getByTestId('bus.saved')).toHaveText('Die Linie ist gespeichert.');
    await expect(page.getByTestId('bus.route.stop')).toHaveCount(2);

    // The second tab opened the line before: its save is refused and what was typed stays; then it loads the new state.
    const old = second.getByTestId('bus.route.form');
    await old.getByTestId('bus.route.name').fill('Route Nordwest');
    await old.getByTestId('bus.route.save').click();
    await expect(old.getByTestId('bus.route.failed')).toContainText('Inzwischen hat jemand anderes hier gespeichert');
    await expect(old.getByTestId('bus.route.name')).toHaveValue('Route Nordwest');
    await old.getByTestId('bus.route.failed.reload').click();
    await expect(old.getByTestId('bus.stop')).toHaveCount(2);
    await expect(old.getByTestId('bus.route.name')).toHaveValue('Route Nord');

    await server.quiesce();
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry.what').first()).toHaveText(
      'Die Linie Route Nord ändert sich. Für Mael: Ab 14.01.2027: Mo hin 07:20 ab Hofmatt Abzweigung (Route Nord) → keine Fahrt; Do hin 07:28 ab Dorfplatz (Route Nord) → 07:30 ab Dorfplatz (Route Nord).',
    );
    await shot('UJ-03.E70', 'Notifications', sandra);

    // What was agreed for Monday stands: the office reads that no trip makes it, in the list and in the form.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/bus');
    const mael = andrea.getByTestId('bus.rider').filter({ hasText: 'Mael Wyss' });
    await expect(mael.getByTestId('bus.rider.plan')).toHaveText([
      /Mo hin Hofmatt Abzweigung \(Route Nord\): hält zurzeit nicht; Do hin 07:30 ab Dorfplatz \(Route Nord\)/,
    ]);
    await mael.getByTestId('bus.rider.edit').click();
    await expect(andrea.getByTestId('bus.rider.out-1').locator('option:checked')).toHaveText(
      'Hofmatt Abzweigung (Route Nord): hält zurzeit nicht',
    );
    await expect(andrea.getByTestId('bus.rider.day-1')).toContainText('Der Bus hält dort zurzeit nicht.');
    await shot('UJ-03.E70', 'BusRiders', andrea);

    // The stop is typed in again: the page offers the old one, and with it Mael's Monday is back.
    await page.getByTestId('bus.route.edit').click();
    await form.getByTestId('bus.stop.add').click();
    const again = form.getByTestId('bus.stop').nth(2);
    await again.getByTestId('bus.stop.name').fill('Hofmatt Abzweigung');
    await again.getByTestId('bus.stop.out').fill('07:40');
    await expect(again.getByTestId('bus.stop.known')).toContainText(
      '«Hofmatt Abzweigung» gab es bis 11.01.2027. Wieder aufnehmen?',
    );
    await shot('UJ-03.E70', 'BusRoutes');
    await again.getByTestId('bus.stop.known.take').click();
    await expect(again.getByTestId('bus.stop.known')).toHaveCount(0);
    await form.getByTestId('bus.route.save').click();
    await expect(form.getByTestId('bus.affected.rider')).toContainText('Mo hin: neu 07:40 Hofmatt Abzweigung');
    await form.getByTestId('bus.affected.confirm').click();
    await andrea.getByTestId('bus.rider.cancel').click();
    await expect(mael.getByTestId('bus.rider.plan')).toHaveText([/Mo hin 07:40 ab Hofmatt Abzweigung/]);
  });

  test('a full trip asks for a reason; only the office changes rides, only the school admin a line @UJ-03.E71', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    const nord = await routeNord(page, server, 1);
    const stopId = stopsOf(nord)[1]!.id;
    await rides(page, server, 'Leo Keller', [{ weekday: 4, direction: OUT, stopId }]);

    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/bus');
    await andrea.getByTestId('bus.riders.search').fill('Mael');
    await andrea.getByTestId('bus.rider.edit').click();
    const form = andrea.getByTestId('bus.rider.form');
    await form.getByTestId('bus.rider.out-4').selectOption(stopId);
    await form.getByTestId('bus.rider.save').click();
    await expect(form.getByTestId('bus.over.line')).toHaveText(['Route Nord, Do hin: 2 Kinder, Plätze: 1']);
    await shot('UJ-03.E71', 'BusRiders', andrea);
    await form.getByTestId('bus.rider.save').click();
    await expect(form.getByTestId('bus.over')).toContainText('Bitte eine Begründung angeben.');
    await form.getByTestId('bus.over.reason').fill('Ein Kindersitz mehr ist eingebaut.');
    await form.getByTestId('bus.rider.save').click();
    await expect(andrea.getByTestId('bus.rider.plan')).toContainText('Über den Plätzen');

    // The secretary keeps the rides, not the line; a guardian neither reads nor changes anything here.
    const denied = { code: GrpcStatus.PERMISSION_DENIED };
    await withRpc(andrea, server, async (rpc) => {
      const save = SaveBusRouteRequest.fromPartial({ idempotencyKey: crypto.randomUUID(), route: nord });
      await expect(firstValueFrom(rpc.transport.request(bus, bus.methods.saveBusRoute, save))).rejects.toMatchObject(
        denied,
      );
    });
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA);
    await withRpc(sandra, server, async (rpc) => {
      const set = SetStudentRidesRequest.fromPartial({ idempotencyKey: crypto.randomUUID(), studentId: nord.id });
      await expect(firstValueFrom(rpc.transport.request(bus, bus.methods.setStudentRides, set))).rejects.toMatchObject(
        denied,
      );
      await expect(
        firstValueFrom(rpc.transport.request(bus, bus.methods.listBusRiders, { routeId: '' })),
      ).rejects.toMatchObject(denied);
      await expect(firstValueFrom(rpc.transport.request(bus, bus.methods.listBusRoutes, {}))).rejects.toMatchObject(
        denied,
      );
    });
  });
});
