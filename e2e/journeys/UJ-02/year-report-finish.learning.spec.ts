import { createHash } from 'node:crypto';
import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeWhat } from '../../fixtures/deputy';
import { FAILED_PRECONDITION, KATRIN, answerOf } from '../../fixtures/evaluation';
import { bytesOf, downloadOf, pdfLines, pdfPageLines } from '../../fixtures/exports';
import {
  ANDREA,
  FAMILY_DAY,
  FINISH_DAY,
  KARIN,
  PETRA,
  RYSER,
  changeTemplate,
  enter,
  fieldOf,
  finishReport,
  getReport,
  getTemplate,
  onDay,
  openReport,
  reportWorld,
  reports,
  saveField,
  setVisible,
  writeAll,
} from '../../fixtures/year-report';

// UJ-02.S93, E87 (slice 6B.3, feature learning, boards YearReport, YearReportPdf, YearReportFamily and Notifications; REQ-CUST-ACAD-075): the coach
// previews and finishes Julia's report on 2027-06-25; what is finished stays, and a correction is a version of its own.

const JUNE_30 = { year: 2027, month: 6, day: 30 };

/** The PDF of the finished report on the page of the staff: its lines and its checksum, which is the one the page shows. */
async function pdfOf(page: Page) {
  const file = await bytesOf(await downloadOf(page, () => page.getByTestId('yr.finished.pdf').click()));
  const sha = createHash('sha256').update(file).digest('hex');
  await expect(page.getByTestId('yr.finished.sha')).toHaveText(sha);
  return { text: pdfLines(file).join('\n'), sha };
}

