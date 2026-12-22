import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ModuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { PlanTextServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/plan_texts';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { NORA } from '../../fixtures/enrol-rules';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { type TextWorld, confirmed, textWorld } from '../../fixtures/own-text';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { clickIfNarrow } from '../../fixtures/viewport';
import { showEpoch2, weekCell } from '../../fixtures/week';

// UJ-02.S104, S105, S106, E104 (#426, feature epochs, boards MyWeek, Planner, CoachPlans, TeacherModule, TimeWindows and WeekPlanPdf;
// REQ-CUST-ACAD-086): what Nora works on in her study time, on Thursday in the second window.

const email = (name: string) => seed.roster.staff.find((s) => s.name === name)!.email;
const HISTORY = 'Aufträge für Geschichte 1';
const TALK = 'Vortrag über Wölfe üben';

/** Her study time in a week plan. */
const study = (page: Page) => weekCell(page, 4, 2);

/** The lines of the week plan as a PDF, as one text (a long line is broken). */
const printed = async (page: Page, button: string): Promise<string> =>
  pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId(button).click()))).join(' ');

/** Writes a text into the field of a cell: for every week, or for the week that is shown. */
async function write(cell: ReturnType<typeof study>, text: string, single = false): Promise<void> {
  await cell.getByTestId('ownText.edit').click();
  await cell.getByTestId('ownText.input').fill(text);
  await cell.getByTestId('ownText.single').setChecked(single);
  await cell.getByTestId('ownText.save').click();
  await expect(cell.getByTestId('ownText.form')).toHaveCount(0);
}

const save = (page: Page, server: Server, w: TextWorld, enrolmentId: string, text: string): Promise<string> =>
  withRpc(page, server, (rpc) =>
    firstValueFrom(
      rpc.transport.request(PlanTextServiceDefinition, PlanTextServiceDefinition.methods.savePlanText, {
        idempotencyKey: crypto.randomUUID(),
        studentId: w.nora,
        enrolmentId,
        week: undefined,
        insteadOfWeek: undefined,
        text,
      }),
    ).then(
      () => 'saved',
      (e: { code?: GrpcStatus; message?: string }) => `${GrpcStatus[e.code ?? 0]} ${e.message ?? ''}`,
    ),
  );

