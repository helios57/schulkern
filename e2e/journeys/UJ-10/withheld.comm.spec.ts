import {
  AnnouncementContent,
  AnnouncementKind,
  AnnouncementServiceDefinition,
  AudienceKind,
} from '../../../frontend/src/gen/schulkern/comm/v1/announcements';
import { PhoneListServiceDefinition } from '../../../frontend/src/gen/schulkern/comm/v1/phone_list';
import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { LEO, MAEL, RETO, SANDRA, call, day, key } from '../../fixtures/comm';
import { SECRET, restrict, textOf } from '../../fixtures/family';
import type { Server } from '../../fixtures/harness';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-10.S51 (slice 9B.2, boards Announcements, PhoneList and Notifications; REQ-CUST-SAFE-012, REQ-CUST-COMM-017): what tells where the child is,
// closed for the guardian a pickup restriction names, who keeps custody. The day is the fixture's, Monday 2027-01-11.

const { mirjam } = seed.people;

/** A letter or an event to the class of Leo and Mael. */
async function publish(teacher: Page, server: Server, title: string, event: boolean): Promise<void> {
  const form = await call(teacher, server, AnnouncementServiceDefinition, 'getAnnouncementForm', {});
  await call(teacher, server, AnnouncementServiceDefinition, 'saveAnnouncement', {
    idempotencyKey: key(),
    content: AnnouncementContent.fromPartial({
      kind: event ? AnnouncementKind.ANNOUNCEMENT_KIND_EVENT : AnnouncementKind.ANNOUNCEMENT_KIND_LETTER,
      title,
      text: 'Bitte warme Kleider mitgeben.',
      audience: { kind: AudienceKind.AUDIENCE_KIND_CLASSES, ids: [form.classes[0]!.id] },
      event: event
        ? { day: day(2027, 1, 20), startsAt: '08:30', endsAt: '11:30', place: 'Waldrand Spielhausen' }
        : undefined,
    }),
    publish: true,
  });
  await server.quiesce();
}

test.describe('UJ-10 a pickup restriction in the post', () => {
  test('no event, no phone list and no notice @UJ-10.S51 @phone', async ({ page, server, mail, newPage, shot }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await guardianAccepts(karin, page, server, mail, RETO);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    const leosMother = await newPage();
    await signInByLink(leosMother, server, mail, mirjam.email);
    for (const [who, child, number] of [
      [sandra, MAEL, '+41790002211'],
      [leosMother, LEO, '+41790001122'],
    ] as const) {
      const form = await call(who, server, PhoneListServiceDefinition, 'getPhoneEntries', {});
      await call(who, server, PhoneListServiceDefinition, 'savePhoneEntry', {
        idempotencyKey: key(),
        studentId: form.children.find((c) => c.name === child.name)!.studentId,
        label: 'Mami',
        number,
        textVersion: form.textVersion,
        per: form.per,
      });
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await publish(lukas, server, 'Neue Lesebücher', false);
    await publish(lukas, server, 'Waldmorgen', true);

    // Before: he reads both, both numbers, and was told.
    const rows = page.getByTestId('comm.received').getByRole('link');
    await page.goto('/post');
    await expect(rows).toHaveCount(2);
    await expect(page.getByTestId('comm.received')).toContainText('Waldmorgen');
    // The letter, the event, and that Sandra released a number of Mael.
    await expect(page.getByTestId('shell.bell.count')).toHaveText('3');
    await page.getByTestId('comm.tab.phones').click();
    await expect(page.getByTestId('phones.pupil.name')).toHaveText([LEO.name, MAEL.name]);

    // Live: the whole list with Mael on it is closed, also Leo's number.
    await restrict(karin, server, MAEL.name, RETO.name);
    await expect(page.getByTestId('phones.byPhone')).toBeVisible();
    await expect(page.getByTestId('phones.pupil.name')).toHaveCount(0);
    await expect(page.locator('main')).not.toContainText('+41 79');
    await shot('UJ-10.S51', 'PhoneList');
    await page.goto('/post');
    await expect(rows).toHaveCount(1);
    await expect(page.getByTestId('comm.received')).toContainText('Neue Lesebücher');
    await shot('UJ-10.S51', 'Announcements');

    // A new letter: Sandra is told, he is not, but he finds it.
    const mails = (await mail.to(RETO.email)).length;
    await publish(lukas, server, 'Zirkuswoche', false);
    await sandra.goto('/notifications');
    await expect(sandra.getByTestId('notifications.entry.what').first()).toContainText('Zirkuswoche');
    await page.reload();
    await expect(rows).toHaveCount(2);
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.empty')).toBeVisible();
    await expect(page.getByTestId('notifications.entry')).toHaveCount(0);
    expect(await mail.to(RETO.email)).toHaveLength(mails);
    await shot('UJ-10.S51', 'Notifications');
    expect(await textOf(page)).not.toMatch(SECRET);

    // Everybody else reads what she read before.
    await sandra.goto('/post');
    await expect(sandra.getByTestId('comm.received')).toContainText('Waldmorgen');
    await sandra.getByTestId('comm.tab.phones').click();
    await expect(sandra.getByTestId('phones.pupil.name')).toHaveText([LEO.name, MAEL.name]);
  });
});
