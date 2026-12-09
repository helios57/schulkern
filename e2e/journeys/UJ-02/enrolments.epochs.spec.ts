import { expect, test } from '../../fixtures';
import { askedForRobotik, windowCloses } from '../../fixtures/enrol-admin';

// UJ-02.S9: the draw runs by itself at window close (slice 2B.6, feature epochs, boards Enrolments and
// OfferingDetail). Eleven students ask for Robotik-Labor (max. 8); the window closes on 09.10. at 18:00 and
// nobody starts anything. The school admin sees the result in the overview, the offering page shows the
// time of the draw and the trail holds one row for it.

test.describe('UJ-02 the office sees the draw', () => {
  test('the overview reads 8 Plätze vergeben, the offering shows the draw, one audit row @UJ-02.S9', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world } = await askedForRobotik(page, newPage, server, mail);
    await windowCloses(server);

    await page.goto(`/modules/enrolments?epoch=${world.epoch}`);
    await expect(page.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 2');
    const card = page.getByTestId('enrolments.offering').filter({ hasText: 'Robotik-Labor' });
    await expect(card.getByTestId('enrolments.offering.state')).toHaveText('8 Plätze vergeben · 3 auf der Warteliste');
    await expect(card.getByTestId('enrolments.offering.count')).toHaveText('8 / 8');
    await shot('UJ-02.S9', 'Enrolments');

    // The offering page: the time of the draw, 8 confirmed and the 3 waiting in lottery order.
    await card.getByTestId('enrolments.offering.title').click();
    await expect(page.getByTestId('offeringDetail.drawn')).toHaveText('09.10.2026, 18:00 · automatisch');
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(8);
    await expect(page.getByTestId('offeringDetail.waitlist.row')).toHaveCount(3);
    await shot('UJ-02.S9', 'OfferingDetail');

    // One audit row for the draw of the offering: the offering and the counts, no actor.
    await page.goto('/audit');
    const row = page.getByTestId('audit.row').filter({ hasText: 'Robotik-Labor' });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.action.chip')).toHaveText('Ziehung');
    await expect(row.getByTestId('audit.change')).toHaveText(
      'Ziehung «Robotik-Labor»: 8 Plätze vergeben, 3 auf der Warteliste (11 Anfragen)',
    );
  });
});
