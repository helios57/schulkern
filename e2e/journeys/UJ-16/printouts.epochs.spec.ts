import { firstValueFrom } from 'rxjs';
import { CoachServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/coach';
import { SessionServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../../fixtures';
import { NORA, coachWorld, submit } from '../../fixtures/coach';
import { bytesOf, downloadOf, holzWorld, pdfLines, pdfPageLines, pdfText } from '../../fixtures/exports';
import { useSession } from '../../fixtures/login';
import { enrolAll } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { decideSelf, proposeSelf } from '../../fixtures/self';

// UJ-16.S26, S29: the printouts of the teacher and the coach (slice 2E.5, feature epochs, boards TeacherModule, Exports and
// CoachPlans): the control sheet of Holzwerkstatt II and the week overview of Lukas Meier's coachees as server PDFs, A4 portrait.
// What a page sets is read from the file, as a reader of the PDF would.

const LIMIT = /…/;
const WEEKS = [
  ['26.–30.10.', '2.–6.11.', '9.–13.11.', '16.–20.11.'],
  ['23.–27.11.', '30.11.–4.12.', '7.–11.12.', '14.–18.12.'],
];

test.describe('UJ-16 printouts', () => {
  test('Kontrollblatt: two pages with the facts, 11 names on both, eight weeks of four empty boxes; the secretary’s file is the same @UJ-16.S26 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    const w = await holzWorld(server, page, newPage, 11);
    // The first day of Epoch 2.
    await server.clock.set('2026-10-26T09:00:00+01:00');
    await server.quiesce();
    await w.lukas.goto(`/modules/offering/${w.offering}`);
    await expect(w.lukas.getByTestId('tm.participant')).toHaveCount(11);
    await shot('UJ-16.S26', 'TeacherModule', w.lukas);
    const download = await downloadOf(w.lukas, () => w.lukas.getByTestId('list.control').click());
    expect(download.suggestedFilename()).toBe('kontrollblatt-WER-002.pdf');
    const sheet = await bytesOf(download);
    expect(sheet.subarray(0, 8).toString('latin1')).toBe('%PDF-1.4');
    expect(sheet.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');

    const pages = pdfPageLines(sheet);
    expect(pages).toHaveLength(2);
    expect(pdfLines(sheet).filter((l) => LIMIT.test(l))).toEqual([]);
    // Page 1 has the facts, page 2 only the title; every page the 11 names and four weeks of four labels.
    for (const fact of [
      'Kontrollblatt Holzwerkstatt II',
      'Angebot',
      'Holzwerkstatt II',
      'Gruppe',
      'Epoche',
      'Epoche 2 (26.10.2026 – 18.12.2026)',
      'Zeit',
      'Di 13:30–15:45',
      'Raum',
      'Werkraum',
      'Lehrperson',
      'Lukas Meier',
      'Gedruckt am 26.10.2026 um 09:00',
      'Seite 1 von 2',
    ])
      expect(pages[0], fact).toContain(fact);
    expect(pages[1]).toContain('Kontrollblatt Holzwerkstatt II');
    expect(pages[1]).toContain('Seite 2 von 2');
    expect(pages[1]).not.toContain('Lehrperson');
    const names = await w.lukas.getByTestId('tm.participant.name').allTextContents();
    expect(names.map((n) => n.trim()).sort()).toEqual(w.enrolled.map((s) => s.name).sort());
    for (const [i, content] of pages.entries()) {
      for (const name of names) expect(content, `page ${i + 1}: ${name.trim()}`).toContain(name.trim());
      for (const label of ['Anwesend', 'Rechtzeitig', 'Aufträge erledigt', 'Einsatz'])
        expect(
          content.filter((l) => l === label),
          `page ${i + 1}: ${label}`,
        ).toHaveLength(4);
      for (const dates of WEEKS[i]!) expect(content, `page ${i + 1}: ${dates}`).toContain(dates);
      for (const dates of WEEKS[1 - i]!) expect(content, `page ${i + 1}: ${dates}`).not.toContain(dates);
      // 11 rows of 16 boxes (the strokes of the boxes), one column of names.
      expect(content.join('\n')).not.toMatch(/\?/);
    }
    const raw = pdfText(sheet);
    expect(raw.match(/ re S\n/g)!.length).toBeGreaterThanOrEqual(2 * 11 * 16);

    // The secretary downloads the same under Teilnehmerlisten in Exporte; nothing is stored: the history stays empty.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    await andrea.getByTestId('shell.nav.exports').click();
    // The running Epoch 2 is not the one being planned: Epoch 3 is shown first.
    await andrea.getByTestId('exports.epoch').selectOption({ label: 'Epoche 2' });
    await andrea.getByTestId('exports.offering').selectOption({ label: 'Holzwerkstatt II' });
    await expect(andrea.getByTestId('exports.offering.meta')).toHaveText(
      'Di 13:30–15:45 · Lukas Meier · 11 Teilnehmende · WER-002',
    );
    await shot('UJ-16.S26', 'Exports', andrea);
    const hers = await bytesOf(await downloadOf(andrea, () => andrea.getByTestId('exports.list.control').click()));
    expect(hers.equals(sheet)).toBe(true);
    await andrea.reload();
    await expect(andrea.getByTestId('exports.history.none')).toBeVisible();
  });

  test('Wochenübersicht als PDF: the summary of ten coachees and a week plan page each, 11 pages; the school admin’s file is the same @UJ-16.S29 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    // Nora adds a self module (1,5 WS, approved by her coach) and Sport: Ballspiele, which clashes with Mathematik (pending), and submits again.
    const selfId = await proposeSelf(w.nora, server, { title: 'Solar-Wetterstation', tenths: 15 });
    await decideSelf(w.lukas, server, selfId, true);
    await enrolAll(w.nora, server, [w.world.offerings['sport']!]);
    await submit(w.nora, server);
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();

    await w.lukas.goto('/coachees');
    const rows = w.lukas.getByTestId('coach.row');
    await expect(rows).toHaveCount(10);
    const coachees = (await w.lukas.getByTestId('coach.row.name').allTextContents()).map((n) => n.trim());
    await shot('UJ-16.S29', 'CoachPlans', w.lukas);
    const download = await downloadOf(w.lukas, () => w.lukas.getByTestId('coach.overview.pdf').click());
    expect(download.suggestedFilename()).toBe('wochenuebersicht-epoche-2.pdf');
    const overview = await bytesOf(download);
    expect(overview.toString('latin1')).toContain('/MediaBox [0 0 595.28 841.89]');
    const pages = pdfPageLines(overview);
    expect(pages).toHaveLength(11);
    expect(pdfLines(overview).filter((l) => LIMIT.test(l))).toEqual([]);

    // The summary: the facts, one row per coachee in the order of the list, Nora's row as the step has it.
    const summary = pages[0]!;
    for (const fact of [
      'Wochenübersicht Lukas Meier',
      'Coach',
      'Lukas Meier',
      'Epoche 2 (26.10.2026 – 18.12.2026)',
      'Coachees',
      '10',
      'Eingereicht · 20,5 WS · Ziel 22–24 · 1 offen',
      'Seite 1 von 11',
    ])
      expect(summary, fact).toContain(fact);
    const shown = summary.filter((l) => coachees.includes(l));
    expect(shown).toEqual(coachees);
    const at = summary.indexOf(NORA.name);
    expect(summary[at + 2]).toBe('Eingereicht · 20,5 WS · Ziel 22–24 · 1 offen');
    // Everyone else has no plan, as in the coach's list.
    expect(summary.filter((l) => l.startsWith('Kein Plan · 0 WS'))).toHaveLength(8);

    // Then one page per coachee with the week plan; Nora's holds her modules, the pending one, the self module and her total.
    for (const [i, name] of coachees.entries()) {
      expect(pages[i + 1], name).toContain(`Epochenplan ${name}`);
      expect(pages[i + 1], name).toContain(`Seite ${i + 2} von 11`);
    }
    const nora = pages[coachees.indexOf(NORA.name) + 1]!;
    const flat = nora.join(' ');
    for (const text of [
      'Holzwerkstatt II',
      'Mathematik: Prozentrechnen',
      'Sport: Ballspiele',
      'wartet auf Entscheid',
      'Coaching',
      'Ohne feste Zeit',
      'Solar-Wetterstation',
      '15 Module · 20,5 WS · Ziel 22–24',
    ])
      expect(flat.replace(/\s/g, ''), text).toContain(text.replace(/\s/g, ''));
    expect(nora.join('')).not.toContain('Mein Ziel');

    // The school admin downloads the overview of Lukas: the same file.
    const lukas = await rawRpc(w.lukas.request, server.url);
    const admin = await rawRpc(w.office.request, server.url);
    try {
      const me = await firstValueFrom(
        lukas.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
      const coach = CoachServiceDefinition;
      const hers = await firstValueFrom(
        admin.transport.request(coach, coach.methods.getWeekOverviewPdf, {
          coachUserId: me.userId,
          epochId: '',
          search: undefined,
        }),
      );
      expect(Buffer.from(hers.file!.data).equals(overview)).toBe(true);
    } finally {
      lukas.close();
      admin.close();
    }
  });
});
