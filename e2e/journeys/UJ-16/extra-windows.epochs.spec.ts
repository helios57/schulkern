import { expect, test } from '../../fixtures';
import { saveCoaching } from '../../fixtures/coaching';
import { PETRA } from '../../fixtures/deputy';
import { bytesOf, downloadOf, pdfLines, pdfText } from '../../fixtures/exports';
import { LATE_GRID, LEO, extraCell, extraWorld, framed } from '../../fixtures/extra-windows';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { enrolFor } from '../../fixtures/week';
import { coachCell } from '../../fixtures/weekplans';

// UJ-16.S70, S71 (#215, #214, feature epochs, board CoachPlans; REQ-CUST-ACAD-064, REQ-CUST-ACAD-054): the coach and every other teacher see the
// extra windows of a student's week: Kochen of another grid, and a coaching appointment at an own time as soon as it is saved.

test.describe('UJ-16 extra windows', () => {
  test('Lukas sees Kochen in an extra window of Leo’s plan and adds a coaching in another gap; Petra reads the same @UJ-16.S70 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      await enrolFor(admin, w.leo, w.offerings.Kochen);
      await saveCoaching(admin, {
        gridId: w.ownGrid,
        enabled: true,
        windowIds: [],
        maxPerWeek: 0,
        notifyGuardians: false,
        ownWindows: [],
        colour: 0,
      });
    } finally {
      admin.close();
    }
    const plan = `/coachees?student=${w.leo}&epoch=${w.epochId}`;
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(plan);
    await expect(lukas.getByTestId('coach.detail.name')).toHaveText(LEO.name);
    const kochen = extraCell(lukas, 'coach.cell', 2);
    await expect(kochen).toContainText('12:00–13:15');
    await expect(kochen.getByTestId('coach.cell.title')).toHaveText('Kochen');
    await expect(lukas.locator('[data-e2e="coach.cell"][data-window="extra"]')).toHaveCount(1);

    // He enters a coaching on Thursday 12:15–12:45: its window comes without a reload.
    await lukas.getByTestId('coaching.add').click();
    await lukas.getByTestId('coaching.form.weekday').selectOption({ label: 'Donnerstag' });
    await lukas.getByTestId('coaching.form.window').selectOption({ label: 'Eigene Zeit' });
    await lukas.getByTestId('coaching.form.start').fill('12:15');
    await lukas.getByTestId('coaching.form.end').fill('12:45');
    await lukas.getByTestId('coaching.form.first').fill('2027-01-07');
    await lukas.getByTestId('coaching.form.save').click();
    const coaching = extraCell(lukas, 'coach.cell', 4);
    await expect(coaching.getByTestId('coaching.card')).toHaveText('Coaching · Lukas Meier · Do 12:15–12:45');
    await expect(coaching.locator('.sk-pl-time')).toContainText('12:15–12:45');
    await expect(lukas.getByTestId('coaching.unplaced')).toHaveCount(0);
    await expect(lukas.getByTestId('coach.cell.free')).toHaveCount(15);
    await shot('UJ-16.S70', 'CoachPlans', lukas);

    // Petra Lang, who is not Leo's coach, reads the same two windows without actions.
    const petra = await newPage();
    // Her notices of the set-up have gone out before she asks for a sign-in link.
    await server.quiesce();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto(plan);
    await expect(petra.getByTestId('coach.detail.name')).toHaveText(LEO.name);
    await expect(extraCell(petra, 'coach.cell', 2).getByTestId('coach.cell.title')).toHaveText('Kochen');
    await expect(extraCell(petra, 'coach.cell', 4).getByTestId('coaching.card')).toHaveCount(1);
    await expect(petra.getByTestId('coaching.add')).toHaveCount(0);
    await shot('UJ-16.S70', 'CoachPlans', petra);
  });

  test('Lukas sees Kochen and Fotografie of another grid framed and named in Leo’s plan and in the PDF, Werken not @UJ-16.S71 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await extraWorld(server, mail, newPage);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      for (const id of Object.values(w.offerings)) await enrolFor(admin, w.leo, id);
    } finally {
      admin.close();
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/coachees?student=${w.leo}&epoch=${w.epochId}`);
    const kochen = extraCell(lukas, 'coach.cell', 2).getByTestId('coach.cell.slot');
    await expect(kochen.getByTestId('coach.cell.grid')).toHaveText(LATE_GRID.name);
    await framed(kochen, true);
    const block = lukas.getByTestId('nofixed.item');
    await expect(block.getByTestId('nofixed.title')).toHaveText(['Fotografie']);
    await expect(block.getByTestId('nofixed.grid')).toHaveText(LATE_GRID.name);
    await framed(block, true);
    const werken = coachCell(lukas, 2, 1).getByTestId('coach.cell.slot');
    await expect(werken.getByTestId('coach.cell.title')).toHaveText('Werken');
    await expect(werken.getByTestId('coach.cell.grid')).toHaveCount(0);
    await framed(werken, false);
    await shot('UJ-16.S71', 'CoachPlans', lukas);

    // The PDF: one frame in a colour, the name of the grid on Kochen and with Fotografie under the grid.
    const file = await bytesOf(await downloadOf(lukas, () => lukas.getByTestId('coach.week.pdf').click()));
    const frames = pdfText(file).match(/[\d.]+ [\d.]+ [\d.]+ RG 1\.5 w/g);
    expect(frames).toHaveLength(1);
    const lines = pdfLines(file);
    expect(lines.filter((l) => l === LATE_GRID.name)).toHaveLength(1);
    expect(lines.find((l) => l.startsWith('• Fotografie'))).toContain(LATE_GRID.name);
    expect(lines.indexOf('Ohne feste Zeit')).toBeGreaterThan(lines.indexOf('Kochen'));
  });
});