test.describe('UJ-02 a finished year report', () => {
  test('Daniel Ryser reads the preview and finishes Julia’s report; nothing the school changes later reaches it @UJ-02.S93 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);

    // The day the families read the reports stands in the timeline of the template.
    await karin.goto(`/year-reports/templates/${w.template}?tab=timeline`);
    const day = karin.getByTestId('yr.timeline.visible');
    await day.fill('31.06.2027');
    await day.blur();
    await expect(karin.getByTestId('yr.timeline.error')).toHaveText('Bitte ein Datum wie 30.06.2027 eingeben.');
    await day.fill('30.06.2027');
    await day.blur();
    await expect(karin.getByTestId('yr.timeline.status')).toHaveText('Gespeichert');
    await shot('UJ-02.S93', 'YearReportTemplate', karin);

    await enter(page, server, mail, RYSER);
    await withRpc(page, server, (rpc) => writeAll(rpc, w.julia));
    await openReport(page, w.julia, 'Julia Widmer');
    // Words he still types are in the preview: they are saved first.
    const last = await fieldOf(page, 'Persönlicher Schlusssatz');
    await last.getByTestId('yr.field.text').fill('Weiter so, Julia!');
    const draft = await downloadOf(page, () => page.getByTestId('yr.finish.preview').click());
    expect(draft.suggestedFilename()).toBe('Jahresbericht Julia Widmer, Entwurf.pdf');
    const pages = pdfPageLines(await bytesOf(draft)).filter((p) => p.length > 0);
    const text = pages.flat().join('\n');
    for (const p of pages) expect(p).toContain('Entwurf');
    for (const part of ['Spiel-Schule', 'Jahresbericht Julia Widmer', 'Schuljahr 2026/27', 'Weiter so, Julia!'])
      expect(text).toContain(part);
    expect(text).not.toContain('Mittelstufe');

    await page.getByTestId('yr.finish.open').click();
    await expect(page.getByTestId('yr.finish.title')).toBeFocused();
    await expect(page.getByTestId('yr.finish.complete')).toHaveText('Alle Felder sind geschrieben.');
    await expect(page.getByTestId('yr.finish.readers')).toHaveText(
      'Katrin Widmer liest ihn ab 30.06.2027 und wird dann informiert.',
    );
    // Nobody writes under the question.
    await expect(page.getByTestId('yr.fields')).toHaveAttribute('inert', '');
    await shot('UJ-02.S93', 'YearReport');
    await page.getByTestId('yr.finish.go').click();

    await expect(page.getByTestId('yr.finished')).toHaveText('Version 1 · 25.06.2027 · Daniel Ryser');
    await expect(page.getByTestId('yr.finished')).toBeFocused();
    await expect(page.getByTestId('yr.finished.family')).toHaveText('ab 30.06.2027');
    await expect(page.getByTestId('yr.field')).toHaveCount(0);
    const article = page.getByTestId('yr.article');
    await expect(article).toContainText('Weiter so, Julia!');
    const before = { read: await article.innerText(), pdf: await pdfOf(page) };
    expect(before.pdf.text).toContain('Fertig am 25.06.2027');
    await shot('UJ-02.S93', 'YearReport');

    // The school changes a standard text and a sentence of the template.
    await withRpc(karin, server, (rpc) => changeTemplate(rpc, w.template));
    await openReport(page, w.julia, 'Julia Widmer');
    await expect(article).toContainText('Projektwoche');
    expect(await article.innerText()).toBe(before.read);
    expect(await pdfOf(page)).toEqual(before.pdf);

    // A day that has come would tell the family now, so it asks; the saved day stands after *Abbrechen*.
    await karin.goto(`/year-reports/templates/${w.template}?tab=timeline`);
    await day.fill('25.06.2027');
    await day.blur();
    await expect(karin.getByTestId('yr.timeline.ask')).toContainText(
      'Fertig und noch nicht sichtbar: 1 Bericht. Mit diesem Tag wird 1 Familie jetzt informiert und liest sofort.',
    );
    await expect(karin.getByTestId('yr.timeline.ask.title')).toBeFocused();
    await shot('UJ-02.S93', 'YearReportTemplate', karin);
    await karin.getByTestId('yr.timeline.ask.cancel').click();
    await expect(day).toHaveValue('30.06.2027');

    // Nobody at home is told yet.
    const katrin = await enter(await newPage(), server, mail, KATRIN.email);
    expect(await noticeWhat(katrin)).toEqual([]);
  });

  test('An empty field needs a reason, and what somebody writes after the preview finishes nothing', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await enter(page, server, mail, RYSER);
    await withRpc(page, server, async (rpc) => {
      await writeAll(rpc, w.julia);
      await saveField(rpc, w.julia, 'Gruppencoaching', { $case: 'text', text: '' });
    });
    await openReport(page, w.julia, 'Julia Widmer');
    await downloadOf(page, () => page.getByTestId('yr.finish.preview').click());
    const petra = await enter(await newPage(), server, mail, PETRA);
    await withRpc(petra, server, (rpc) =>
      saveField(rpc, w.julia, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Weiter so, Julia!' }),
    );
    await page.getByTestId('yr.finish.open').click();
    await expect(page.getByTestId('yr.finish.stale')).toContainText(
      'Nicht fertiggestellt. Petra Lang hat «Persönlicher Schlusssatz» um 14:05 geändert. Bitte die Vorschau noch einmal ansehen.',
    );
    await shot('UJ-02.S93', 'YearReport');
    await downloadOf(page, () => page.getByTestId('yr.finish.again').click());
    await page.getByTestId('yr.finish.open').click();
    await expect(page.getByTestId('yr.finish.gaps')).toHaveText('Leer: Gruppencoaching (Daniel Ryser)');
    // Without a day in the timeline they read it at once.
    await expect(page.getByTestId('yr.finish.readers')).toHaveText(
      'Katrin Widmer liest ihn sofort und wird jetzt informiert.',
    );
    await page.getByTestId('yr.finish.go').click();
    await expect(page.getByTestId('yr.finish.reason.error')).toHaveText('Bitte kurz begründen.');
    await expect(page.getByTestId('yr.finish.reason')).toBeFocused();
    await page.getByTestId('yr.finish.reason').fill('Julia ist seit Mai krank.');
    await page.getByTestId('yr.finish.go').click();
    await expect(page.getByTestId('yr.finished.exception')).toHaveText('Mit Ausnahme');
    await expect(page.getByTestId('yr.article')).not.toContainText('Gruppencoaching');
  });

  test('Daniel Ryser corrects a report the family has read: it reads version 1 until version 2 is finished, and then both @UJ-02.E87', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, FINISH_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await withRpc(karin, server, async (rpc) => {
      await setVisible(rpc, w.template, JUNE_30);
      await finishReport(rpc, w.julia);
    });
    await onDay(server, FAMILY_DAY);
    await onDay(server, '2027-07-01T10:00:00+02:00');
    await enter(page, server, mail, RYSER);
    await openReport(page, w.julia, 'Julia Widmer');
    const first = await pdfOf(page);
    const text = await page.getByTestId('yr.article').innerText();
    // The school goes on with its template meanwhile; her session of June is over by then.
    await enter(karin, server, mail, KARIN);
    await withRpc(karin, server, (rpc) => changeTemplate(rpc, w.template));
    await page.getByTestId('yr.finished.correct').click();
    await expect(page.getByTestId('yr.correction')).toHaveText(
      'Korrektur. Die Familie liest die bisherige Version, bis du diese fertigstellst.',
    );
    await expect(page.getByTestId('yr.correction')).toBeFocused();
    await expect(page.getByTestId('yr.report.progress')).toHaveCount(0);
    // The correction has every text of version 1, also the automatic ones.
    const opening = await fieldOf(page, 'Einstiegssatz');
    await expect(opening.getByTestId('yr.field.text')).toHaveValue(
      'Julia Widmer kam am 15. August 2022 an unsere Schule (Spiel-Schule).',
    );
    const goals = await fieldOf(page, 'Ziele');
    const goal = await goals.getByTestId('yr.field.text').inputValue();
    await goals.getByTestId('yr.field.text').fill('Sie setzte sich hohe Ziele.');
    await goals.getByTestId('yr.field.text').blur();
    await expect(goals.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 10:00');
    await shot('UJ-02.E87', 'YearReport');

    const katrin = await enter(await newPage(), server, mail, KATRIN.email);
    await katrin.goto('/documents');
    await expect(katrin.getByTestId('docs.row')).toHaveCount(1);
    await katrin.getByTestId('docs.row.read').click();
    await expect(katrin.getByTestId('yr.article')).not.toContainText('Sie setzte sich hohe Ziele.');

    // The office sees it as not finished meanwhile, reads the version that stands and has no PDF to hand out.
    await karin.goto('/year-reports');
    const row = karin.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' });
    await expect(row.getByTestId('yr.row.correcting')).toHaveText('Korrektur offen');
    const andrea = await enter(await newPage(), server, mail, ANDREA);
    await openReport(andrea, w.julia, 'Julia Widmer');
    await expect(andrea.getByTestId('yr.finished.correcting')).toHaveText('Wird berichtigt');
    await expect(andrea.getByTestId('yr.article')).not.toContainText('Sie setzte sich hohe Ziele.');
    await expect(andrea.getByTestId('yr.finished.pdf')).toHaveCount(0);
    await shot('UJ-02.E87', 'YearReport', andrea);

    await page.getByTestId('yr.finish.open').click();
    await page.getByTestId('yr.finish.go').click();
    await expect(page.getByTestId('yr.finished')).toHaveText('Version 2 · 01.07.2027 · Daniel Ryser');
    await expect(row.getByTestId('yr.row.finished')).toHaveText('Fertig');
    await expect(andrea.getByTestId('yr.finished')).toHaveText('Version 2 · 01.07.2027 · Daniel Ryser');
    await expect(andrea.getByTestId('yr.finished.pdf')).toBeVisible();
    // Word for word version 1 but for the corrected field: nothing of the new template is in it.
    expect(text).toContain(goal);
    expect(await page.getByTestId('yr.article').innerText()).toBe(text.replace(goal, 'Sie setzte sich hohe Ziele.'));

    // Her open page follows live: version 2, and the earlier one behind it with its own file.
    await expect(katrin.getByTestId('yf.version')).toHaveText('Version 2, berichtigt am 01.07.2027');
    await expect(katrin.getByTestId('yr.article')).toContainText('Sie setzte sich hohe Ziele.');
    await shot('UJ-02.E87', 'YearReportFamily', katrin);
    await katrin.getByTestId('yf.other.open').click();
    await expect(katrin.getByTestId('yf.earlier')).toHaveText('Frühere Version 1 vom 25.06.2027');
    const old = await bytesOf(await downloadOf(katrin, () => katrin.getByTestId('yf.pdf').click()));
    expect(createHash('sha256').update(old).digest('hex')).toBe(first.sha);
    expect(await noticeWhat(katrin)).toEqual([
      'Der Jahresbericht von Julia wurde berichtigt.',
      'Der Jahresbericht von Julia ist da.',
    ]);
    await shot('UJ-02.E87', 'Notifications', katrin);

    // Nobody writes in a finished report.
    const raw = await answerOf(page, server, async (rpc) => {
      const r = await getReport(rpc, w.julia);
      const block = (await getTemplateAs(karin, server, w.template)).sections.flatMap((s) => s.blocks)[0]!;
      await firstValueFrom(
        rpc.transport.request(reports, reports.methods.saveYearReportField, {
          idempotencyKey: crypto.randomUUID(),
          studentId: w.julia,
          academicYearId: r.academicYearId,
          key: { blockId: block.blockId, itemId: '', part: 0 },
          rowVersion: 1n,
          change: { $case: 'text', text: 'x' },
        }),
      );
    });
    expect(raw).toBe(`${FAILED_PRECONDITION}:finished`);
  });
});

const getTemplateAs = (page: Page, server: Parameters<typeof withRpc>[1], id: string) =>
  withRpc(page, server, (rpc) => getTemplate(rpc, id));
