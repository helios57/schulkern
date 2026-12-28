import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { choreList, duty, EACH_DAY, FINN, MARTIN, openChores, PETRA } from '../../fixtures/chores';
import { pdfText } from '../../fixtures/exports';
import type { Server } from '../../fixtures/harness';
import { download } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';

// UJ-19.S62 to S65: the chores a level gives each day, with counting, what a skipped one brings, the papers and what a child sees (issue 520;
// REQ-CUST-OPS-040, -042 to -044; board ChoreList). The day is Monday 2027-01-11.

const LEVEL = 'Orientierungsschule';
const LIST = [
  { name: 'Oben', seats: 2 },
  { name: 'Küche', seats: 1, extra: true },
];

const pupil = (page: Page, name: string) => page.getByTestId('chores.pupil').filter({ hasText: name });

/** Petra Lang opens the list of the level. */
async function petraOpens(page: Page, server: Server, mail: Mail): Promise<void> {
  await signIn(page, server, mail, PETRA.email);
  await openChores(page);
  await page.getByTestId('chores.level').selectOption({ label: LEVEL });
  await expect(page.getByTestId('chores.duty')).toHaveCount(2);
}

async function give(page: Page, chore: string, child: RegExp, shown: string): Promise<void> {
  const box = duty(page, chore).getByTestId('chores.give');
  await box.selectOption(await box.locator('option', { hasText: child }).first().getAttribute('value'));
  await expect(duty(page, chore).getByTestId('chores.doer').filter({ hasText: shown })).toBeVisible();
}