test.describe('UJ-02 the own text in the study time', () => {
  test('Nora writes what she works on, also in the confirmed plan; her coach, her mother and the teacher read it, and nobody is told @UJ-02.S104 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await textWorld(server, mail, page, newPage);
    const [lukas, simon] = [await newPage(), await newPage()];
    await useSession(lukas, 'lukas');
    await confirmed(lukas, server, w);
    await server.quiesce();
    const before = [await noticeList(page), await noticeList(w.mirjam), await noticeList(lukas)];

    await lukas.goto(`/coachees?student=${w.nora}&epoch=${w.epochId}`);
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await page.goto('/');
    await showEpoch2(page);
    await expect(study(page).getByTestId('week.cell.title')).toHaveText('Lernzeit');
    // A module that is no study time has no field.
    await expect(weekCell(page, 2, 1).getByTestId('ownText.edit')).toHaveCount(0);
    await write(study(page), HISTORY);
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
    await expect(page.getByTestId('week.state')).toContainText('Bestätigt');
    await shot('UJ-02.S104', 'MyWeek');
    expect(await printed(page, 'week.pdf')).toMatch(/Lernzeit .*Aufträge für ?Geschichte 1/);

    // Live in her coach's open plan, which stays confirmed; he may change it too.
    const cell = lukas.locator('[data-e2e="coach.cell"][data-day="4"][data-window="2"]');
    await expect(cell.getByTestId('ownText.text')).toHaveText(HISTORY);
    await expect(lukas.getByTestId('coach.detail.state')).toHaveText('Bestätigt');
    await write(cell, 'Aufträge für Geschichte 2');
    await shot('UJ-02.S104', 'CoachPlans', lukas);
    await expect(study(page).getByTestId('ownText.text')).toHaveText('Aufträge für Geschichte 2');

    // Her mother reads it, the teacher of the study time sees it beside her name.
    await w.mirjam.goto(`/?student=${w.nora}&epoch=2`);
    await expect(study(w.mirjam).getByTestId('ownText.text')).toHaveText('Aufträge für Geschichte 2');
    await expect(study(w.mirjam).getByTestId('ownText.edit')).toHaveCount(0);
    await signIn(simon, server, mail, email('Simon Hunziker'));
    await simon.goto(`/modules/offering/${w.study}`);
    const row = simon.getByTestId('tm.participant').filter({ hasText: NORA.name });
    await expect(row.getByTestId('tm.participant.text')).toHaveText('Aufträge für Geschichte 2');
    await expect(simon.getByTestId('tm.texts')).toContainText('26.10.–30.10.');
    await shot('UJ-02.S104', 'TeacherModule', simon);

    // In the planner she changes the text of the epoch.
    await page.goto('/plan');
    const planned = page.locator('[data-e2e="plan.cell"][data-day="4"][data-window="2"]');
    await clickIfNarrow(page.getByTestId('plan.day').nth(3));
    await expect(planned.getByTestId('ownText.text')).toHaveText('Aufträge für Geschichte 2');
    await planned.getByTestId('ownText.edit').click();
    await expect(planned.getByTestId('ownText.single')).toHaveCount(0);
    await planned.getByTestId('ownText.input').fill(HISTORY);
    await planned.getByTestId('ownText.save').click();
    await expect(planned.getByTestId('ownText.text')).toHaveText(HISTORY);
    await shot('UJ-02.S104', 'Planner');

    await server.quiesce();
    expect([await noticeList(page), await noticeList(w.mirjam), await noticeList(lukas)]).toEqual(before);
  });

  test('another text for one week: Meine Woche and the PDF show the one of the week that is shown @UJ-02.S105 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await textWorld(server, mail, page, newPage);
    await page.goto('/');
    await showEpoch2(page);
    const week = page.getByTestId('ownText.week');
    await expect(week.locator('option:checked')).toHaveText('26.10.–30.10.');
    await write(study(page), HISTORY);
    await week.selectOption({ label: '09.11.–13.11.' });
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
    await write(study(page), TALK, true);
    await expect(study(page).getByTestId('ownText.text')).toHaveText(TALK);
    await shot('UJ-02.S105', 'MyWeek');
    const talk = await printed(page, 'week.pdf');
    expect(talk).toContain('09.11.–13.11.2026');
    expect(talk).toContain('Vortrag über');
    expect(talk).not.toContain('Geschichte 1');
    await week.selectOption({ label: '16.11.–20.11.' });
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
    expect(await printed(page, 'week.pdf')).toContain('16.11.–20.11.2026');
    // An empty text takes the one of the week back.
    await week.selectOption({ label: '09.11.–13.11.' });
    await study(page).getByTestId('ownText.edit').click();
    await expect(study(page).getByTestId('ownText.single')).toBeChecked();
    await study(page).getByTestId('ownText.input').fill('');
    await study(page).getByTestId('ownText.save').click();
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
    // Without the tick the new text holds for every week, also for the shown one, which had a text of its own.
    await write(study(page), TALK, true);
    await expect(study(page).getByTestId('ownText.text')).toHaveText(TALK);
    await study(page).getByTestId('ownText.edit').click();
    await study(page).getByTestId('ownText.single').uncheck();
    await study(page).getByTestId('ownText.input').fill('Aufträge für Mathematik');
    await study(page).getByTestId('ownText.save').click();
    await expect(study(page).getByTestId('ownText.text')).toHaveText('Aufträge für Mathematik');
    await week.selectOption({ label: '16.11.–20.11.' });
    await expect(study(page).getByTestId('ownText.text')).toHaveText('Aufträge für Mathematik');
  });

  test('the school switches the text on for another Art of the time grid, and off for the study time @UJ-02.S106 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await textWorld(server, mail, page, newPage);
    await page.goto('/');
    await showEpoch2(page);
    await write(study(page), HISTORY);
    await w.office.goto('/settings/time-windows');
    const row = (kind: ModuleKind) => w.office.locator(`[data-e2e="kinds.row"][data-kind="${kind}"]`);
    const guided = row(ModuleKind.MODULE_KIND_GUIDED).getByTestId('kinds.row.ownText');
    const lernzeit = row(ModuleKind.MODULE_KIND_STUDY_TIME).getByTestId('kinds.row.ownText');
    await expect(guided).not.toBeChecked();
    await expect(lernzeit).toBeChecked();
    await guided.click();
    await lernzeit.click();
    await w.office.getByTestId('kinds.save').click();
    await expect(w.office.getByTestId('kinds.note')).toContainText('Gespeichert');
    await shot('UJ-02.S106', 'TimeWindows', w.office);

    // Live on her open page: Werken has the field now, the study time none, and her text is kept for later.
    await expect(weekCell(page, 2, 1).getByTestId('ownText.edit')).toBeVisible();
    await expect(study(page).getByTestId('ownText.text')).toHaveCount(0);
    await write(weekCell(page, 2, 1), 'Vogelhaus fertig bauen');
    await expect(weekCell(page, 2, 1).getByTestId('ownText.text')).toHaveText('Vogelhaus fertig bauen');
    await shot('UJ-02.S106', 'MyWeek');
    await lernzeit.click();
    await w.office.getByTestId('kinds.save').click();
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
  });

  test('only Nora and her coach write: her mother, other teachers and the office neither write nor see more than they may @UJ-02.E104', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await textWorld(server, mail, page, newPage);
    const petra = await newPage();
    await signIn(petra, server, mail, email('Petra Lang'));
    const { study: field, werken } = w.enrolments;
    expect(await save(page, server, w, field, HISTORY)).toBe('saved');
    const denied = 'PERMISSION_DENIED student';
    expect(await save(w.mirjam, server, w, field, 'x')).toBe(denied);
    expect(await save(petra, server, w, field, 'x')).toBe(denied);
    expect(await save(w.office, server, w, field, 'x')).toBe(denied);
    expect(await save(page, server, w, werken, 'x')).toBe('FAILED_PRECONDITION no_text');
    expect(await save(page, server, w, field, 'ä'.repeat(81))).toBe('INVALID_ARGUMENT text');
    // Another teacher looks at Nora's plan without the text.
    await petra.goto(`/coachees?student=${w.nora}&epoch=${w.epochId}`);
    const cell = petra.locator('[data-e2e="coach.cell"][data-day="4"][data-window="2"]');
    await expect(cell.getByTestId('coach.cell.title')).toHaveText('Lernzeit');
    await expect(petra.getByTestId('ownText.text')).toHaveCount(0);
    await expect(petra.getByTestId('ownText.week')).toHaveCount(0);
    await shot('UJ-02.E104', 'CoachPlans', petra);
    // Her input stops at 80 characters.
    await page.goto('/');
    await showEpoch2(page);
    await study(page).getByTestId('ownText.edit').click();
    await study(page).getByTestId('ownText.input').fill('');
    await study(page).getByTestId('ownText.input').pressSequentially('a'.repeat(85));
    await expect(study(page).getByTestId('ownText.input')).toHaveValue('a'.repeat(80));
    await study(page).getByTestId('ownText.cancel').click();
    await expect(study(page).getByTestId('ownText.text')).toHaveText(HISTORY);
    await shot('UJ-02.E104', 'MyWeek');
  });
});
