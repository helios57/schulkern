import { expect, test } from '../../fixtures';
import { askedForRobotik, windowCloses } from '../../fixtures/enrol-admin';
import { moduleId, setRules } from '../../fixtures/warnings';
import { bytesOf, csvRows, downloadOf, pdfLines, pdfPages } from '../../fixtures/exports';

// UJ-17.S34: an offering's detail page after the draw (slice 2E.1 adds *Liste als CSV*, *Liste als PDF*, the module code,
// the group and the seed of the draw to the page of 2B.6; feature epochs, boards Catalog and OfferingDetail).

test.describe('UJ-17 an offering’s detail page', () => {
  test('Robotik-Labor after the draw: state, rules, time, places, participants, waitlist, facts with the seed, the lists @UJ-17.S34 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { world, asked } = await askedForRobotik(
      page,
      newPage,
      server,
      mail,
      async (admin) => {
        // A rule everyone meets: the page lists it, nobody waits for a decision.
        await setRules(admin, await moduleId(admin, 'Robotik-Labor'), [{ grade: [1, 12] }]);
      },
      { byLink: true },
    );
    await windowCloses(server);
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();
    await page.goto('/modules/catalog');
    await page.getByTestId('catalog.row.title').filter({ hasText: 'Robotik-Labor' }).first().click();
    await expect(page).toHaveURL(new RegExp(`/modules/offerings/${world.offerings['robotik']!}`));

    await expect(page.getByTestId('offeringDetail.title')).toHaveText('Robotik-Labor');
    await expect(page.getByTestId('offeringDetail.state')).toBeVisible();
    await expect(page.getByTestId('offeringDetail.rules')).toBeVisible();
    await expect(page.getByTestId('offeringDetail.line')).toContainText('Di 13:30–14:30');
    await expect(page.getByTestId('offeringDetail.line')).toContainText('Simon Hunziker');
    await expect(page.getByTestId('offeringDetail.confirmed')).toHaveText('8 / 8');
    await expect(page.getByTestId('offeringDetail.participant')).toHaveCount(8);
    await expect(page.getByTestId('offeringDetail.waitlist.row')).toHaveCount(3);
    // Participants carry class and coach.
    const names = await page.getByTestId('offeringDetail.participant.name').allTextContents();
    for (const name of names) {
      const student = asked.find((a) => a.student.name === name.trim())!.student;
      const row = page.getByTestId('offeringDetail.participant').filter({ hasText: name.trim() });
      await expect(row).toContainText(student.class);
      await expect(row).toContainText(student.coach);
    }

    // Angaben: module code, time, places, the draw's time and seed.
    const facts = page.getByTestId('offeringDetail.facts');
    await expect(page.getByTestId('offeringDetail.code')).toHaveText(/^[A-Z]{3}-\d{3}$/);
    await expect(page.getByTestId('offeringDetail.drawn')).toContainText('18:00');
    await expect(page.getByTestId('offeringDetail.seed')).toHaveText(/^\d+$/);
    await expect(facts).toContainText('Di 13:30–14:30');
    await shot('UJ-17.S34', 'OfferingDetail');

    // Liste als CSV / Liste als PDF: the 8 confirmed participants.
    const csv = csvRows(await bytesOf(await downloadOf(page, () => page.getByTestId('list.csv').click())));
    expect(csv).toHaveLength(9);
    expect(
      csv
        .slice(1)
        .map((r) => r[1])
        .sort(),
    ).toEqual(names.map((n) => n.trim()).sort());
    const pdf = await bytesOf(await downloadOf(page, () => page.getByTestId('list.pdf').click()));
    expect(pdfPages(pdf)).toBe(1);
    expect(pdfLines(pdf)).toContain('Teilnehmende Robotik-Labor');

    // Bearbeiten opens the offering form.
    await page.getByTestId('offeringDetail.edit').click();
    await expect(page).toHaveURL(/\/modules\/[^/]+\/offer\?offering=/);
  });
});
