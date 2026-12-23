import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { NORA } from '../../fixtures/coach';
import { seed } from '../../fixtures/seed';
import { NORA_NAME, subjectsWorld } from '../../fixtures/subjects-world';
import { LUKAS, PETRA, WRITING_DAY, enter, fieldOf, openReport } from '../../fixtures/year-report';

// UJ-02.S17, S97 (slice 6B.6, features learning and epochs, boards YearReportTodo and YearReport; REQ-CUST-ACAD-077): a report with a field for each
// subject the student had, which nobody set up by hand; her self modules; and a field that stands only in her report.

const SIMON = seed.roster.staff.find((s) => s.name === 'Simon Hunziker')!.email;

/** The names of the fields as they stand in the report, each once. */
const fields = async (page: Page): Promise<string[]> => [
  ...new Set(
    (await page.getByTestId('yr.field').evaluateAll((all) => all.map((f) => f.getAttribute('data-name')!))).map((n) =>
      n.replace(/: Einstiegssatz$/, ''),
    ),
  ),
];

test.describe('UJ-02 the year report by subject', () => {
  test('Nora’s report has a field for each subject she had; its teachers write in it one after the other @UJ-02.S17 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await subjectsWorld(server, await newPage(), mail, '2027-05-20T10:00:00+02:00');
    const nora = w.ids.get(NORA_NAME)!;
    const petra = await enter(await newPage(), server, mail, PETRA);
    await petra.goto('/year-reports/open');
    const german = petra.getByTestId('yo.child');
    await expect(german).toHaveCount(1);
    await expect(german.getByTestId('yo.child.lead')).toHaveText(
      `${NORA.firstName} war während zwei Epochen im Modul «Deutsch: Rechtschreibung».`,
    );
    const text = german.getByTestId('yr.field.text');
    await expect(text).toHaveValue('Schreibt fast ohne Fehler. Schreibt fast ohne Fehler.');
    await shot('UJ-02.S17', 'YearReportTodo', petra);
    await text.fill('Schreibt fast ohne Fehler und liest viel.');
    await text.blur();
    await expect(german.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 10:00');

    await enter(page, server, mail, LUKAS);
    await openReport(page, nora, NORA_NAME);
    await expect(page.getByText('Ausbildungsbericht', { exact: false }).first()).toBeVisible();
    expect(await fields(page)).toEqual([
      'Einleitung',
      'Das Schuljahr im Überblick',
      'Deutsch',
      'Französisch',
      'Mathematik',
      'Selbstmodule und Projekte',
    ]);
    await expect(page.getByTestId('yr.fields')).not.toContainText('Lernzeit');
    await expect((await fieldOf(page, 'Einleitung')).getByTestId('yr.field.shown')).toHaveText(
      `Frau ${NORA_NAME} wurde am 14. März 2012 geboren und ist seit August 2024 an unserer Schule.`,
    );
    await expect((await fieldOf(page, 'Mathematik: Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(
      `${NORA.firstName} war in diesen Modulen: «Algebra» in der 1. Epoche und «Geometrie» in der 2. Epoche.`,
    );
    const maths = (await fieldOf(page, 'Mathematik')).getByTestId('yr.field.text');
    await expect(maths).toHaveValue('Rechnet sicher mit Unbekannten. Konstruiert genau.');
    await maths.fill('Rechnet sicher mit Unbekannten.');
    await maths.blur();

    const simon = await enter(await newPage(), server, mail, SIMON);
    await simon.goto('/year-reports/open');
    const his = simon.getByTestId('yo.child').getByTestId('yr.field.text');
    await expect(his).toHaveValue('Rechnet sicher mit Unbekannten.');
    await his.fill('Rechnet sicher mit Unbekannten. In der Geometrie konstruiert sie genau.');
    await his.blur();
    await expect(maths).toHaveValue('Rechnet sicher mit Unbekannten. In der Geometrie konstruiert sie genau.');
    await shot('UJ-02.S17', 'YearReport');

    // The overview is written by the coach; Petra Lang, in the team, adds a sentence.
    const year = await fieldOf(page, 'Das Schuljahr im Überblick');
    await year.getByTestId('yr.field.text').fill('Nora hatte ein gutes Jahr.');
    await year.getByTestId('yr.field.text').blur();
    await expect(year.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 10:00');
    await openReport(petra, nora, NORA_NAME);
    const hers = (await fieldOf(petra, 'Das Schuljahr im Überblick')).getByTestId('yr.field.text');
    await expect(hers).toHaveValue('Nora hatte ein gutes Jahr.');
    await hers.fill('Nora hatte ein gutes Jahr. Sie half vielen.');
    await hers.blur();
    await expect(year.getByTestId('yr.field.text')).toHaveValue('Nora hatte ein gutes Jahr. Sie half vielen.');
  });

  test('Lukas Meier takes the sentence about her self module and adds the field Werkstatt Velo, which Petra Lang writes @UJ-02.S97 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await subjectsWorld(server, await newPage(), mail, WRITING_DAY);
    const nora = w.ids.get(NORA_NAME)!;
    await enter(page, server, mail, LUKAS);
    await openReport(page, nora, NORA_NAME);
    const sentence = `${NORA.firstName} arbeitete an eigenen Modulen: «Solar-Wetterstation» in der 2. Epoche.`;
    const opening = await fieldOf(page, 'Selbstmodule und Projekte: Einstiegssatz');
    await expect(opening.getByTestId('yr.field.suggestion')).toContainText(sentence);
    await expect(opening.getByTestId('yr.field.shown')).toHaveCount(0);
    await opening.getByTestId('yr.field.take').click();
    await expect(opening.getByTestId('yr.field.shown')).toHaveText(sentence);
    const project = await fieldOf(page, 'Selbstmodule und Projekte');
    await project.getByTestId('yr.field.text').fill('Sie hat die Station selbst gelötet.');
    await project.getByTestId('yr.field.text').blur();
    await expect(project.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');

    await fieldOf(page, 'Mathematik');
    const section = page.getByTestId('yr.chapter').filter({ hasText: 'Rückmeldungen aus den Fächern' });
    await section.getByTestId('yr.extra.add').click();
    await section.getByTestId('yr.extra.title').fill('Werkstatt Velo');
    await section.getByTestId('yr.extra.who').selectOption({ label: 'Petra Lang' });
    await shot('UJ-02.S97', 'YearReport');
    await section.getByTestId('yr.extra.save').click();
    const bike = await fieldOf(page, 'Werkstatt Velo');
    await expect(bike.getByTestId('yr.field.by')).toHaveText('Zuständig: Petra Lang');

    const petra = await enter(await newPage(), server, mail, PETRA);
    await petra.goto('/year-reports/open');
    await petra.getByTestId('yo.group').filter({ hasText: 'Werkstatt Velo' }).click();
    await expect(petra.getByTestId('yo.group.title')).toHaveText('Werkstatt Velo');
    const hers = petra.getByTestId('yo.child').getByTestId('yr.field.text');
    await hers.fill('Nora hat zwölf Velos geflickt.');
    await hers.blur();
    await shot('UJ-02.S97', 'YearReportTodo', petra);
    await expect(bike.getByTestId('yr.field.text')).toHaveValue('Nora hat zwölf Velos geflickt.');

    // It stands in no other report, and removing it asks, because it holds a text.
    await page.locator('[data-extra="Werkstatt Velo"]').getByTestId('yr.extra.remove').click();
    await expect(page.getByTestId('yr.extra.ask')).toContainText('In diesem Feld steht schon Text.');
    await page.getByTestId('yr.extra.keep').click();
    await expect(bike.getByTestId('yr.field.text')).toHaveValue('Nora hat zwölf Velos geflickt.');
    await openReport(page, w.ids.get('Finn Gerber')!, 'Finn Gerber');
    await expect(page.locator('[data-e2e="yr.field"][data-name="Werkstatt Velo"]')).toHaveCount(0);
  });
});
