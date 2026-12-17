import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { holzWorld } from '../../fixtures/exports';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { PETRA, newestAudit, noticeCount } from '../../fixtures/weekplans';

// UJ-16.E6, E7: the tab *Abschluss* of an offering (slice 2F.1, feature epochs, board TeacherModule; REQ-CUST-ACAD-018,
// REQ-CUST-GOV-021). Lukas Meier teaches Holzwerkstatt II (Tue W4-W5, Werkraum): eleven students hold a place. He records who
// completed it; a percent outside 0-100 is not saved while the other rows are; after the closing week he needs a reason.

const MIRIAM = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;

/** Opens the tab *Abschluss* of the offering. */
async function openCompletions(page: Page, offering: string): Promise<void> {
  await page.goto(`/modules/offering/${offering}`);
  await page.getByTestId('tm.tab.completion').click();
  await expect(page.getByTestId('cmp.panel')).toBeVisible();
}

test.describe('UJ-16 completions', () => {
  test('after the closing week Lukas records the two open completions with a reason: badge, audit row, notices, live to another teacher @UJ-16.E6 @phone', async ({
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

    // Petra Lang, who does not teach it, reads the tab and follows live.
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await openCompletions(petra, w.offering);
    await expect(petra.getByTestId('cmp.progress')).toHaveText('0 von 11 eingetragen');
    await expect(petra.getByTestId('cmp.readonly')).toBeVisible();
    await expect(petra.getByTestId('cmp.save')).toHaveCount(0);

    // In the closing week: nine of eleven, one click each.
    await openCompletions(w.lukas, w.offering);
    const rows = w.lukas.getByTestId('cmp.row');
    await expect(rows).toHaveCount(11);
    await expect(w.lukas.getByTestId('cmp.closing')).toHaveText('Abschlusswoche 14.12.–18.12.2026');
    await expect(w.lukas.getByTestId('cmp.banner')).toHaveCount(0);
    const before = { miriam: await noticeCount(miriam, server), lukas: await noticeCount(w.lukas, server) };
    const names: string[] = [];
    for (let i = 0; i < 9; i++) {
      names.push((await rows.nth(i).getByTestId('cmp.name').textContent())!.trim());
      await rows.nth(i).getByTestId('cmp.yes').click();
    }
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Änderungen noch nicht gespeichert.');
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');
    await expect(petra.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(2);
    // The coach of the students is told for each of them, Lukas, who recorded them, is not.
    await server.quiesce();
    const hers = names.filter((n) => seed.roster.students.find((s) => s.name === n)?.coach === 'Miriam Hofer').length;
    expect(hers).toBeGreaterThan(0);
    expect(await noticeCount(miriam, server)).toBe(before.miriam + hers);
    expect(await noticeCount(w.lukas, server)).toBe(before.lukas);

    // After the closing week (2027-01-06): the warning, the reason, the two open ones.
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
    await expect(w.lukas.getByTestId('cmp.banner')).toContainText('Die Abschlusswoche ist vorbei (14.12.–18.12.2026).');
    const open = w.lukas
      .getByTestId('cmp.row')
      .filter({ has: w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' }) });
    await expect(open).toHaveCount(2);
    const lateNames: string[] = [];
    for (const i of [1, 0]) {
      lateNames.push((await open.nth(i).getByTestId('cmp.name').textContent())!.trim());
      await open.nth(i).getByTestId('cmp.yes').click();
    }
    await shot('UJ-16.E6', 'TeacherModule', w.lukas);
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByText('Ohne Begründung bleibt der Abschluss ungespeichert.')).toBeVisible();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('9 von 11 eingetragen');
    await w.lukas.getByTestId('cmp.reason').fill('Lernkontrolle krankheitshalber nachgeholt');
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await expect(w.lukas.getByTestId('cmp.late')).toHaveCount(2);
    await expect(w.lukas.getByTestId('cmp.state').filter({ hasText: 'Offen' })).toHaveCount(0);
    // Petra's tab, open since before the save, follows without a reload.
    await expect(petra2.getByTestId('cmp.progress')).toHaveText('11 von 11 eingetragen');
    await expect(petra2.getByTestId('cmp.late')).toHaveCount(2);
    // Each late completion tells the coach of the student; Lukas, who recorded them, is not told.
    await server.quiesce();
    const lateHers = lateNames.filter(
      (n) => seed.roster.students.find((st) => st.name === n)?.coach === 'Miriam Hofer',
    ).length;
    expect(await noticeCount(miriam2, server)).toBe(late.miriam + lateHers);
    expect(await noticeCount(w.lukas, server)).toBe(late.lukas);

    // The audit trail holds the exception with its reason.
    const audit = await newestAudit(w.office);
    expect(audit).toContain('nach der Abschlusswoche');
    expect(audit).toContain('Lernkontrolle krankheitshalber nachgeholt');
  });

  test('120 in Tests % is a field error: the other rows are saved, this one is not @UJ-16.E7', async ({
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
    await rows.nth(0).getByTestId('cmp.yes').click();
    await rows.nth(0).getByTestId('cmp.sheet').click();
    await rows.nth(0).getByTestId('cmp.tests').fill('120');
    await rows.nth(1).getByTestId('cmp.yes').click();
    await rows.nth(2).getByTestId('cmp.no').click();
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('2 von 3 eingetragen');
    await expect(rows.nth(0).getByTestId('cmp.state')).toHaveText('Offen');
    await expect(rows.nth(0).getByText('Nur 0 bis 100.')).toBeVisible();
    await expect(rows.nth(1).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(rows.nth(2).getByTestId('cmp.state')).toHaveText('Nicht abgeschlossen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Änderungen noch nicht gespeichert.');
    await shot('UJ-16.E7', 'TeacherModule', w.lukas);

    // Corrected, it is saved too.
    await rows.nth(0).getByTestId('cmp.tests').fill('80');
    await w.lukas.getByTestId('cmp.save').click();
    await expect(w.lukas.getByTestId('cmp.progress')).toHaveText('3 von 3 eingetragen');
    await expect(rows.nth(0).getByTestId('cmp.state')).toHaveText('Abgeschlossen');
    await expect(w.lukas.getByTestId('cmp.status')).toHaveText('Gespeichert.');
  });
});
