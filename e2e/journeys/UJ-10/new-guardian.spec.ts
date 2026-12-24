import { expect, test } from '../../fixtures';
import { addLina, inviteGuardians, openChild, textOf } from '../../fixtures/family';
import { inviteLinkIn, newestInvitation } from '../../fixtures/invite';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import type { Server } from '../../fixtures/harness';
import type { Page } from '@playwright/test';
import { seed } from '../../fixtures/seed';

// UJ-10.S2 (slice 9B.2, boards PersonEdit and Guardians; REQ-CUST-GOV-010, REQ-CUST-OPS-011): the partner of Lina's mother is added with the pickup
// right alone. The day is the fixture's, Monday 2027-01-11.

const { lina, anna, daniel } = seed.roster.additions;
const MARCO = { firstName: 'Marco', lastName: 'Lehmann', name: 'Marco Lehmann', email: 'marco.lehmann@example.ch' };

/** A guardian accepts her invitation and stands on her start page. */
async function accept(page: Page, server: Server, mail: Mail, email: string): Promise<void> {
  await page.goto(inviteLinkIn(await newestInvitation(server, mail, email, 1)));
  await page.getByTestId('auth.invite.accept').click();
  await page.getByTestId('auth.invite.finish').click();
  await expect(page).toHaveURL('/');
}

test.describe('UJ-10 families', () => {
  test('a new guardian who only collects the child @UJ-10.S2 @phone', async ({ page, server, mail, newPage, shot }) => {
    await useSession(page, 'karin');
    const id = await addLina(page, server);
    await inviteGuardians(page, server, id, [anna.name, daniel.name]);
    const father = await newPage();
    await accept(father, server, mail, daniel.email!);
    const before = await father.getByTestId('shell.children').innerText();
    const claudia = await newPage();
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await expect(claudia).toHaveURL('/pickup');
    await claudia.getByTestId('pickup.search').fill(lina.name);
    const card = claudia.getByTestId('pickup.child');
    await expect(card).toHaveCount(1);
    // Daniel is linked for information only: he may not collect her.
    await expect(card.getByTestId('pickup.person.name')).toHaveText([anna.name]);

    await openChild(page, server, lina.name);
    await page.getByTestId('people.person.guardian.link').click();
    await page.getByTestId('people.rights.firstName').fill(MARCO.firstName);
    await page.getByTestId('people.rights.lastName').fill(MARCO.lastName);
    await page.getByTestId('people.rights.email').fill(MARCO.email);
    // No right is preselected; the invitation is.
    for (const right of ['Sorgerecht', 'Schulisches', 'Rechnungen', 'Abholen', 'Einwilligungen', 'Nur Information'])
      await expect(page.getByRole('checkbox', { name: right })).not.toBeChecked();
    await page.getByRole('checkbox', { name: 'Abholen' }).check();
    await expect(page.getByTestId('people.rights.pickupOnly')).toContainText('nur Zeiten, Termine und Ankündigungen');
    await expect(page.getByTestId('people.rights.invite')).toBeChecked();
    await expect(page.getByTestId('people.rights.effect')).toHaveText(
      'Die neue Person wird informiert. Die anderen Eltern erfahren nichts davon.',
    );
    await shot('UJ-10.S2', 'PersonEdit');
    await page.getByTestId('people.rights.save').click();
    const box = page.getByTestId('people.person.guardian').filter({ hasText: MARCO.name });
    await expect(box.getByTestId('people.person.guardian.right')).toHaveText(['Abholen']);
    await expect(box).toContainText('Eingeladen');

    // The care staff see him at once.
    await expect(card.getByTestId('pickup.person.name')).toHaveText([anna.name, MARCO.name]);
    await expect(card.getByTestId('pickup.person.new')).toHaveText(['neu seit 11.01.2027', 'neu seit 11.01.2027']);
    await shot('UJ-10.S2', 'Guardians', claudia);

    const marco = await newPage();
    await accept(marco, server, mail, MARCO.email);
    await expect(marco.getByTestId('shell.child.name')).toHaveText([lina.name]);
    await expect(marco.getByTestId('family.collect')).toHaveText('Du darfst Lina abholen');
    await expect(marco.getByTestId('family.day')).toHaveText([
      'Schule am Vormittag und am Nachmittag',
      'Schule am Vormittag und am Nachmittag',
    ]);
    const next = seed.calendar.holidays.find((h) => h.lastDay >= '2027-01-11')!;
    await expect(marco.getByTestId('family.holidays')).toContainText(next.name);
    await expect(marco.getByTestId('family.collect.only')).toContainText('Lernberichte, Rechnungen');
    await expect(marco.getByTestId('shell.child.halfDays')).toHaveCount(0);
    await shot('UJ-10.S2', 'Guardians', marco);

    // Nobody else hears of it, and Daniel's page is as it was.
    await server.quiesce();
    expect(await mail.to(daniel.email!)).toHaveLength(1);
    expect(await mail.to(anna.email!)).toHaveLength(1);
    await father.goto('/');
    await expect(father.getByTestId('shell.child')).toBeVisible();
    expect(await father.getByTestId('shell.children').innerText()).toBe(before);
    expect(await textOf(father)).not.toContain(MARCO.lastName);
    await expect(father.getByTestId('shell.bell.count')).toHaveCount(0);
  });
});