test.describe('UJ-19 the chores of the day', () => {
  test('Petra gives the chores of Monday, and on Tuesday whoever had none comes first @UJ-19.S62 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await choreList(karin, server, LEVEL, EACH_DAY, LIST);
    await petraOpens(page, server, mail);
    await give(page, 'Oben', /^Finn Gerber/, 'Finn G.');
    await expect(duty(page, 'Oben').getByTestId('chores.free')).toHaveText('1 frei');
    await expect(duty(page, 'Küche').getByTestId('chores.free')).toHaveText('1 frei');
    await expect(pupil(page, 'Finn Gerber').getByTestId('chores.count')).toHaveText('0 Ämtli');
    await expect(pupil(page, 'Finn Gerber')).toContainText('heute: Oben');
    await expect(
      duty(page, 'Küche')
        .getByTestId('chores.give')
        .locator('option', { hasText: /^Finn Gerber/ }),
    ).toContainText('heute: Oben');
    await shot('UJ-19.S62', 'ChoreList');

    await server.clock.set('2027-01-12T08:30:00+01:00');
    await signIn(page, server, mail, PETRA.email);
    await openChores(page);
    await expect(page.getByTestId('chores.day.title')).toHaveText('Dienstag, 12. Januar 2027');
    const last = page.getByTestId('chores.pupil').last();
    await expect(last).toContainText('Finn Gerber');
    await expect(last).toContainText('Oben 1');
    await expect(last.getByTestId('chores.count')).toHaveText('1 Ämtli');
    await expect(page.getByTestId('chores.count').first()).toHaveText('0 Ämtli');
    await page.getByTestId('chores.view.week').click();
    await expect(page.getByTestId('chores.week.day')).toHaveCount(5);
    await expect(page.getByTestId('chores.week.day').first()).toContainText('Finn G.');
    await shot('UJ-19.S62', 'ChoreList');
  });

  test('Finn skipped: the same chore again and the extra one on top, which does not count @UJ-19.S63 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await choreList(karin, server, LEVEL, EACH_DAY, LIST);
    await petraOpens(page, server, mail);
    await give(page, 'Oben', /^Finn Gerber/, 'Finn G.');

    await server.clock.set('2027-01-12T08:30:00+01:00');
    await signIn(page, server, mail, PETRA.email);
    await openChores(page);
    await page.getByTestId('chores.day.before').click();
    await expect(page.getByTestId('chores.day.title')).toHaveText('Montag, 11. Januar 2027');
    const monday = duty(page, 'Oben').getByTestId('chores.doer').filter({ hasText: 'Finn G.' });
    // Nobody has said anything: it counts as done.
    await expect(monday.getByTestId('chores.done')).toHaveAttribute('aria-pressed', 'true');
    await monday.getByTestId('chores.skipped').click();
    await expect(monday.getByTestId('chores.skipped')).toHaveAttribute('aria-pressed', 'true');
    await expect(pupil(page, 'Finn Gerber').getByTestId('chores.count')).toHaveText('0 Ämtli');
    await page.getByTestId('chores.day.after').click();
    await expect(page.getByTestId('chores.day.title')).toHaveText('Dienstag, 12. Januar 2027');
    const [oben, kueche] = ['Oben', 'Küche'].map((c) => duty(page, c).getByTestId('chores.doer'));
    await expect(oben!).toContainText('Vorschlag');
    await expect(kueche!).toContainText('Vorschlag');
    await expect(kueche!).toContainText('Zusatz');
    await shot('UJ-19.S63', 'ChoreList');
    for (const x of [oben!, kueche!]) {
      await x.getByTestId('chores.confirm').click();
      await expect(x).not.toContainText('Vorschlag');
      await expect(x).toContainText('Finn G.');
    }

    await server.clock.set('2027-01-13T08:30:00+01:00');
    await signIn(page, server, mail, PETRA.email);
    await openChores(page);
    await expect(page.getByTestId('chores.day.title')).toHaveText('Mittwoch, 13. Januar 2027');
    await expect(pupil(page, 'Finn Gerber').getByTestId('chores.count')).toHaveText('1 Ämtli');
    await expect(page.getByTestId('chores.confirm')).toHaveCount(0);
    await shot('UJ-19.S63', 'ChoreList');
  });

  test('Petra loads the week, the list of the day and the overview as PDF @UJ-19.S64 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await choreList(karin, server, LEVEL, EACH_DAY, LIST);
    await petraOpens(page, server, mail);
    await give(page, 'Oben', /^Finn Gerber/, 'Finn G.');
    await page.getByTestId('chores.view.print').click();
    await expect(page.getByTestId('chores.print')).toContainText('so viele Buchstaben des Nachnamens, wie es');
    await expect(page.getByTestId('chores.print')).toContainText(
      'Was gezählt oder geschwänzt wurde, steht nie darauf.',
    );
    for (const [paper, columns, has] of [
      [1, 0, 'Mo 11.01.'],
      [2, 2, 'Notizen'],
      [3, 0, 'Oben'],
    ] as const) {
      await page.getByTestId(`chores.paper.${paper}`).check();
      await page.getByTestId('chores.columns').selectOption(String(columns));
      if (paper === 2) await shot('UJ-19.S64', 'ChoreList');
      const file = await download(page, 'chores.pdf');
      expect(file.name).toMatch(/\.pdf$/);
      const text = pdfText(file.data);
      expect(text).toContain('Finn G.');
      expect(text).toContain(has);
      expect(text).not.toContain('Gerber');
    }
  });

  test('Finn sees his chore and no other, his father only once the level shows it @UJ-19.S65 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const [karin, petra, father] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await choreList(karin, server, LEVEL, EACH_DAY, LIST);
    await petraOpens(petra, server, mail);
    await give(petra, 'Oben', /^Finn Gerber/, 'Finn G.');
    await give(petra, 'Küche', /^Lara Wenger/, 'Lara W.');

    await signIn(page, server, mail, FINN.email);
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/chores/mine');
    await expect(page.getByTestId('chores.mine')).toHaveCount(1);
    const item = page.getByTestId('chores.mine.item');
    await expect(item).toHaveCount(1);
    await expect(item).toContainText('Oben');
    await expect(item).toContainText('Montag, 11.01.2027');
    await expect(page.getByRole('main')).not.toContainText(/Lara|Küche|gemacht|geschwänzt/i);
    await shot('UJ-19.S65', 'ChoreList');

    await signIn(father, server, mail, MARTIN.email);
    await expect(father.getByTestId('shell.nav.start')).toBeVisible();
    await expect(father.getByTestId('shell.nav.daily')).toHaveCount(0);
    await karin.goto('/settings/chores');
    const level = karin.getByRole('region', { name: LEVEL, exact: true });
    await level.getByTestId('chores.rules.edit').click();
    await karin.getByTestId('chores.rules.parents').check();
    await karin.getByTestId('chores.rules.save').click();
    await expect(level.getByTestId('chores.rules.line')).toContainText('Eltern informiert');
    await father.reload();
    await father.getByTestId('shell.nav.daily').click();
    await expect(father.getByTestId('chores.mine.item')).toContainText('Oben');
    await shot('UJ-19.S65', 'ChoreList', father);
  });
});
