import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { DONE, NOT_DONE, chooseStatus, enter } from '../../fixtures/completions';
import { holzWorld } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { PETRA, newestAudit, noticeCount } from '../../fixtures/weekplans';

// UJ-16.E6, E7: the tab *Abschluss* of an offering (slices 2F.1 and 2F.9, feature epochs, board TeacherModule; REQ-CUST-ACAD-018).
// Lukas Meier teaches Holzwerkstatt II (Tue W4-W5, Werkraum): eleven students hold a place. Every value is saved as he enters it; a
// late entry is normal (no warning, no reason, no badge, no notice); a percent outside 0-100 is not saved while the other values and
// rows are.

const MIRIAM = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;

/** Opens the tab *Abschluss* of the offering. */
async function openCompletions(page: Page, offering: string): Promise<void> {
  await page.goto(`/modules/offering/${offering}`);
  await page.getByTestId('tm.tab.completion').click();
  await expect(page.getByTestId('cmp.panel')).toBeVisible();
}

test.describe('UJ-16 completions', () => {
  test('after the closing week Lukas records the two open completions: no warning, no reason, no badge, no notice, live to another teacher @UJ-16.E6 @phone', async ({
    server,
    mail,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 11);
    await server.clock.set('2026-12-15T09:00:00+01:00');
    await server.quiesce();
    const miriam = await newPage();
    await signIn(miriam, server, mail, MIRIAM.email);

    // Petra Lang, who does not teach it, reads the tab and follows live; she can choose nothing.
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await openCompletions(petra, w.offering);
    await expect(petra.getByTestId('cmp.progress')).toHaveText('0 von 11 eingetragen');
    await expect(petra.getByTestId('cmp.readonly')).toBeVisible();
    await expect(petra.getByTestId('cmp.select').first()).toBeDisabled();

    // In the closing week: nine of eleven, one choice each, saved as chosen.
    await openCompletions(w.lukas, w.offering);
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(11);
    await expect(w.lukas.getByTestId('cmp.closing')).toHaveText('Abschlusswoche 14.12.–18.12.2026');
    for (let i = 0; i < 9; i++) await chooseStatus(rows.nth(i), DONE);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(petra.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(2);

    // After the closing week (2027-01-06): no warning and no reason field, the two open ones are saved like any other entry.
    await server.clock.set('2027-01-06T09:00:00+01:00');
    await server.quiesce();
    // The sessions of three weeks ago are over: Lukas, Petra and Miriam sign in again.
    w.lukas = await newPage();
    await useSession(w.lukas, 'lukas');
    await openCompletions(w.lukas, w.offering);
    const petra2 = await newPage();
    await signIn(petra2, server, mail, PETRA.email);
    await openCompletions(petra2, w.offering);
    await expect(petra2.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    const miriam2 = await newPage();
    await signIn(miriam2, server, mail, MIRIAM.email);
    const late = { miriam: await noticeCount(miriam2, server), lukas: await noticeCount(w.lukas, server) };
    await expect(w.lukas.getByTestId('cmp.banner')).toHaveCount(0);
    await expect(w.lukas.getByTestId('cmp.reason')).toHaveCount(0);
    const open = w.lukas
      .getByTestId('cmp.row')
      .filter({ has: w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' }) });
    await expect(open).toHaveCount(2);
    for (const i of [1, 0]) await chooseStatus(open.nth(i), DONE);
    await shot('UJ-16.E6', 'TeacherModule', w.lukas);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(0);
    // Petra's tab, open since before the save, follows without a reload; nobody has a badge.
    await expect(petra2.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await expect(petra2.getByTestId('cmp.late')).toHaveCount(0);
    await expect(w.lukas.getByTestId('cmp.late')).toHaveCount(0);
    // The entries tell nobody themselves, and no audit row calls them an exception.
    await server.quiesce();
    expect(await noticeCount(miriam2, server)).toBe(late.miriam);
    expect(await noticeCount(w.lukas, server)).toBe(late.lukas);
    expect(await newestAudit(w.office)).not.toContain('nach der Abschlusswoche');
  });

  test('120 in Tests % is a field error: the status, the other values and the other rows stay saved, this value is not @UJ-16.E7', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 3);
    await server.clock.set('2026-12-15T09:00:00+01:00');
    await server.quiesce();
    await openCompletions(w.lukas, w.offering);
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(3);
    await chooseStatus(rows.nth(0), DONE);
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await enter(rows.nth(0).getByTestId('cmp.tasks'), '90');
    await expect(rows.nth(0).getByTestId('cmp.row.saved')).toBeVisible();
    await enter(rows.nth(0).getByTestId('cmp.tests'), '120');
    await chooseStatus(rows.nth(1), DONE);
    await chooseStatus(rows.nth(2), NOT_DONE);
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('3 von 3 eingetragen');
    await expect(rows.nth(0).getByText('Nur 0 bis 100.')).toBeVisible();
    await expect(rows.nth(0).getByTestId('cmp.row.saved')).toHaveCount(0);
    await expect(rows.nth(0).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(rows.nth(1).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(rows.nth(2).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await shot('UJ-16.E7', 'TeacherModule', w.lukas);

    // Reloaded: the 90 % and the status are saved, the 120 is not.
    await openCompletions(w.lukas, w.offering);
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await expect(rows.nth(0).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(rows.nth(0).getByTestId('cmp.tasks')).toHaveValue('90');
    await expect(rows.nth(0).getByTestId('cmp.tests')).toHaveValue('');

    // Corrected, it is saved too.
    await enter(rows.nth(0).getByTestId('cmp.tests'), '80');
    await expect(rows.nth(0).getByTestId('cmp.row.saved')).toBeVisible();
    await openCompletions(w.lukas, w.offering);
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await expect(rows.nth(0).getByTestId('cmp.tests')).toHaveValue('80');
  });
});
