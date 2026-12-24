import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { signIn, simonEmail, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-03.E15, the absences of a day with only core and `absences` on (slice 6C.2; REQ-CUST-OPS-001; board Absences). The clock stands on
// Monday 2027-01-11, 08:00.

const { mirjam } = seed.people;
const leo = seed.roster.students.find((s) => s.name === 'Leo Keller')!;

test.describe('UJ-03 the absences of a day', () => {
  test('a teacher who neither teaches nor coaches Leo reads why he is absent and changes nothing; the office does @UJ-03.E15 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const family = await newPage();
    await signIn(family, server, mail, mirjam.email);
    await reportAbsent(family, server, {
      firstName: 'Leo',
      first: { year: 2027, month: 1, day: 11 },
      last: { year: 2027, month: 1, day: 12 },
      note: '38.8 °C Fieber',
    });

    await signIn(page, server, mail, simonEmail());
    const told = (await mail.to(simonEmail())).length;
    await page.getByTestId('shell.nav.daily').click();
    await expect(page).toHaveURL('/absences');
    await expect(page.getByTestId('absences.day.title')).toHaveText('Montag, 11. Januar 2027');
    const item = page.getByTestId('absences.item');
    await expect(item.getByTestId('absences.item.title')).toHaveText(['Leo Keller']);
    await expect(item.getByTestId('absences.item.class')).toHaveText(leo.class);
    await expect(item.getByTestId('absences.item.when')).toHaveText('Ganzer Tag · Mo, 11.01.2027 bis Di, 12.01.2027');
    await expect(item.getByTestId('absences.item.why')).toHaveText('Abwesend (Krankheit)');
    await expect(item.getByTestId('absences.item.note')).toHaveText('«38.8 °C Fieber»');
    await expect(item.getByTestId('absences.item.by')).toContainText('Gemeldet von Mirjam Keller, 11.01.2027');
    await expect(item.getByTestId('absences.item.change')).toHaveCount(0);
    await expect(page.getByTestId('absences.day.readOnly')).toBeVisible();
    await shot('UJ-03.E15', 'Absences');

    // Another class holds nobody; the next days follow, over the weekend.
    const other = seed.roster.students.find((s) => s.class !== leo.class)!.class;
    await page.getByTestId('absences.day.class').selectOption({ label: other });
    await expect(page.getByTestId('absences.day.none')).toBeVisible();
    await page.getByTestId('absences.day.class').selectOption({ label: 'Alle Klassen' });
    await page.getByTestId('absences.day.date').fill('15.01.2027');
    await expect(page.getByTestId('absences.day.none')).toBeVisible();
    await page.getByTestId('absences.day.after').click();
    await expect(page.getByTestId('absences.day.title')).toHaveText('Montag, 18. Januar 2027');
    await page.getByTestId('absences.day.today').click();
    await expect(item).toHaveCount(1);

    // The secretary shortens it on the phone's word; the teacher's list follows live.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.goto('/absences');
    await andrea.getByTestId('absences.item.change').click();
    const form = andrea.getByTestId('absences.change.form');
    await form.getByTestId('absences.change.back').click();
    await form.getByTestId('absences.change.day').fill('12.01.2027');
    await shot('UJ-03.E15', 'Absences', andrea);
    await form.getByTestId('absences.change.save').click();
    await expect(andrea.getByTestId('absences.saved')).toHaveText('Leo Keller wird wieder erwartet: Di, 12.01.2027.');
    await expect(item.getByTestId('absences.item.when')).toHaveText('Ganzer Tag');

    // Reading told nobody, and no email holds the reason.
    await server.quiesce();
    expect(await mail.to(simonEmail())).toHaveLength(told);
    for (const m of await mail.to(mirjam.email)) expect(m.subject + m.text).not.toMatch(/Fieber|Krankheit/);
  });
});
