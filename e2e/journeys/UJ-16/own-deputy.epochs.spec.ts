import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { APPOINT_DAY, PETRA } from '../../fixtures/deputy';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-16.S95, S96 (issue #519, feature epochs, boards CoachPlans, Classes, MyWeek, Notifications; REQ-CUST-GOV-030): a coach enters her own deputy
// under Coachees, and the office one for a single coachee whose family is told.

const DURING = '2026-11-03T09:00:00+01:00';
const TEXT = 'Petra Lang vertritt Lukas Meier im Coaching vom 02.11. bis 04.11.2026.';
const deputy = (page: Page, id: string) => page.getByTestId(`people.classes.deputy.${id}`);

async function to(server: Server, at: string): Promise<void> {
  await server.clock.set(at);
  await server.quiesce();
}

async function fill(page: Page, first: string, last: string): Promise<void> {
  await deputy(page, 'add').click();
  await deputy(page, 'who').selectOption({ label: 'Petra Lang' });
  await deputy(page, 'first').fill(first);
  await deputy(page, 'last').fill(last);
}

/** How many of the notices of the page say something about the deputy. */
async function deputyNotices(page: Page) {
  await page.goto('/notifications');
  await expect(page.getByTestId('notifications.title')).toBeVisible();
  return page.getByTestId('notifications.entry').filter({ hasText: 'Lukas Meier' }).filter({ hasText: 'Petra Lang' });
}

test.describe('UJ-16 a coach and her deputy', () => {
  test('Lukas enters Petra for three days and ends it; the families hear nothing @UJ-16.S95 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await to(server, APPOINT_DAY);
    await useSession(page, 'lukas');
    await page.goto('/coachees');
    await expect(page.getByTestId('coach.ownDeputies')).toBeVisible();
    await fill(page, '02.11.2026', '04.11.2026');
    await expect(deputy(page, 'all')).toBeChecked();
    await expect(deputy(page, 'families')).not.toBeChecked();
    await expect(deputy(page, 'form')).toContainText(
      'Die Stellvertretung und die Schulleitung werden informiert, die Familien nicht.',
    );
    await shot('UJ-16.S95', 'CoachPlans');
    await deputy(page, 'save').click();
    await expect(deputy(page, 'line')).toHaveText('Stellvertretung: Petra Lang · 02.11.–04.11.2026');

    await to(server, DURING);
    const [petra, karin, mirjam] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await signIn(petra, server, mail, PETRA.email);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    for (const told of [petra, karin]) await expect(await deputyNotices(told)).toContainText([TEXT]);
    await shot('UJ-16.S95', 'Notifications', petra);
    await expect(await deputyNotices(mirjam)).toHaveCount(0);
    await mirjam.goto('/');
    await expect(mirjam.getByTestId('week.kid.coach')).toHaveText('Lukas Meier');
    await expect(mirjam.getByTestId('week.kid.deputy')).toHaveCount(0);
    await shot('UJ-16.S95', 'MyWeek', mirjam);

    await petra.goto('/coachees');
    await expect(petra.getByTestId('coach.deputy').getByTestId('coach.row')).toHaveCount(10);
    await deputy(page, 'remove').click();
    await expect(deputy(page, 'confirm')).toContainText('Stellvertretung von Petra Lang beenden?');
    await deputy(page, 'confirm.yes').click();
    await expect(deputy(page, 'row')).toHaveCount(0);
    await expect(petra.getByTestId('coach.deputy')).toHaveCount(0);
    for (const told of [petra, karin]) await expect(await deputyNotices(told)).toHaveCount(2);
  });

  test('Karin enters Petra for Leo alone and tells his family: his mother reads it at Leo, not at Norah @UJ-16.S96 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await to(server, APPOINT_DAY);
    await useSession(page, 'karin');
    await page.goto('/people/classes');
    await page.getByTestId('people.classes.coach').filter({ hasText: 'Lukas Meier' }).click();
    await fill(page, '02.11.2026', '27.11.2026');
    await deputy(page, 'some').check();
    await deputy(page, 'save').click();
    await expect(deputy(page, 'error')).toHaveText('Bitte mindestens einen Coachee wählen.');
    await page.getByLabel('Leo Keller', { exact: true }).and(deputy(page, 'coachee')).check();
    await deputy(page, 'families').check();
    await shot('UJ-16.S96', 'Classes');
    await deputy(page, 'save').click();
    await expect(deputy(page, 'line')).toHaveText(
      'Stellvertretung: Petra Lang · 02.11.–27.11.2026 · für einen Coachee',
    );

    await to(server, DURING);
    const [petra, mirjam] = [await newPage(), await newPage()];
    await signIn(petra, server, mail, PETRA.email);
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    await expect(await deputyNotices(mirjam)).toHaveText([
      /Vom 02\.11\. bis 27\.11\.2026 vertritt Petra Lang Lukas Meier als Coach von Leo\./,
    ]);
    const child = (name: string) => mirjam.getByTestId('week.child').filter({ hasText: name });
    await mirjam.goto('/');
    await child('Leo').click();
    await expect(mirjam.getByTestId('week.kid.deputy')).toHaveText('Stellvertretung bis 27.11.2026: Petra Lang');
    await shot('UJ-16.S96', 'MyWeek', mirjam);
    await child('Norah').click();
    await expect(mirjam.getByTestId('week.kid')).toContainText('Norah');
    await expect(mirjam.getByTestId('week.kid.deputy')).toHaveCount(0);
    await petra.goto('/coachees');
    await expect(petra.getByTestId('coach.deputy').getByTestId('coach.row')).toHaveText([/Leo Keller/]);
    await shot('UJ-16.S96', 'CoachPlans', petra);
  });
});
