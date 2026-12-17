import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { TRAVEL_DAY, setTravel, travelWorld } from '../../fixtures/travel';
import { myPlan } from '../../fixtures/warnings';
import { withRpc } from '../../fixtures/catalog';
import { EnrolmentStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/plans';

// UJ-15.S45, E31: a gap between two offerings at different sites that is shorter than the travel time (slice 2E.9,
// feature epochs, boards Browse and OfferingInfo; REQ-CUST-ACAD-050). Nora (class at Lernwil) holds Schulgarten (Mon
// 09:00-10:00, Zimmer 2 at Lernwil); Zeichnen (Mon 10:30-11:30, Werkraum at Spielhausen) begins 30 minutes after it,
// Lauftreff (Zimmer 2) at the same site. The day is 2026-12-01, when the Epoch 3 window is open.

interface Fixtures {
  page: Page;
  server: Server;
  mail: Parameters<typeof noraAccepts>[3];
  newPage: () => Promise<Page>;
}

/** The world with the given travel time; Nora holds Schulgarten. Returns the ID of Zeichnen and the school admin's page. */
async function setUp(fx: Fixtures, minutes: number): Promise<{ ids: Record<string, string>; office: Page }> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(TRAVEL_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const ids = await travelWorld(admin)
    .then(async (made) => {
      await setTravel(admin, minutes);
      return made;
    })
    .finally(() => admin.close());
  await noraAccepts(office, page, server, mail);
  await page.goto(`/plan/offerings/${ids['Schulgarten']}`);
  await page.getByTestId('info.act').click();
  await expect(page.getByTestId('info.state')).not.toHaveCount(0);
  return { ids, office };
}

test.describe('UJ-15 the drive between two sites', () => {
  test('Zeichnen 30 minutes after Schulgarten at the other site is a clash, Lauftreff at the same site is not; the pick waits for a decision @UJ-15.S45 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { ids } = await setUp({ page, server, mail, newPage }, 40);

    // The search list warns before the tap, for Zeichnen only.
    await page.goto('/plan/search?q=zeichnen&free=0');
    const zeichnen = page.getByTestId('browse.card').filter({ hasText: 'Zeichnen' });
    await expect(zeichnen.getByTestId('browse.card.clash')).toHaveText('Zeitfenster schon belegt: Schulgarten');
    await shot('UJ-15.S45', 'Browse');
    await page.goto('/plan/search?q=lauftreff&free=0');
    const lauftreff = page.getByTestId('browse.card').filter({ hasText: 'Lauftreff' });
    await expect(lauftreff).toHaveCount(1);
    await expect(lauftreff.getByTestId('browse.card.clash')).toHaveCount(0);
    await page.goto(`/plan/offerings/${ids['Lauftreff']}`);
    await expect(page.getByTestId('info.warning')).toHaveCount(0);
    await expect(page.getByTestId('info.act')).toHaveText('Einschreiben');

    // The page names the choice with its real time; the pick is saved as PENDING with CLASH, never refused.
    await page.goto(`/plan/offerings/${ids['Zeichnen']}`);
    await expect(page.getByTestId('info.warning')).toHaveText([
      'Zeitfenster schon belegt: Schulgarten (Mo 09:00–10:00)',
    ]);
    await expect(page.getByTestId('info.act')).toHaveText('Trotzdem einschreiben');
    await shot('UJ-15.S45', 'OfferingInfo');
    await page.getByTestId('info.act').click();
    await page.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.state')).toHaveText('Wartet auf Entscheid');
    const saved = await withRpc(page, server, (rpc) => myPlan(rpc));
    const pending = saved.enrolments.find((e) => e.offeringId === ids['Zeichnen'])!;
    expect(pending.status).toBe(EnrolmentStatus.ENROLMENT_STATUS_PENDING);
    expect(pending.warnings).toEqual(['CLASH']);
  });

  test('a gap of exactly the travel time and a school without a travel time are no clash; with 40 minutes it is back @UJ-15.E31', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { ids, office } = await setUp({ page, server, mail, newPage }, 30);
    const warning = page.getByTestId('info.warning');
    const open = async () => {
      await page.goto(`/plan/offerings/${ids['Zeichnen']}`);
      await expect(page.getByTestId('info.title')).toHaveText('Zeichnen');
    };
    const admin = await rawRpc(office.request, server.url);
    try {
      // 30 minutes of travel, a gap of 30: enough.
      await open();
      await expect(warning).toHaveCount(0);
      await expect(page.getByTestId('info.act')).toHaveText('Einschreiben');
      await shot('UJ-15.E31', 'OfferingInfo');
      // No travel time set at all.
      await setTravel(admin, 0);
      await open();
      await expect(warning).toHaveCount(0);
      // 40 minutes: back.
      await setTravel(admin, 40);
      await open();
      await expect(warning).toHaveText(['Zeitfenster schon belegt: Schulgarten (Mo 09:00–10:00)']);
    } finally {
      admin.close();
    }
  });
});
