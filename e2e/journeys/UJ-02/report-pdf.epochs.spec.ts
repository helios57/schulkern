import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NOT_DONE, closingWeek, entry, record, recordAllBut } from '../../fixtures/completions';
import { coachWorld } from '../../fixtures/coach';
import { PERMISSION_DENIED, onTheDay, signedIn } from '../../fixtures/evaluation';
import { pdfLines, pdfPages } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import {
  REPORT_DAY,
  noraNow,
  readPdf,
  readReport,
  reportPdf,
  reportRow,
  reportWorld,
  tileOf,
} from '../../fixtures/reports';
import { seed } from '../../fixtures/seed';
import { decideSelf, proposeSelf } from '../../fixtures/self';
import { makeInformedOnly } from '../../fixtures/guardians';

// UJ-02.S11, E12, E13 (slice 2G.2, feature epochs, boards Reports, ReportPdf and PersonDetail; REQ-CUST-ACAD-019, REQ-TECH-SYS-009): the
// report of an epoch as an A4 PDF with the figures of the screen, preliminary in the closing week, and the school admin's download for a
// guardian who is only informed.

/** The titles of the modules on the screen; the PDF breaks that of the self module after its first word. */
const titles = async (page: Page) =>
  (await page.getByTestId('rp.row.title').allTextContents()).filter((t) => !t.includes('Solar-Wetterstation'));

test.describe('UJ-02 the epoch report as PDF', () => {
  test('Nora downloads it in German, her mother in French: one A4 page with the figures and modules of the screen @UJ-02.S11', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await reportWorld(server, mail, newPage);
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await expect(nora.getByTestId('rp.row')).toHaveCount(14);
    const german = await reportPdf(nora);
    expect(pdfPages(german)).toBe(1);
    const lines = pdfLines(german);
    for (const line of [
      'Epochenauswertung Epoche 2',
      '20,5 WS',
      '19 WS',
      '13 von 14',
      '3 WS unter dem Ziel',
      '22–24 WS',
    ]) {
      expect(lines).toContain(line);
    }
    for (const title of await titles(nora)) expect(lines).toContain(title);
    expect(lines).toContain('«Solar-Wetterstation»');
    await shot('UJ-02.S11', 'Reports', nora);

    const mirjam = await signedIn(newPage, server, mail, seed.people.mirjam.email);
    // Her language is French.
    await mirjam.goto('/account/appearance');
    await mirjam.getByTestId('account.appearance.lang.fr-CH').click();
    await expect(mirjam.locator('html')).toHaveAttribute('lang', 'fr-CH');
    await mirjam.goto(`/plan/report?student=${w.studentIds.nora}`);
    await expect(mirjam.getByTestId('rp.row')).toHaveCount(14);
    await expect(mirjam.getByTestId('rp.title')).toHaveText('Bilan de Norah');
    const french = await reportPdf(mirjam);
    expect(pdfPages(french)).toBe(1);
    const hers = pdfLines(french);
    for (const line of ['Bilan de l’époque 2', '20,5 HS', '19 HS', '13 sur 14']) {
      expect(hers).toContain(line);
    }
    // A guardian reads no target (UJ-02.S118).
    expect(hers.join(' ')).not.toMatch(/objectif/i);
    for (const title of await titles(mirjam)) expect(hers).toContain(title);
  });

  test('in the closing week it is marked Vorläufig with the open completion, and the later entry takes the mark out live @UJ-02.E13', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const self = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
    await decideSelf(w.lukas, server, self, true);
    await closingWeek(server, w.office);
    await recordAllBut(w, server, 'recht', self);
    await onTheDay(server, '2026-12-16T09:00:00+01:00');
    const nora = await noraNow(newPage, server, mail);
    await nora.goto('/plan/report');
    await expect(nora.getByTestId('rp.state')).toHaveText('Vorläufig · Stand 16.12.2026');
    await expect(nora.getByTestId('rp.prelim')).toContainText('1 Abschluss ist noch offen: Deutsch: Rechtschreibung.');
    await expect(reportRow(nora, 'Deutsch: Rechtschreibung').getByTestId('rp.row.status')).toHaveText('Offen');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.text')).toHaveText('1,5 WS noch offen');
    await expect(tileOf(nora, 'target').getByTestId('rp.tile.standing')).toHaveText('Noch offen');
    await shot('UJ-02.E13', 'Reports', nora);
    const lines = pdfLines(await reportPdf(nora));
    for (const line of ['Vorläufig · Stand 16.12.2026', 'Offene Abschlüsse', '20,5 WS', '19 WS', '1,5 WS offen']) {
      expect(lines).toContain(line);
    }

    // The later entry, without a reload.
    await record(w.office, server, w.world.offerings['recht']!, [entry(w.studentIds.nora, NOT_DONE)]);
    await expect(reportRow(nora, 'Deutsch: Rechtschreibung').getByTestId('rp.row.status')).toHaveText(
      'Nicht abgeschlossen',
    );
    await expect(nora.getByTestId('rp.prelim')).toContainText('Alle Abschlüsse sind eingetragen');
    await expect(tileOf(nora, 'completed').getByTestId('rp.tile.text')).toHaveText('1,5 WS nicht abgeschlossen');
  });

  test('an informed-only father reads neither the report nor the PDF; the school admin downloads it for him, one audit row @UJ-02.E12', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const { linaId, epoch } = await makeInformedOnly(server, mail, newPage);
    await onTheDay(server, REPORT_DAY);
    const daniel = await signedIn(newPage, server, mail, seed.roster.additions.daniel.email!);
    await daniel.goto('/');
    // His child is loaded, and with her what he may see.
    await expect(daniel.getByTestId('week.title')).toHaveText('Woche von Lina');
    await expect(daniel.getByTestId('week.tab.report')).toHaveCount(0);
    expect(await readReport(daniel, server, linaId, epoch)).toBe(`${PERMISSION_DENIED}:student`);
    expect(await readPdf(daniel, server, linaId, epoch)).toBe(`${PERMISSION_DENIED}:student`);

    const karin = await newPage();
    await useSession(karin, 'karin');
    await karin.goto(`/people/${linaId}`);
    await expect(karin.getByTestId('people.person.report.open')).toHaveText('Auswertung öffnen');
    await shot('UJ-02.E12', 'PersonDetail', karin);
    await karin.getByTestId('people.person.report.open').click();
    await expect(karin.getByTestId('rp.title')).toHaveText('Auswertung von Lina');
    await expect(karin.getByTestId('rp.staff')).toContainText('Nur lesen.');
    await expect(karin.getByTestId('rp.tabs')).toHaveCount(0);
    await expect(karin.getByTestId('rp.row.title')).toHaveText(['Singen']);
    await shot('UJ-02.E12', 'Reports', karin);
    expect(pdfLines(await reportPdf(karin))).toContain('Lina Graf');
    await karin.getByTestId('rp.back').click();
    await expect(karin).toHaveURL(`/people/${linaId}`);

    await karin.goto('/audit');
    const row = karin.getByTestId('audit.row').filter({ hasText: 'als PDF heruntergeladen' });
    await expect(row).toHaveCount(1);
    await expect(row.getByTestId('audit.change')).toHaveText('Auswertung der Epoche 2 als PDF heruntergeladen');
  });
});
