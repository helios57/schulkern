import { expect, test } from '../../fixtures';
import { JULIA, KATRIN, RUTH, THEATER, signedIn, theaterWorld } from '../../fixtures/evaluation';
import { seed } from '../../fixtures/seed';

// UJ-04.S62 (REQ-CUST-COMM-001): a teacher without a class of these children writes to the participants of her offering. It needs comm and
// epochs, which knows the offering. Boards AnnouncementEdit and AnnouncementDetail.

/** A guardian of a child of Julia's class who is not in the offering. */
const GABRIELA = seed.roster.guardians.find((g) => g.name === 'Gabriela Dubach')!;

test.describe('UJ-04 announcement to an offering', () => {
  test('a letter reaches the families of the participants, and nobody else @UJ-04.S62 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const office = await newPage();
    await theaterWorld(server, office);
    // The notices about the enrolments go out before anybody asks for a sign-in link.
    await server.quiesce();
    const mother = await signedIn(newPage, server, mail, KATRIN.email);
    await mother.goto('/post');
    const other = await signedIn(newPage, server, mail, GABRIELA.email);
    await other.goto('/post');
    await expect(other.getByTestId('comm.empty')).toBeVisible();

    const teacher = await signedIn(() => Promise.resolve(page), server, mail, RUTH);
    await teacher.goto('/post/announcements/new');
    await teacher.getByTestId('comm.edit.audience').selectOption({ label: 'Meine Angebote' });
    const offering = teacher.locator('label', { hasText: THEATER });
    await expect(offering.getByTestId('comm.edit.option')).toBeChecked();
    await expect(teacher.getByTestId('comm.edit.reach')).toHaveText('3 Kinder · 2 Haushalte.');
    await teacher.getByTestId('comm.edit.name').fill('Kostüme');
    await teacher.getByTestId('comm.edit.text').fill('Bitte bringt am Donnerstag dunkle Kleider mit.');
    await shot('UJ-04.S62', 'AnnouncementEdit', teacher);
    await teacher.getByTestId('comm.edit.publish').click();
    await expect(teacher.getByTestId('comm.item.title')).toHaveText('Kostüme');

    const row = mother.getByTestId('comm.received.row');
    await expect(row).toContainText('Kostüme');
    await expect(row).toContainText(JULIA.firstName);
    await row.click();
    await expect(mother.getByTestId('comm.item.title')).toHaveText('Kostüme');
    await expect(mother.locator('main')).toContainText(THEATER);
    await shot('UJ-04.S62', 'AnnouncementDetail', mother);
    // The other family has the next letter to look at, and this one is not there.
    await server.quiesce();
    await other.reload();
    await expect(other.getByTestId('comm.empty')).toBeVisible();
  });
});
