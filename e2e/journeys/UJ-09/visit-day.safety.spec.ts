import { firstValueFrom } from 'rxjs';
import { DayPart } from '../../../frontend/src/gen/schulkern/core/v1/staff_plan';
import { Visit, VisitServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/visits';
import { expect, test } from '../../fixtures';
import { openNotices } from '../../fixtures/decide';
import { withRpc } from '../../fixtures/catalog';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { twoSites } from '../../fixtures/staff-plan';

// UJ-09.S88: the day of the visit (slice 7B.8; REQ-CUST-GOV-056, REQ-CUST-SAFE-013, boards Visits, AttendanceList). It needs the feature safety. The
// day is Thursday 2027-01-14.

const service = VisitServiceDefinition;

test.describe('UJ-09 the day of the visit', () => {
  test('Sara stands under Besuch in the morning and at midday, the craftsman in the afternoon, and on Friday nobody knows them @UJ-09.S88 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await twoSites(karin, server);
    await withRpc(karin, server, async (rpc) => {
      const { places, kinds } = await firstValueFrom(
        rpc.transport.request(service, service.methods.listVisits, { day: undefined }),
      );
      const visit = Visit.fromPartial({
        day: { year: 2027, month: 1, day: 14 },
        siteId: places!.sites.find((s) => s.name === 'Lernwil')!.id,
        parts: [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY],
        firstName: 'Sara',
        lastName: 'Wenger',
        kindId: kinds[0]!.id,
      });
      await firstValueFrom(
        rpc.transport.request(service, service.methods.saveVisit, { idempotencyKey: crypto.randomUUID(), visit }),
      );
    });
    // Nobody is planned at Lernwil, so the office is reminded on Wednesday.
    await server.clock.set('2027-01-13T15:00:00+01:00');
    await server.quiesce();
    await server.clock.set('2027-01-14T08:05:00+01:00');
    await server.quiesce();
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await karin.goto('/attendance');
    await karin.getByTestId('attendance.site').selectOption('Lernwil');
    const visits = karin.getByTestId('attendance.group').filter({ hasText: 'Besuch' });
    await expect(visits).toContainText('Sara W.');
    await expect(visits).toContainText('Schnuppern');
    await expect(visits.getByTestId('attendance.group.head')).toHaveText('Besuch: 1 Person');
    await expect(karin.getByTestId('attendance.split')).toContainText('1 Besuch');

    // In the morning meeting Claudia enters a craftsman for today, afternoon; he stands on the open list at once, and nobody is told.
    await signIn(page, server, mail, seed.people.claudia.email);
    await karin.getByTestId('attendance.part').selectOption('Nachmittag');
    await expect(visits).toHaveCount(0);
    await page.goto('/visits');
    await page.getByTestId('visits.add').click();
    await page.getByTestId('visits.firstName').fill('Urs');
    await page.getByTestId('visits.lastName').fill('Gfeller');
    await page.getByTestId('visits.site').selectOption('Lernwil');
    await page.getByTestId('visits.part.1').click();
    await page.getByTestId('visits.part.3').click();
    await page.getByTestId('visits.kind').selectOption('Handwerk');
    await expect(page.getByTestId('visits.told')).toContainText('Niemand wird benachrichtigt.');
    await page.getByTestId('visits.save').click();
    await expect(page.getByTestId('visits.dayOf').first()).toContainText('Heute, 14.01.2027');
    await shot('UJ-09.S88', 'Visits');
    await expect(visits).toContainText('Urs G.');
    await expect(visits).not.toContainText('Sara');
    await karin.getByTestId('attendance.part').selectOption('Mittag');
    await expect(visits).toContainText('Sara W.');
    await shot('UJ-09.S88', 'AttendanceList', karin);
    await openNotices(karin);
    await expect(karin.getByTestId('shell.main')).not.toContainText('Gfeller');

    // On Friday no page knows either of them.
    await server.clock.set('2027-01-15T08:00:00+01:00');
    await server.quiesce();
    await signIn(karin, server, mail, seed.people.karin.email);
    await karin.goto('/visits');
    await expect(karin.getByTestId('visits.none')).toBeVisible();
    await karin.goto('/attendance');
    await karin.getByTestId('attendance.day').fill('14.01.2027');
    await expect(karin.getByRole('heading', { level: 1 })).toContainText('14.01.2027, Vormittag');
    await expect(karin.getByTestId('attendance.group').filter({ hasText: 'Besuch' })).toHaveCount(0);
    await karin.goto('/notifications');
    await expect(karin.getByTestId('notifications.entry').filter({ hasText: 'Besuch vom 14.01.2027' })).toHaveCount(1);
    await expect(karin.getByTestId('shell.main')).not.toContainText('Sara');
  });
});
