import { expect, test } from '../../fixtures';
import { changeWeek } from '../../fixtures/attendance';
import { withRpc } from '../../fixtures/catalog';
import { pdfLines, pdfPages } from '../../fixtures/exports';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { childId, download } from '../../fixtures/lists';
import { adultEats, childrenAt, childrenEat, lunchEveryDay } from '../../fixtures/lunch-list';
import { SITES } from '../../fixtures/meals';
import { seed } from '../../fixtures/seed';

// UJ-03.S88 (slice 7B.7; REQ-CUST-OPS-021): the lunch as it is registered, per weekday and level, on the page and on paper. It needs the features meals and
// schedules. Boards LunchList and LunchWeekPdf.

const HERE = childrenAt(SITES.lernwil).length;

test('Karin reads the week of Lernwil by level, prints it, and Lukas has it on his phone @UJ-03.S88 @phone', async ({
  page: karin,
  server,
  mail,
  newPage,
  shot,
}) => {
  await server.clock.set('2027-01-11T10:00:00+01:00');
  const [andrea, lukas, family] = [await newPage(), await newPage(), await newPage()];
  await useSession(karin, 'karin');
  const sites = await lunchEveryDay(karin, server);
  await useSession(andrea, 'andrea');
  await childrenEat(andrea, server, [
    { name: 'Emma Vogel', weekdays: [2, 4] },
    { name: 'Ben Kaufmann', weekdays: [2] },
    { name: 'Jonas Flury', weekdays: [2] },
    { name: 'Leo Keller', weekdays: [2] },
  ]);
  await adultEats(andrea, server, seed.people.lukas.name, [2, 4], sites[SITES.lernwil]!);
  await adultEats(andrea, server, 'Petra Lang', [2], sites[SITES.lernwil]!);
  // Dario Zaugg goes home at noon, except on Tuesday.
  const dario = await withRpc(karin, server, (rpc) => childId(rpc, 'Dario Zaugg'));
  await changeWeek({ guardian: family, admin: karin }, server, mail, 'simone.zaugg@example.ch', {
    studentId: dario,
    halfDays: '1111101000',
    middays: '00000',
    from: { year: 2027, month: 1, day: 12 },
  });

  await server.clock.set('2027-01-12T10:00:00+01:00');
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(karin, server, mail, seed.people.karin.email);
  await karin.goto('/lunch');
  const days = karin.getByTestId('lunch.day');
  await expect(days).toHaveCount(5);
  await karin.getByTestId('lists.filter.site').selectOption({ label: SITES.lernwil });
  await expect(karin.getByTestId('lunch.title')).toHaveText('Anmeldungen Mittagessen Lernwil');
  const tuesday = days.nth(1);
  await expect(tuesday.getByRole('heading', { level: 2 })).toHaveText('Dienstag, 12.01.2027');
  await expect(tuesday.getByTestId('lunch.total')).toHaveText('5 Portionen');
  await expect(tuesday.getByTestId('lunch.group').locator('h3')).toHaveText([
    'Primarschule (2)',
    'Orientierungsschule (1)',
    'Betreuungsteam (2)',
  ]);
  // First name and initial, by first name; Leo eats at the other site.
  await expect(tuesday.getByTestId('lunch.person')).toHaveText([
    'Ben K.',
    'Emma V.',
    'Jonas F.',
    'Lukas M.',
    'Petra L.',
  ]);
  await expect(tuesday.getByTestId('lunch.own').locator('h3')).toHaveText(`Eigenes Essen (${HERE - 3})`);
  await expect(tuesday.getByTestId('lunch.own')).toContainText('Dario Z.');
  const thursday = days.nth(3);
  await expect(thursday.getByTestId('lunch.total')).toHaveText('2 Portionen');
  await expect(thursday.getByTestId('lunch.own').locator('h3')).toHaveText(`Eigenes Essen (${HERE - 2})`);
  await expect(thursday.getByTestId('lunch.own')).not.toContainText('Dario Z.');
  await expect(days.nth(0).getByTestId('lunch.none')).toHaveText('An diesem Tag ist niemand angemeldet.');
  await shot('UJ-03.S88', 'LunchList');

  const file = await download(karin, 'lunch.pdf');
  expect(file.name).toBe('mittagessen-lernwil-2027-01-11.pdf');
  expect(pdfPages(file.data)).toBeGreaterThan(0);
  const lines = pdfLines(file.data);
  for (const text of [
    'Anmeldungen Mittagessen Lernwil',
    '5 Portionen',
    'Primarschule (2)',
    'Betreuungsteam (2)',
    `Eigenes Essen (${HERE - 3})`,
    'Emma V.',
  ])
    expect(lines).toContain(text);
  expect(lines.join('\n')).toContain('Woche vom 11.01.2027');
  // Ben's consented tag stands nowhere on it.
  expect(lines.join('\n')).not.toMatch(/Milch|vegetarisch/i);
  await shot('UJ-03.S88', 'LunchWeekPdf');

  // The next time her page opens on Lernwil.
  await expect(karin.getByTestId('lunch.days')).toHaveAttribute('data-kept', `${sites[SITES.lernwil]!} `);
  await karin.reload();
  await expect(karin.getByTestId('lunch.title')).toHaveText('Anmeldungen Mittagessen Lernwil');

  // A teacher has the same week in his daily area, without hints; the kitchen in its menu.
  storedFactor(server, 'lukas', seed.people.lukas.email);
  await signIn(lukas, server, mail, seed.people.lukas.email);
  await lukas.goto('/visits');
  await lukas.getByTestId('daily.tab-lunch').click();
  // It opens with his own site and level, like his other lists.
  await expect(lukas.getByTestId('lunch.title')).toHaveText(`Anmeldungen Mittagessen ${SITES.spielhausen}`);
  await lukas.getByTestId('lists.filter.site').selectOption({ label: 'Alle Standorte' });
  // The children of his level, and beside the number that it is everybody's.
  await expect(lukas.getByTestId('lunch.day').nth(1).getByTestId('lunch.total')).toHaveText(
    '6 Portionen (ganze Schule)',
  );
  await expect(lukas.getByTestId('lunch.tag')).toHaveCount(0);
  await shot('UJ-03.S88', 'LunchList', lukas);

  // A family has no lunch list.
  await signInByLink(family, server, mail, 'simone.zaugg@example.ch');
  await family.goto('/lunch');
  await expect(family).toHaveURL('/');
  await expect(family.getByTestId('shell.nav.start')).toBeVisible();
  await expect(family.getByTestId('lunch.days')).toHaveCount(0);
});
