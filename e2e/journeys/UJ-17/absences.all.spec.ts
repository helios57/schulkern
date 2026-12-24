import { expect, test } from '../../fixtures';
import { reportAbsent } from '../../fixtures/absences';
import { AbsenceHalf } from '../../../frontend/src/gen/schulkern/absences/v1/absences';
import { day, dayWorld, setMarks } from '../../fixtures/daysheet';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.E35, the day sheet and the absences side by side (slice 6C.2; REQ-CUST-ACAD-034, -035, REQ-CUST-OPS-002; boards DaySheet, Absences): it
// needs the features epochs and absences.

test.describe('UJ-17 an absence is no mark, and a mark is no absence', () => {
  test('Leo is reported absent and stays unmarked, Lara is marked and stays off the list of the absences @UJ-17.E35', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await dayWorld(server, page);
    const [andrea, lukas, family] = await Promise.all([newPage(), newPage(), newPage()]);
    await Promise.all([useSession(andrea, 'andrea'), useSession(lukas, 'lukas')]);
    await setMarks(server, w, { andrea, karin: page, lukas });
    await andrea.goto('/modules/daysheet');
    await andrea.getByTestId('ds.epoch').selectOption({ label: 'Epoche 2' });
    await andrea.getByTestId('ds.date').fill('2026-11-02');
    await expect(andrea.getByTestId('ds.absent.none')).toBeVisible();
    await expect(andrea.getByTestId('ds.mark')).toHaveCount(5);
    const marks = await andrea.getByTestId('ds.mark').allTextContents();

    await signIn(family, server, mail, seed.people.mirjam.email);
    await reportAbsent(family, server, {
      firstName: 'Leo',
      first: day('2026-11-02'),
      half: AbsenceHalf.ABSENCE_HALF_MORNING,
      note: '38.8 °C Fieber',
    });

    // Live on the open sheet: Leo is reported absent, no window marks him, and the five marks are what they were.
    const leo = seed.roster.students.find((s) => s.name === 'Leo Keller')!;
    const absent = andrea.getByTestId('ds.absent.item');
    await expect(absent).toHaveCount(1);
    await expect(absent).toContainText('Leo Keller');
    await expect(absent).toContainText(`${leo.class} · Vormittag`);
    await expect(andrea.getByTestId('ds.absent')).not.toContainText(/Krankheit|Fieber/);
    await expect(andrea.getByTestId('ds.mark')).toHaveText(marks);
    await expect(
      andrea.getByTestId('ds.row').filter({ hasText: 'Leo Keller' }).getByTestId('ds.toggle'),
    ).not.toBeChecked();
    await shot('UJ-17.E35', 'DaySheet', andrea);

    await andrea.getByTestId('ds.absent.all').click();
    await expect(andrea).toHaveURL('/absences?day=2026-11-02');
    await expect(andrea.getByTestId('absences.item.title')).toHaveText(['Leo Keller']);
    await expect(andrea.getByTestId('absences.item.when')).toHaveText('Vormittag');
    await shot('UJ-17.E35', 'Absences', andrea);
  });
});
