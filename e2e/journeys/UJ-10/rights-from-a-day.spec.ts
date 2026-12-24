import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { at, call, key } from '../../fixtures/comm';
import { addLina, inviteGuardians, openChild } from '../../fixtures/family';
import { inviteLinkIn, newestInvitation } from '../../fixtures/invite';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-10.S52 (slice 9B.2, boards SettingsSchool, PersonEdit and PersonDetail; REQ-CUST-GOV-010, REQ-CUST-GOV-024): the rights the school proposes for a
// new person, and rights that hold from a later day on, with the automatic notices of an information-only guardian.

const { lina, daniel } = seed.roster.additions;

test.describe('UJ-10 rights', () => {
  test('rights from a later day on, and what the form proposes @UJ-10.S52 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    const id = await addLina(page, server);
    await inviteGuardians(page, server, id, [daniel.name]);
    const father = await newPage();
    await father.goto(inviteLinkIn(await newestInvitation(server, mail, daniel.email!, 1)));
    await father.getByTestId('auth.invite.accept').click();
    await father.getByTestId('auth.invite.finish').click();
    await expect(father.getByTestId('shell.child.infoOnly')).toBeVisible();

    // The school proposes Abholen for a person added by hand; existing rights stay.
    await page.goto('/settings');
    const card = page.getByTestId('settings.guardianDefaults');
    await expect(card.getByTestId('settings.guardianDefaults.now')).toHaveText('keine');
    await card.getByTestId('settings.guardianDefaults.edit').click();
    await card.getByTestId('settings.guardianDefaults.pickup').check();
    await card.getByTestId('settings.guardianDefaults.save').click();
    await expect(card.getByTestId('settings.guardianDefaults.now')).toHaveText('Abholen');
    await expect(card.getByTestId('settings.guardianDefaults.ok')).toContainText('Gespeichert.');
    await shot('UJ-10.S52', 'SettingsSchool');
    await openChild(page, server, lina.name);
    await page.getByTestId('people.person.guardian.link').click();
    await expect(page.getByTestId('people.rights.flag.pickup')).toBeChecked();
    await expect(page.getByTestId('people.rights.flag.custody')).not.toBeChecked();

    // Custody for Daniel from Thursday on; the last day before the first is refused.
    await openChild(page, server, lina.name);
    const box = page.getByTestId('people.person.guardian').filter({ hasText: daniel.name });
    await box.getByTestId('people.person.guardian.edit').click();
    await page.getByTestId('people.rights.flag.pickup').check();
    await page.getByTestId('people.rights.informed').check({ force: true });
    await page.getByTestId('people.rights.from').fill('14012027');
    await page.getByTestId('people.rights.untilDay').fill('13.01.2027');
    await page.getByTestId('people.rights.reason').fill('Vereinbarung vom Januar');
    await page.getByTestId('people.rights.save').click();
    await expect(page.getByTestId('people.rights.status')).toHaveText(
      'Der erste Tag ist heute oder später, der letzte nicht vor dem ersten.',
    );
    await page.getByTestId('people.rights.untilDay').fill('31.07.2027');
    await shot('UJ-10.S52', 'PersonEdit');
    await page.getByTestId('people.rights.save').click();
    await expect(box.getByTestId('people.person.guardian.right')).toHaveText(['Nur Information']);
    const lines = box.getByTestId('people.person.guardian.line');
    await expect(lines.filter({ hasText: 'Ab 14.01.2027: Abholen, Nur Information' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'bis 31.07.2027' })).toHaveCount(1);
    await expect(lines.filter({ hasText: 'von Karin Tobler: Vereinbarung vom Januar' })).toHaveCount(1);
    await shot('UJ-10.S52', 'PersonDetail');
    // Opened again and saved with another reason, the notices of the planned rights stay.
    await expect(lines.filter({ hasText: 'Ab 14.01.2027: bekommt Mitteilungen' })).toHaveCount(1);
    await box.getByTestId('people.person.guardian.edit').click();
    await expect(page.getByTestId('people.rights.informed')).toBeChecked();
    await openChild(page, server, lina.name);
    // The secretary reads the days, not why.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await openChild(andrea, server, lina.name);
    const hers = andrea.getByTestId('people.person.guardian').filter({ hasText: daniel.name });
    await expect(hers).toContainText('Ab 14.01.2027');
    await expect(hers).not.toContainText('Vereinbarung');

    // Daniel is told the day; until then nothing changes.
    await father.getByTestId('shell.bell').click();
    await expect(father.getByTestId('notifications.entry.what').first()).toHaveText(
      'Deine Rechte für Lina Graf: Nur Information → Abholen, Nur Information (ab 14.01.2027) (bis 31.07.2027)',
    );
    await father.goto('/');
    await expect(father.getByTestId('shell.child.name')).toBeVisible();
    await expect(father.getByTestId('family.collect')).toHaveCount(0);

    await at(server, '2027-01-14T08:00:00+01:00');
    await father.reload();
    await expect(father.getByTestId('family.collect')).toHaveText('Du darfst Lina abholen');
    await expect(father.getByTestId('family.rights.now')).toHaveText('Abholen, Nur Information');
    await shot('UJ-10.S52', 'Guardians', father);
    // The school switched the automatic notices on for him: he hears of a new coach.
    await father.goto('/notifications');
    await expect(father.getByTestId('notifications.entry')).toHaveCount(1);
    await page.reload(); // three days later the page renews her session
    await expect(page.getByTestId('people.person.name')).toHaveText(lina.name);
    const { teachers } = await call(page, server, MasterDataServiceDefinition, 'listClasses', {});
    await call(page, server, MasterDataServiceDefinition, 'moveCoachees', {
      idempotencyKey: key(),
      studentIds: [id],
      coachUserId: teachers.find((t) => t.name === 'Petra Lang')!.id,
    });
    await expect(father.getByTestId('notifications.entry.what').first()).toContainText('Petra Lang');
  });
});
