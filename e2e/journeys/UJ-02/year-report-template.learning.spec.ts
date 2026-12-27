import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import {
  ANDREA,
  KARIN,
  RYSER,
  TEMPLATE_DAY,
  createTemplate,
  enter,
  onDay,
  openBlock,
  schoolWithLevels,
  sectionOf,
  templates,
} from '../../fixtures/year-report';

// UJ-02.S80, S81 (slice 6B.2, feature learning, boards SettingsSchool and YearReportTemplate; REQ-CUST-ACAD-069, -070): the school admin puts the
// template of the year report together without a word of code, and pastes a whole list of sentences.

const WEEKS = 'Im Juni verbrachte {Vorname} mit der ganzen Schule eine Projektwoche zum Thema Wasser.';

test.describe('UJ-02 the template of the year report', () => {
  test('Karin Tobler makes Mittelstufe · Lernwil from the sentence lists, moves and renames sections, writes a text and names the people; nobody else may @UJ-02.S80 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, TEMPLATE_DAY);
    await enter(page, server, mail, KARIN);
    await withRpc(page, server, schoolWithLevels);
    await page.goto('/settings');
    const card = page.getByTestId('settings.yearReport');
    await expect(card.getByTestId('settings.yearReport.count')).toHaveText('Noch keine Vorlage für 2026/27.');
    await shot('UJ-02.S80', 'SettingsSchool');
    await card.getByTestId('settings.yearReport.open').click();
    await expect(page.getByTestId('yr.templates.none')).toContainText('Noch keine Vorlage für 2026/27.');
    await expect(page.getByTestId('yr.templates.none')).toContainText('Ohne Vorlage gibt es keinen Jahresbericht.');

    await page.getByTestId('yr.templates.new').click();
    const form = page.getByTestId('yr.new');
    await expect(form.getByRole('radio')).toHaveCount(3);
    await expect(form.getByRole('radio', { name: 'Mit Satzlisten' })).toBeChecked();
    await expect(form.getByRole('radio', { name: 'Nach Fächern' })).toBeVisible();
    await form.getByTestId('yr.new.level').selectOption({ label: 'Mittelstufe' });
    await form.getByTestId('yr.new.site').selectOption({ label: 'Lernwil' });
    await expect(form.getByTestId('yr.new.language')).toHaveValue('de-CH');
    await form.getByTestId('yr.new.create').click();

    await expect(page.getByTestId('yr.template.title')).toHaveText('Mittelstufe · Lernwil');
    await expect(page.getByTestId('yr.template.name')).toHaveValue('Jahresbericht');
    const titles = page.getByTestId('yr.section.title');
    await expect(titles).toHaveText([
      'Ohne Titel',
      'Lernen und Arbeiten',
      'Rückmeldungen aus den Modulen',
      'Besondere Wochen und Anlässe',
      'Entwicklung im Schulalltag',
      'Angebote',
      'Zum Schluss',
    ]);
    const weeks = sectionOf(page, 'Besondere Wochen und Anlässe');
    await expect(weeks.getByTestId('yr.block.empty')).toHaveText('Noch leer');

    // *Angebote* goes above *Entwicklung im Schulalltag*, with the keyboard.
    await sectionOf(page, 'Angebote').getByTestId('yr.section.up').press('Enter');
    await expect(titles.nth(4)).toHaveText('Angebote');
    await expect(sectionOf(page, 'Angebote').getByTestId('yr.section.up')).toBeFocused();
    await expect(titles.nth(5)).toHaveText('Entwicklung im Schulalltag');
    await sectionOf(page, 'Zum Schluss').getByTestId('yr.section.edit').click();
    await page.getByTestId('yr.section.name').fill('Schlusswort');
    await page.getByTestId('yr.section.name').blur();
    await expect(titles.nth(6)).toHaveText('Schlusswort');
    await expect(page.getByTestId('yr.section.name.status')).toHaveText(/^Gespeichert um 09:1\d$/);
    await shot('UJ-02.S80', 'YearReportTemplate');

    await openBlock(page, 'Besondere Wochen und Anlässe', 'Text der Schule');
    // The placeholder goes in at the cursor, in the middle of the text, and can be taken back like any typing.
    const text = page.getByTestId('yr.panel.text');
    await text.fill('Im Juni verbrachte  mit der ganzen Schule eine Projektwoche zum Thema Wasser.');
    await text.evaluate((e: HTMLTextAreaElement) => e.setSelectionRange(19, 19));
    await page.getByTestId('yr.placeholder').getByText('{Vorname}', { exact: true }).click();
    await expect(text).toHaveValue(WEEKS);
    await text.press('ControlOrMeta+z');
    await expect(text).toHaveValue(WEEKS.replace('{Vorname}', ''));
    await page.getByTestId('yr.placeholder').getByText('{Vorname}', { exact: true }).click();
    await expect(page.getByTestId('yr.panel.text')).toHaveValue(WEEKS);
    await page.getByTestId('yr.panel.text').blur();
    await expect(page.getByTestId('yr.panel.text.status')).toHaveText(/^Gespeichert um /);
    await expect(page.getByTestId('yr.panel.example')).toHaveText(
      'Im Juni verbrachte Mia mit der ganzen Schule eine Projektwoche zum Thema Wasser.',
    );
    if (await page.getByTestId('yr.block.close').isVisible()) await page.getByTestId('yr.block.close').click();
    await expect(weeks.getByTestId('yr.block.empty')).toHaveCount(0);

    // The people: a teacher and a member of the care staff for one field each, the proposal for the team and one more.
    await page.getByTestId('yr.tab.people').click();
    const named = (name: string) => page.getByTestId('yr.named.block').filter({ hasText: name });
    await named('Gruppencoaching')
      .getByTestId('yr.person.add')
      .selectOption({ label: 'Daniel Ryser · Lehrperson · Coach' });
    await expect(named('Gruppencoaching').getByTestId('yr.person.name')).toHaveText(['Daniel Ryser']);
    await named('Beobachtungen')
      .getByTestId('yr.person.add')
      .selectOption({ label: 'Claudia Schmid · Betreuungsperson' });
    await expect(named('Beobachtungen').getByTestId('yr.person.name')).toHaveText(['Claudia Schmid']);
    const team = page.getByTestId('yr.team');
    await expect(team.getByTestId('yr.team.teachers')).toBeChecked();
    await expect(team.getByTestId('yr.team.care')).not.toBeChecked();
    await team.getByTestId('yr.team.propose').click();
    await expect(team.getByTestId('yr.person.name')).toHaveText(['Daniel Ryser', 'Petra Lang']);
    await team.getByTestId('yr.person.add').selectOption({ label: 'Ruth Ammann · Lehrperson' });
    await expect(team.getByTestId('yr.person.name')).toHaveText(['Daniel Ryser', 'Petra Lang', 'Ruth Ammann']);
    await shot('UJ-02.S80', 'YearReportTemplate');

    // The guide is the school's too, and the report of a made-up child shows what stands there now.
    await page.getByTestId('yr.tab.guide').click();
    await expect(page.getByTestId('yr.guide.text')).toHaveValue(/^Schreibe in der Vergangenheit/);
    await page.getByTestId('yr.template.preview').click();
    const article = page.getByTestId('yr.article');
    await expect(article.getByTestId('yr.article.title')).toHaveText('Jahresbericht Mia Muster');
    await expect(article).toContainText('Schuljahr 2026/27');
    await expect(article.getByTestId('yr.article.section')).toContainText(['Lernen und Arbeiten', 'Schlusswort']);
    await expect(article.getByTestId('yr.article.text').first()).toHaveText(
      'Mia Muster kam am 15. August 2023 an unsere Schule (Spiel-Schule).',
    );
    await expect(article).not.toContainText('Mittelstufe');
    // The same for a boy and with the first name.
    await expect(article).toContainText('Sie setzte sich eigene Ziele');
    await page.getByRole('button', { name: 'einen Jungen' }).click();
    await expect(article).toContainText('Er setzte sich eigene Ziele');
    await page.getByRole('button', { name: 'Vorname statt sie/er' }).click();
    await expect(article).toContainText('Mia setzte sich eigene Ziele');
    await shot('UJ-02.S80', 'YearReportTemplate');

    // One audit row per change with the school's own words; nobody is told.
    await page.goto('/audit');
    await expect(page.getByTestId('audit.row').filter({ hasText: 'Mittelstufe · Lernwil, neue Vorlage' })).toHaveCount(
      1,
    );
    await expect(
      page.getByTestId('audit.row').filter({ hasText: 'Mittelstufe · Lernwil, Abschnitt: Zum Schluss → Schlusswort' }),
    ).toHaveCount(1);
    await expect(page.getByTestId('shell.bell.count')).toHaveCount(0);

    // No report was begun with it, so the template can go again.
    await page.goto('/year-reports/templates');
    await page.getByTestId('yr.templates.open').click();
    await page.getByTestId('yr.template.delete').click();
    await expect(page.getByTestId('yr.delete')).toContainText('Vorlage Mittelstufe · Lernwil löschen?');
    await page.getByTestId('yr.delete.yes').click();
    await expect(page.getByTestId('yr.templates.none')).toBeVisible();

    // Denied: the secretary and the coach have no template, not even through the raw client.
    for (const who of [ANDREA, RYSER]) {
      const other = await enter(await newPage(), server, mail, who);
      const answer = await answerOf(other, server, (rpc) =>
        firstValueFrom(rpc.transport.request(templates, templates.methods.listYearReportTemplates, {})),
      );
      expect(answer).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
    }
  });

  test('Karin Tobler pastes five lines for Ziele: new, known and wrong ones are named, nothing is saved before the last is right @UJ-02.S81 @phone', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await onDay(server, TEMPLATE_DAY);
    await enter(page, server, mail, KARIN);
    const id = await withRpc(page, server, async (rpc) => {
      await schoolWithLevels(rpc);
      return createTemplate(rpc, 'Mittelstufe', 'Lernwil');
    });
    await page.goto(`/year-reports/templates/${id}`);
    await openBlock(page, 'Lernen und Arbeiten', 'Ziele');
    await expect(page.getByTestId('yr.sentence')).toHaveCount(3);
    await page.getByTestId('yr.sentences.paste').click();
    const paste = (last: string) =>
      page
        .getByTestId('yr.paste.text')
        .fill(
          [
            'plante die eigenen Ziele jede Woche neu.',
            '- erreichte {ihre/seine/die} Ziele mit etwas Geduld.',
            '',
            'setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.',
            last,
          ].join('\n'),
        );
    await paste('freute sich über {Vornahme}s Erfolge.');
    const lines = page.getByTestId('yr.line');
    await expect(lines).toHaveCount(4);
    await expect(lines.nth(0).getByTestId('yr.line.state')).toHaveText('Neu');
    await expect(lines.nth(1).getByTestId('yr.line.text')).toHaveText(
      'erreichte {ihre/seine/die} Ziele mit etwas Geduld.',
    );
    await expect(lines.nth(1).getByTestId('yr.line.example')).toHaveText('Sie erreichte ihre Ziele mit etwas Geduld.');
    await expect(lines.nth(2).getByTestId('yr.line.state')).toHaveText('Steht schon in der Liste');
    await expect(lines.nth(3).getByTestId('yr.line.problem')).toHaveText(
      '{Vornahme} gibt es nicht. Meinst du {Vorname}?',
    );
    await expect(page.getByTestId('yr.paste.status')).toHaveText(
      'Noch 1 Zeile mit einem Fehler. Es ist nichts gespeichert.',
    );
    await expect(page.getByTestId('yr.paste.add')).toBeDisabled();
    await shot('UJ-02.S81', 'YearReportTemplate');
    await paste('freute sich über {ihre/seine} Erfolge.');
    await expect(lines.nth(3).getByTestId('yr.line.problem')).toHaveText(
      'Es fehlt die dritte Form, wenn der Vorname steht: {ihre/seine/…}',
    );
    await paste('freute sich über {ihre/seine/die} Erfolge.');
    await expect(page.getByTestId('yr.line.problem')).toHaveCount(0);
    await expect(page.getByTestId('yr.paste.add')).toHaveText('3 Sätze einfügen');
    await page.getByTestId('yr.paste.add').click();
    await expect(page.getByTestId('yr.sentence')).toHaveCount(6);
    const examples = page.getByTestId('yr.sentence.example');
    await expect(examples.nth(4)).toHaveText('Sie erreichte ihre Ziele mit etwas Geduld.');

    // The examples follow how a sentence begins.
    await page.getByRole('group', { name: 'Beginnt mit' }).getByRole('button', { name: 'Vorname' }).click();
    await expect(examples.nth(4)).toHaveText('Mia erreichte ihre Ziele mit etwas Geduld.');
    await page.getByRole('group', { name: 'Beginnt mit' }).getByRole('button', { name: 'sie/er' }).click();
    await expect(examples.nth(4)).toHaveText('Sie erreichte ihre Ziele mit etwas Geduld.');

    // One sentence is changed with the placeholder put in at the cursor.
    await page.getByTestId('yr.sentence').nth(3).getByTestId('yr.sentence.open').click();
    await page.getByTestId('yr.sentence.edit').fill('plante jede Woche neu mit ');
    await page.getByTestId('yr.placeholder').getByText('{Vorname}', { exact: true }).click();
    await expect(page.getByTestId('yr.sentence.edit')).toHaveValue('plante jede Woche neu mit {Vorname}');
    await page.getByTestId('yr.sentence.save').click();
    await expect(page.getByTestId('yr.sentence.edit.status')).toHaveText(/^Gespeichert um /);
    await page.getByTestId('yr.sentence.close').click();
    await expect(examples.nth(3)).toHaveText('Sie plante jede Woche neu mit Mia');
    await expect(page.getByTestId('yr.sentence').nth(3).getByTestId('yr.sentence.open')).toBeFocused();

    // One more by hand, with all three forms before it is saved; the same sentence twice is refused with its reason.
    await page.getByTestId('yr.sentences.add').click();
    await page.getByTestId('yr.paste.text').fill('half {ihren/seinen/den} Freunden.');
    await expect(page.getByTestId('yr.line.example')).toHaveText('Sie half ihren Freunden.');
    await expect(page.getByTestId('yr.line.example.other')).toHaveText([
      'Er half seinen Freunden.',
      'Mia half den Freunden.',
    ]);
    await page.getByTestId('yr.paste.add').click();
    await expect(page.getByTestId('yr.sentence')).toHaveCount(7);
    await page.getByTestId('yr.sentence').nth(6).getByTestId('yr.sentence.open').click();
    await page.getByTestId('yr.sentence.edit').fill('freute sich über {ihre/seine/die} Erfolge.');
    await page.getByTestId('yr.sentence.save').click();
    await expect(page.getByTestId('yr.sentence.edit.error')).toHaveText('Dieser Satz steht schon in der Liste.');
    await page.getByTestId('yr.sentence.close').click();
    await page.getByTestId('yr.leave.go').click();
    await expect(examples.nth(6)).toHaveText('Sie half ihren Freunden.');
    await shot('UJ-02.S81', 'YearReportTemplate');
  });
});
