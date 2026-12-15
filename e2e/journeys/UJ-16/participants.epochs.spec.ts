import { expect, test } from '../../fixtures';
import { bytesOf, confirmAnother, csvRows, downloadOf, holzWorld, pdfLines, pdfPages } from '../../fixtures/exports';

// UJ-16.S9, S10: the participant list of an offering as CSV and as A4 PDF (slice 2E.1, feature epochs, board
// TeacherModule). Lukas Meier teaches Holzwerkstatt II (Tue 13:30-15:45, Werkraum, 2 WS, at most 12): ten students hold
// a place, an eleventh is confirmed while his page is open. The files come from the server in his language.

test.describe('UJ-16 participant list', () => {
  test('Teilnehmende: the header, the list that grows live, Liste als CSV with the external IDs @UJ-16.S9 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 10);
    await w.lukas.goto(`/modules/offering/${w.offering}`);
    await expect(w.lukas.getByTestId('tm.over')).toHaveText('Epoche 2 · Di 13:30–15:45 · Werkraum · 2 WS');
    await expect(w.lukas.getByTestId('tm.places')).toHaveText('10 von 12');
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(10);

    // Meanwhile a student is confirmed: the list grows without a reload.
    const eleventh = await confirmAnother(server, w);
    await expect(w.lukas.getByTestId('tm.places')).toHaveText('11 von 12');
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(11);
    await expect(w.lukas.getByTestId('tm.participant.name').filter({ hasText: eleventh.name })).toHaveCount(1);
    await expect(w.lukas.getByTestId('list.csv')).toBeVisible();
    await expect(w.lukas.getByTestId('list.pdf')).toBeVisible();
    await shot('UJ-16.S9', 'TeacherModule', w.lukas);

    // The CSV: one row per participant, in the order of the page, with the student's external ID, the module code and the state.
    const file = await bytesOf(await downloadOf(w.lukas, () => w.lukas.getByTestId('list.csv').click()));
    const rows = csvRows(file);
    expect(rows[0]).toEqual(['external_id', 'name', 'class', 'coach', 'module_code', 'status', 'trial']);
    expect(rows).toHaveLength(12);
    const shown = await w.lukas
      .getByTestId('tm.participant')
      .evaluateAll((els) =>
        els.map((el) => [
          el.querySelector('[data-e2e="tm.participant.name"]')!.textContent!.trim(),
          el.querySelector('[data-e2e="tm.participant.class"]')!.textContent!.trim(),
          el.querySelector('[data-e2e="tm.participant.coach"]')!.textContent!.trim(),
        ]),
      );
    expect(rows.slice(1).map((r) => [r[1], r[2], r[3]])).toEqual(shown);
    for (const r of rows.slice(1)) {
      const student = w.enrolled.find((s) => s.name === r[1])!;
      expect(r[0]).toBe(student.externalId);
      expect(r[0]).not.toBe('');
      expect(r.slice(4)).toEqual(['WER-002', 'CONFIRMED', 'false']);
    }
    expect(new Set(rows.slice(1).map((r) => r[1]))).toEqual(new Set(w.enrolled.map((s) => s.name)));
  });

  test('Liste als PDF: A4 portrait, one page, the facts, the print time and all participants with class and coach @UJ-16.S10', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 11);
    await w.lukas.goto(`/modules/offering/${w.offering}`);
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(11);
    await shot('UJ-16.S10', 'TeacherModule', w.lukas);
    const download = await downloadOf(w.lukas, () => w.lukas.getByTestId('list.pdf').click());
    expect(download.suggestedFilename()).toBe('teilnehmende-WER-002.pdf');
    const file = await bytesOf(download);
    expect(file.subarray(0, 8).toString('latin1')).toBe('%PDF-1.4');
    expect(file.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    expect(pdfPages(file)).toBe(1);

    const lines = pdfLines(file);
    for (const fact of [
      'Teilnehmende Holzwerkstatt II',
      'Epoche',
      'Epoche 2 (26.10.2026 – 18.12.2026)',
      'Di 13:30–15:45',
      'Werkraum',
      'Lukas Meier',
      '11 von 12',
      'Gedruckt am 12.10.2026 um 09:00',
      'Seite 1 von 1',
    ]) {
      expect(
        lines.some((l) => l.includes(fact)),
        fact,
      ).toBe(true);
    }
    // Every participant with class and coach, no cell cut ("…").
    const shown = await w.lukas
      .getByTestId('tm.participant')
      .evaluateAll((els) =>
        els.map((el) =>
          ['name', 'class', 'coach'].map((k) =>
            el.querySelector(`[data-e2e="tm.participant.${k}"]`)!.textContent!.trim(),
          ),
        ),
      );
    for (const [name, className, coach] of shown) {
      expect(lines, name).toContain(name);
      expect(lines, `${name} ${className}`).toContain(className);
      expect(lines, `${name} ${coach}`).toContain(coach);
    }
    expect(lines.filter((l) => l.includes('…'))).toEqual([]);
  });
});
