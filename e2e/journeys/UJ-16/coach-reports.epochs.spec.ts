import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { JONAS, NORA } from '../../fixtures/coach';
import { withRpc } from '../../fixtures/catalog';
import { setDeputy, staffId } from '../../fixtures/deputy';
import { ABORTED, PERMISSION_DENIED, onTheDay, signedIn } from '../../fixtures/evaluation';
import { storedFactor, useSession } from '../../fixtures/login';
import { noraNow, reportWorld, setRemark } from '../../fixtures/reports';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';
import { PETRA } from '../../fixtures/weekplans';

// UJ-16.S15, S16, S19, S20, S76, E9 (slice 2G.3, feature epochs, boards CoachReports, Reports and Dashboard; REQ-CUST-ACAD-019): the
// statistics of a coach for an epoch and the school year, the remark on a coachee's report, a deputy and the school admin. Lukas Meier
// coaches ten children; Norah's Epoch 2 is that of UJ-02.S8, Jonas holds 14.5 WS without completions.

const REMARK = 'Rechtschreibung in Epoche 3 nachholen';
const first = NORA.name.split(' ')[0]!;
const TOLD_NORA = 'Zu deiner Auswertung der Epoche 2 gibt es eine Bemerkung.';
const TOLD_MIRJAM = `Zur Auswertung von ${first} in Epoche 2 gibt es eine Bemerkung.`;

const row = (page: Page, name: string) =>
  page.getByTestId('cr.row').filter({ has: page.getByTestId('cr.row.name').getByText(name) });

/** Opens the details of a coachee, below her row. */
async function open(page: Page, name: string): Promise<void> {
  await row(page, name).getByTestId('cr.row.name').click();
  await expect(page.getByTestId('cr.detail.name')).toHaveText(name);
}

