import { type Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CalendarKind } from '../../../frontend/src/gen/schulkern/account/v1/calendar';
import { CalendarGroup, OfficeCalendarServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/calendars';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { expect, test } from '../../fixtures';
import {
  allowClipboard,
  clipboardOf,
  createLink,
  feedEvents,
  fetchFeed,
  parseIcs,
  timed,
} from '../../fixtures/calendar';
import { writeOfferings, withRpc } from '../../fixtures/catalog';
import { bytesOf, downloadOf } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { importRoster } from '../../fixtures/next-school-year';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { enter, onDay } from '../../fixtures/year-report';

// UJ-17.S44: the calendar of another person from the office (slice 5A.4, board PersonCalendars, feature epochs because a teacher's
// calendar holds her offerings). The day is the journey's, 2026-10-06.

const service = OfficeCalendarServiceDefinition;

/** The one row the search leaves. */
async function rowOf(page: Page, search: string, name: string) {
  await page.getByTestId('calendars.search').fill(search);
  const row = page.getByTestId('calendars.row');
  await expect(row).toHaveCount(1);
  await expect(row.getByTestId('calendars.name')).toHaveText(name);
  return row;
}

test.describe('UJ-17 the calendars of other people', () => {
  test('a teacher as a file, a link for a child without a login, renewed: the old one is dead and the family is told @UJ-17.S44 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    await withRpc(page, server, (admin) =>
      writeOfferings(admin, 2, [{ title: 'Holzwerkstatt II', weekday: 2, first: 4, last: 5 }]),
    );
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);

    await page.goto('/people/calendars');
    const section = page.getByTestId('calendars');
    await expect(section.getByTestId('calendars.group.teachers')).toHaveAttribute('aria-pressed', 'true');
    await expect(section.getByTestId('calendars.count')).toHaveText('6 von 6 angezeigt');

    // Lukas Meier's file is his own calendar.
    const lukas = await rowOf(page, 'meier', seed.people.lukas.name);
    const file = await bytesOf(await downloadOf(page, () => lukas.getByTestId('calendars.file').click()));
    await expect(lukas.getByTestId('calendars.note')).toHaveText(
      'Kalender von Lukas Meier als .ics-Datei heruntergeladen.',
    );
    const his = await newPage();
    await useSession(his, 'lukas');
    const own = await feedEvents(await createLink(his, server, CalendarKind.CALENDAR_KIND_TEACHER));
    expect(own.map((e) => e.summary)).toContain('Holzwerkstatt II');
    expect(parseIcs(file.toString('utf8')).events).toEqual(own);
    await shot('UJ-17.S44', 'PersonCalendars');

    // The students: the search narrows 55 to one.
    await section.getByTestId('calendars.search').fill('');
    await section.getByTestId('calendars.group.students').click();
    await expect(section.getByTestId('calendars.count')).toHaveText('6 von 55 angezeigt');
    const leo = await rowOf(page, 'leo kel', 'Leo Keller');
    await expect(leo.getByTestId('calendars.meta')).not.toContainText('Abo-Link aktiv');
    await expect(section.getByTestId('calendars.effect')).toHaveText(
      'Nach dem Erneuern gilt der alte Link nicht mehr. Die Schülerin oder der Schüler und die Eltern werden informiert.',
    );

    // His link, shown once.
    await allowClipboard(page);
    await leo.getByTestId('calendars.feed').click();
    await expect(leo.getByTestId('calendars.panel')).toContainText('Noch kein Abo-Link.');
    await leo.getByTestId('calendars.make').click();
    await expect(leo.getByTestId('calendars.note')).toHaveText('Abo-Link für Leo Keller erstellt.');
    await expect(leo.getByTestId('calendars.panel')).toContainText('Er wird nur jetzt angezeigt.');
    const first = (await leo.getByTestId('calendars.link').textContent())!.trim();
    expect(first.startsWith(`${server.url}/ical/v1/`)).toBe(true);
    await leo.getByTestId('calendars.copy').click();
    await expect(leo.getByTestId('calendars.note')).toHaveText('Link kopiert.');
    expect(await clipboardOf(page)).toBe(first);
    expect((await fetchFeed(first)).status).toBe(200);
    await shot('UJ-17.S44', 'PersonCalendars');
    // Making it tells nobody.
    await server.quiesce();
    await expect(mirjam.getByTestId('shell.bell.count')).toHaveCount(0);

    // Later only since when.
    await page.reload();
    await page.getByTestId('calendars.group.students').click();
    const later = await rowOf(page, 'leo kel', 'Leo Keller');
    await expect(later.getByTestId('calendars.meta')).toContainText('Abo-Link aktiv');
    await later.getByTestId('calendars.feed').click();
    await expect(later.getByTestId('calendars.since')).toHaveText('Abo-Link aktiv seit 06.10.2026.');
    await expect(later.getByTestId('calendars.link')).toHaveCount(0);

    // Renewed: the old link is dead at once, the new one works, and his mother is told, live.
    await later.getByTestId('calendars.make').click();
    await expect(later.getByTestId('calendars.note')).toHaveText(
      'Abo-Link für Leo Keller erneuert. Der bisherige Link funktioniert nicht mehr.',
    );
    const second = (await later.getByTestId('calendars.link').textContent())!.trim();
    expect(second).not.toBe(first);
    expect((await fetchFeed(first)).status).toBe(404);
    expect((await fetchFeed(second)).status).toBe(200);
    await expect(mirjam.getByTestId('shell.bell.count')).toHaveText('1');
    await mirjam.getByTestId('shell.bell').click();
    const entry = mirjam.getByTestId('notifications.entry');
    await expect(entry.getByTestId('notifications.entry.topic')).toHaveText('Leo · Kalender-Link');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText(
      'Wurde erneuert. Der alte Link funktioniert nicht mehr.',
    );
    await shot('UJ-17.S44', 'Notifications', mirjam);

    // Three rows in the audit trail, none with a link.
    await page.goto('/audit');
    const changes = page.getByTestId('audit.change');
    await expect(changes.filter({ hasText: 'Abo-Link zum Kalender erneuert' })).toHaveCount(1);
    await expect(changes.filter({ hasText: 'Abo-Link zum Kalender erstellt' })).toHaveCount(1);
    await expect(changes.filter({ hasText: 'Kalender als .ics-Datei heruntergeladen' })).toHaveCount(1);
    await expect(page.locator('main')).not.toContainText('/ical/');

    // Neither a teacher nor a guardian reaches another person's calendar.
    for (const other of [his, mirjam]) {
      const rpc = await rawRpc(other.request, server.url);
      try {
        const refused = await firstValueFrom(
          rpc.transport.request(service, service.methods.listPersonCalendars, {
            group: CalendarGroup.CALENDAR_GROUP_STUDENTS,
          }),
        ).then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
        expect(refused).toBe(GrpcStatus.PERMISSION_DENIED);
      } finally {
        rpc.close();
      }
    }

    // A locked account gets no link. The next school year is entered too, without an enrolment yet.
    await withRpc(page, server, async (rpc) => {
      const { people: teachers } = await firstValueFrom(
        rpc.transport.request(service, service.methods.listPersonCalendars, {
          group: CalendarGroup.CALENDAR_GROUP_TEACHERS,
        }),
      );
      await firstValueFrom(
        rpc.transport.request(MasterDataServiceDefinition, MasterDataServiceDefinition.methods.lockAccount, {
          idempotencyKey: crypto.randomUUID(),
          id: teachers.find((t) => t.name === 'Ruth Ammann')!.personId,
        }),
      );
      const settings = SettingsServiceDefinition.methods;
      const now = await firstValueFrom(
        rpc.transport.request(SettingsServiceDefinition, settings.getSchoolSettings, {}),
      );
      await firstValueFrom(
        rpc.transport.request(SettingsServiceDefinition, settings.saveSchoolSettings, {
          idempotencyKey: crypto.randomUUID(),
          expectedVersion: now.settings!.version,
          section: {
            $case: 'calendar',
            calendar: {
              yearId: '',
              firstDay: { year: 2027, month: 8, day: 16 },
              lastDay: { year: 2028, month: 7, day: 31 },
              holidays: [],
              released: false,
            },
          },
        }),
      );
    });
    await server.releaseYear();
    await page.goto('/people/calendars');
    const ruth = await rowOf(page, 'ruth', 'Ruth Ammann');
    await expect(ruth.getByTestId('calendars.meta')).toHaveText('Konto gesperrt, darum kein Abo-Link');
    await expect(ruth.getByTestId('calendars.file')).toBeVisible();
    await expect(ruth.getByTestId('calendars.feed')).toHaveCount(0);

    // Between the two school years nobody is enrolled and nobody has left: Leo's link answers an empty calendar.
    await server.clock.set('2027-08-05T08:00:00+02:00');
    await server.quiesce();
    expect(timed(await feedEvents(second))).toEqual([]);

    // The new year begins without a class, then everybody but him and Jonas Flury is imported: still nobody has left.
    await onDay(server, '2027-08-17T08:00:00+02:00');
    expect(timed(await feedEvents(second))).toEqual([]);
    await enter(page, server, mail, seed.people.karin.email);
    await importRoster(page, ['Leo Keller', 'Jonas Flury']);
    expect((await fetchFeed(second)).status).toBe(200);
    // A month later that is certain: the link is dead, and the office can still replace it.
    await onDay(server, '2027-09-16T08:00:00+02:00');
    expect((await fetchFeed(second)).status).toBe(404);
    await enter(page, server, mail, seed.people.karin.email);
    await page.goto('/people/calendars');
    await page.getByTestId('calendars.group.students').click();
    // The 52 of the file (Levin Kaufmann is missing in it too), and Leo, who has a link.
    await expect(page.getByTestId('calendars.count')).toHaveText('6 von 53 angezeigt');
    const left = await rowOf(page, 'leo kel', 'Leo Keller');
    await expect(left.getByTestId('calendars.meta')).toHaveText('Zurzeit nicht an der Schule · Abo-Link aktiv');
    await left.getByTestId('calendars.feed').click();
    await left.getByTestId('calendars.make').click();
    await expect(left.getByTestId('calendars.left')).toHaveText(
      'Solange das Kind nicht an der Schule ist, zeigt der Link nichts an.',
    );
    expect((await fetchFeed((await left.getByTestId('calendars.link').textContent())!.trim())).status).toBe(404);
    await shot('UJ-17.S44', 'PersonCalendars');

    // A student with a login reads the same on her own page.
    const jonas = await newPage();
    const { email } = seed.roster.students.find((s) => s.name === 'Jonas Flury')!;
    await signIn(jonas, server, mail, email);
    await jonas.goto('/account');
    await expect(jonas.getByTestId('cal.left')).toHaveText(
      'Du bist zurzeit nicht eingeschrieben. Ein Abo-Link zeigt darum nichts an.',
    );
    await expect(jonas.getByTestId('cal.subscribe')).toHaveCount(0);
    await shot('UJ-17.S44', 'Account', jonas);
  });
});