test.describe('UJ-16 the statistics of a coach', () => {
  test('Epoch 2: one row per coachee, Nora 20,5 / 19 / 1 Unter dem Ziel, the tiles name who is below @UJ-16.S15 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees');
    await lukas.getByTestId('coach.reports').click();
    await expect(lukas.getByTestId('cr.over')).toHaveText('Schuljahr 2026/27 · 10 Coachees von Lukas Meier');
    await expect(lukas.getByTestId('cr.period')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    await expect(lukas.getByTestId('cr.state')).toHaveText('Epoche abgeschlossen');
    await expect(lukas.getByTestId('cr.prelim')).toHaveCount(0);
    await expect(lukas.getByTestId('cr.coach')).toHaveCount(0);
    await expect(lukas.getByTestId('cr.row')).toHaveCount(10);
    const nora = row(lukas, NORA.name);
    await expect(nora.getByTestId('cr.row.class')).toHaveText(NORA.class);
    await expect(nora.getByTestId('cr.row.target')).toHaveText('22–24 WS');
    await expect(nora.getByTestId('cr.row.enrolled')).toHaveText('20,5');
    await expect(nora.getByTestId('cr.row.completed')).toHaveText('19');
    await expect(nora.getByTestId('cr.row.not')).toHaveText('1 Modul');
    await expect(nora.getByTestId('cr.row.stand')).toHaveText('Unter dem Ziel');
    await expect(row(lukas, JONAS.name).getByTestId('cr.row.not')).toHaveText('– · 10 offen');
    const tile = (key: string) => lukas.getByTestId(`rp.tile.${key}`);
    await expect(tile('enrolled').getByTestId('rp.tile.value')).toHaveText('10');
    // (20.5 + 14.5) / 10 = 3.5 WS enrolled and 19 / 10 = 1.9 WS completed on average.
    await expect(tile('average').getByTestId('rp.tile.value')).toHaveText('1,9');
    await expect(tile('average').getByTestId('rp.tile.text')).toHaveText('Ø 3,5 WS eingeschrieben');
    await expect(tile('target').getByTestId('rp.tile.text')).toContainText(NORA.name);
    await expect(tile('modules').getByTestId('rp.tile.value')).toHaveText('1');
    await expect(tile('modules').getByTestId('rp.tile.text')).toHaveText('bei 1 Coachee · 10 Abschlüsse offen');
    await shot('UJ-16.S15', 'CoachReports', lukas);
    // Another teacher is refused the statistics of his coachees.
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    await petra.goto('/coachees/reports');
    await expect(petra.getByTestId('cr.over')).toContainText('von Petra Lang');
    await expect(petra.getByTestId('cr.row').first()).toBeVisible();
    await expect(petra.getByTestId('cr.coach')).toHaveCount(0);
    await expect(row(petra, NORA.name)).toHaveCount(0);
  });

  test('Lukas opens Nora and writes the remark: it stands live in her report and her mother’s with his name, both are told @UJ-16.S16 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const nora = await noraNow(newPage, server, mail);
    const mirjam = await signedIn(newPage, server, mail, seed.people.mirjam.email);
    const before = { nora: await noticeList(nora), mirjam: await noticeList(mirjam) };
    await nora.goto('/plan/report');
    await mirjam.goto(`/plan/report?student=${w.studentIds.nora}`);
    for (const page of [nora, mirjam]) {
      await expect(page.getByTestId('rp.remark.none')).toHaveText('Keine Bemerkung zu dieser Epoche.');
    }
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    await open(lukas, NORA.name);
    await expect(lukas.getByTestId('cr.detail.enrolled')).toHaveText('20,5 WS · 14 Module');
    await expect(lukas.getByTestId('cr.detail.completed')).toHaveText('19 WS · 13 Module');
    await expect(lukas.getByTestId('cr.detail.target')).toHaveText('22–24 WS · 3 WS unter dem Ziel');
    await expect(lukas.getByTestId('cr.detail.not.title')).toHaveText(['Deutsch: Rechtschreibung · 1,5 WS']);
    await expect(lukas.getByTestId('cr.detail.not.comment')).toHaveText([
      'Drei Aufträge fehlen, der Abschlusstest liegt unter dem Ziel.',
    ]);
    await lukas.getByTestId('cr.remark').fill(REMARK);
    await lukas.getByTestId('cr.remark.save').click();
    await expect(lukas.getByTestId('cr.remark.status')).toHaveText('Gespeichert.');
    await expect(lukas.getByTestId('cr.remark.by')).toHaveText('Lukas Meier · 19.12.2026');
    await shot('UJ-16.S16', 'CoachReports', lukas);

    // Without a reload.
    for (const page of [nora, mirjam]) {
      await expect(page.getByTestId('rp.remark')).toHaveText(REMARK);
      await expect(page.getByTestId('rp.remark.by')).toHaveText('Lukas Meier · 19.12.2026');
    }
    await shot('UJ-16.S16', 'Reports', nora);
    await server.quiesce();
    expect(await noticeList(nora)).toEqual([TOLD_NORA, ...before.nora]);
    expect(await noticeList(mirjam)).toEqual([TOLD_MIRJAM, ...before.mirjam]);
    await mirjam
      .getByTestId('notifications.entry')
      .filter({ hasText: TOLD_MIRJAM })
      .getByTestId('notifications.entry.open')
      .click();
    await mirjam.getByTestId('notice.go').click();
    await expect(mirjam.getByTestId('rp.remark')).toHaveText(REMARK);

    // A remark he types is asked for before it goes; he keeps it, and lets it go then.
    await lukas.getByTestId('cr.remark').fill('Noch ein Satz');
    await lukas.getByTestId('cr.detail.open').click();
    await expect(lukas.getByTestId('cr.ask')).toContainText('ist noch nicht gespeichert');
    await expect(lukas.getByTestId('cr.ask.stay')).toBeFocused();
    await lukas.getByTestId('cr.ask.stay').click();
    await expect(lukas.getByTestId('cr.remark')).toHaveValue('Noch ein Satz');

    // Her report from here: read-only, the self module completed with its hours, and no rating of a learning goal.
    await lukas.getByTestId('cr.detail.open').click();
    await lukas.getByTestId('cr.ask.leave').click();
    await expect(lukas.getByTestId('rp.self.meta')).toHaveText('1,5 WS · vereinbart mit Lukas Meier');
    await expect(lukas.getByTestId('rp.self.status')).toHaveText('Abgeschlossen');
    await expect(lukas.getByTestId('rp.staff')).toHaveCount(0);
    expect(await lukas.locator('main').innerText()).not.toMatch(/noch am Üben|sehr gut/);
  });

  test('501 characters: the field says so and counts, the earlier remark stays, nobody is told; a remark saved meanwhile is not overwritten @UJ-16.E9', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    expect(await setRemark(lukas, server, w.studentIds.nora, w.world.epoch, REMARK)).toBeUndefined();
    await server.quiesce();
    const nora = await noraNow(newPage, server, mail);
    const before = await noticeList(nora);
    await lukas.goto('/coachees/reports');
    await open(lukas, NORA.name);
    const field = lukas.getByTestId('cr.remark');
    await expect(field).toHaveValue(REMARK);
    await field.fill('a'.repeat(501));
    await expect(lukas.getByTestId('cr.remark.count')).toHaveText('501 von 500 Zeichen');
    await lukas.getByTestId('cr.remark.save').click();
    await expect(lukas.getByTestId('cr.remark.error')).toContainText('Höchstens 500 Zeichen.');
    await expect(field).toBeFocused();
    await expect(field).toHaveAttribute('aria-invalid', 'true');
    await shot('UJ-16.E9', 'CoachReports', lukas);
    await server.quiesce();
    await nora.goto('/plan/report');
    await expect(nora.getByTestId('rp.remark')).toHaveText(REMARK);
    expect(await noticeList(nora)).toEqual(before);

    // The school admin saves another remark while his text stands in the field: his is refused, not lost.
    await field.fill('Mein neuer Text');
    const karin = await newPage();
    await useSession(karin, 'karin');
    expect(await setRemark(karin, server, w.studentIds.nora, w.world.epoch, 'x')).toBe(`${ABORTED}:stale`);
    await karin.goto('/coachees/reports');
    await karin.getByTestId('cr.coach').selectOption({ label: await labelOf(karin, 'Lukas Meier') });
    await open(karin, NORA.name);
    await karin.getByTestId('cr.remark').fill('Von der Schulleitung');
    await karin.getByTestId('cr.remark.save').click();
    await expect(karin.getByTestId('cr.remark.status')).toHaveText('Gespeichert.');
    await lukas.getByTestId('cr.remark.save').click();
    await expect(lukas.getByTestId('draft.conflict')).toContainText('Dein Text steht noch hier.');
    await expect(lukas.getByTestId('draft.other')).toHaveText('Von der Schulleitung');
    await expect(field).toHaveValue('Mein neuer Text');
    await lukas.getByTestId('draft.keep').click();
    await expect(lukas.getByTestId('cr.remark.status')).toHaveText('Gespeichert.');
    await expect(karin.getByTestId('cr.remark')).toHaveValue('Mein neuer Text');
  });

  test('the school year: the sums per coachee, Nora’s hours per epoch and her year report as PDF; Vorläufig until Epoch 5 is over @UJ-16.S19', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    await reportWorld(server, mail, newPage);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto('/coachees/reports');
    await lukas.getByTestId('cr.view.year').click();
    await expect(lukas.getByTestId('cr.period')).toHaveText('Schuljahr 2026/27');
    await expect(lukas.getByTestId('cr.state')).toHaveText('Vorläufig · Stand 19.12.2026');
    await expect(lukas.getByTestId('cr.prelim')).toContainText('Die Summen zählen Epoche 1–2.');
    const nora = row(lukas, NORA.name);
    await expect(nora.getByTestId('cr.row.enrolled')).toHaveText('20,5');
    await expect(nora.getByTestId('cr.row.not')).toHaveText('1 Modul');
    // Epoch 1 is over and she held no module in it: (0 + 19) / 2.
    await expect(nora.getByTestId('cr.row.beside')).toHaveText('Ø 9,5 pro Epoche');
    await open(lukas, NORA.name);
    await expect(lukas.getByTestId('cr.detail.epoch.2').getByTestId('cr.detail.epoch.value')).toHaveText(
      '19 von 20,5 WS',
    );
    await expect(lukas.getByTestId('cr.remark')).toHaveCount(0);
    await shot('UJ-16.S19', 'CoachReports', lukas);
    // On a tablet the details stand below her row too, and close back at it.
    await lukas.setViewportSize({ width: 800, height: 1000 });
    await expect(nora).toBeVisible();
    await lukas.getByTestId('cr.back').click();
    await expect(lukas.getByTestId('cr.below')).toHaveCount(0);
    await expect(nora).toBeVisible();
    await lukas.setViewportSize({ width: 1280, height: 900 });
    await open(lukas, NORA.name);
    const file = await bytesOf(await downloadOf(lukas, () => lukas.getByTestId('cr.detail.pdf').click()));
    expect(pdfLines(file)).toContain('Jahresauswertung 2026/27');
    expect(pdfLines(file)).toContain('Vorläufig · Stand 19.12.2026');

    // After Epoch 5 nothing is preliminary, although nobody is enrolled in the summer any more.
    await onTheDay(server, '2027-07-05T09:00:00+02:00');
    storedFactor(server, 'lukas', seed.people.lukas.email);
    const later = await signedIn(newPage, server, mail, seed.people.lukas.email);
    await later.goto('/coachees/reports');
    await later.getByTestId('cr.view.year').click();
    await expect(later.getByTestId('cr.state')).toHaveText('Schuljahr abgeschlossen');
    await expect(later.getByTestId('cr.prelim')).toHaveCount(0);
    await open(later, NORA.name);
    await expect(later.getByTestId('cr.detail.epoch.2').getByTestId('cr.detail.epoch.value')).toHaveText(
      '19 von 20,5 WS',
    );
    const whole = await bytesOf(await downloadOf(later, () => later.getByTestId('cr.detail.pdf').click()));
    expect(pdfLines(whole)).toContain('Ganzes Schuljahr');
    expect(pdfLines(whole).join(' ')).not.toContain('Vorläufig');
  });

  test('the school admin opens the statistics of Petra Lang from Übersicht and may write the remark @UJ-16.S20', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto('/overview');
    await expect(karin.getByTestId('people.dashboard.reports')).toHaveText('Auswertungen');
    await shot('UJ-16.S20', 'Dashboard', karin);
    await karin.getByTestId('people.dashboard.reports').click();
    const coach = karin.getByTestId('cr.coach');
    await coach.selectOption({ label: await labelOf(karin, 'Petra Lang') });
    await expect(karin.getByTestId('cr.over')).toContainText('Petra Lang');
    await expect(karin.getByTestId('cr.period')).toHaveText('Epoche 2 · 26.10.–18.12.2026');
    await expect(karin.getByTestId('cr.row').first()).toBeVisible();
    await shot('UJ-16.S20', 'CoachReports', karin);
    const names = await karin.getByTestId('cr.row.name').allInnerTexts();
    const group = pdfLines(await bytesOf(await downloadOf(karin, () => karin.getByTestId('cr.pdf.group').click())));
    for (const line of ['Gruppenübersicht Epoche 2', 'Petra Lang', ...names.map((n) => n.trim())])
      expect(group).toContain(line);
    await coach.selectOption({ label: await labelOf(karin, 'Lukas Meier') });
    await open(karin, NORA.name);
    await karin.getByTestId('cr.remark').fill(REMARK);
    await karin.getByTestId('cr.remark.save').click();
    await expect(karin.getByTestId('cr.remark.by')).toHaveText('Karin Tobler · 19.12.2026');
    // Another teacher reads it in the report and does not write it.
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    await petra.goto(`/reports/${w.studentIds.nora}`);
    await expect(petra.getByTestId('rp.remark')).toHaveText(REMARK);
    expect(await setRemark(petra, server, w.studentIds.nora, w.world.epoch, 'x')).toBe(`${PERMISSION_DENIED}:coachee`);
  });

  test('Petra Lang stands in for Lukas: she chooses his coachees, reads the figures of UJ-16.S15 and writes the remark with her name @UJ-16.S76', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const appointed = await withRpc(w.office, server, async (admin) =>
      setDeputy(admin, {
        coach: await staffId(admin, 'Lukas Meier'),
        deputy: await staffId(admin, 'Petra Lang'),
        first: { year: 2026, month: 12, day: 19 },
        last: { year: 2027, month: 1, day: 8 },
      }),
    );
    expect(appointed).toBe('');
    await onTheDay(server, '2026-12-21T09:00:00+01:00');
    const nora = await noraNow(newPage, server, mail);
    const before = await noticeList(nora);
    const petra = await signedIn(newPage, server, mail, PETRA.email);
    await petra.goto('/coachees/reports');
    await expect(petra.getByTestId('cr.over')).toContainText('Petra Lang');
    const coach = petra.getByTestId('cr.coach');
    await expect(coach.locator('option')).toHaveCount(2);
    await coach.selectOption({ label: 'Lukas Meier (10) · Vertretung bis 08.01.' });
    await expect(row(petra, NORA.name).getByTestId('cr.row.completed')).toHaveText('19');
    await open(petra, NORA.name);
    await petra.getByTestId('cr.remark').fill(REMARK);
    await petra.getByTestId('cr.remark.save').click();
    await expect(petra.getByTestId('cr.remark.by')).toHaveText('Petra Lang · 21.12.2026');
    await shot('UJ-16.S76', 'CoachReports', petra);
    await server.quiesce();
    expect(await noticeList(nora)).toEqual([TOLD_NORA, ...before]);

    await onTheDay(server, '2027-01-11T08:00:00+01:00');
    const later = await signedIn(newPage, server, mail, PETRA.email);
    await later.goto('/coachees/reports');
    await expect(later.getByTestId('cr.row').first()).toBeVisible();
    await expect(later.getByTestId('cr.coach')).toHaveCount(0);
    expect(await setRemark(later, server, w.studentIds.nora, w.world.epoch, 'x')).toBe(`${PERMISSION_DENIED}:coachee`);
  });
});

/** The label of a coach in the choice, with the number of her coachees. */
async function labelOf(page: Page, name: string): Promise<string> {
  const option = page.getByTestId('cr.coach').locator('option').filter({ hasText: name });
  await expect(option).toHaveCount(1);
  return (await option.innerText()).trim();
}
