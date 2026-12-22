import { firstValueFrom } from 'rxjs';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { ABORTED, PERMISSION_DENIED, answerOf } from '../../fixtures/evaluation';
import { slowRequests } from '../../fixtures/slow-answers';
import {
  ANDREA,
  KARIN,
  LUKAS,
  PETRA,
  RYSER,
  WRITING_DAY,
  enter,
  fieldOf,
  getReport,
  onDay,
  openReport,
  reportWorld,
  reports,
  saveField,
} from '../../fixtures/year-report';

// UJ-02.S82, S83, E80 (slice 6B.2, feature learning, boards YearReports, YearReport, PersonEdit and PersonDetail; REQ-CUST-ACAD-071,
// REQ-CUST-GOV-046): Daniel Ryser writes the reports of his coachees on 2027-06-07, and Petra Lang of the team writes with him.

test.describe('UJ-02 one child’s year report', () => {
  test('Daniel Ryser writes Julia’s report: sentences, an edited one, one left out, a standard text changed and set back, the guide beside the text @UJ-02.S82 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, WRITING_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    await enter(page, server, mail, RYSER);
    await page.goto('/');
    await page.getByTestId('shell.nav.reports').click();
    await expect(page.getByTestId('yr.list.count')).toHaveText('9 Berichte');
    const row = page.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' });
    await expect(row.getByTestId('yr.row.progress')).toHaveText('4 von 11 Teilen');
    await expect(row).toContainText('6. Klasse · 5./6. Klasse');
    await shot('UJ-02.S82', 'YearReports');
    await row.getByTestId('yr.row.open').click();
    await expect(page.getByTestId('yr.report.title')).toHaveText('Julia Widmer');
    await expect(page.getByTestId('yr.report.progress')).toHaveText('4 von 11 geschrieben');
    await expect(page.getByTestId('yr.report.meta')).toHaveText('6. Klasse · 5./6. Klasse · Coach Daniel Ryser');

    const opening = await fieldOf(page, 'Einstiegssatz');
    await expect(opening.getByTestId('yr.field.shown')).toHaveText(
      'Julia Widmer kam am 15. August 2022 an unsere Schule (Spiel-Schule).',
    );
    await expect(opening.getByTestId('yr.field.filled')).toHaveText([
      'Julia',
      'Widmer',
      '15. August 2022',
      'Spiel-Schule',
    ]);
    await expect(opening.getByTestId('yr.field.state')).toHaveText('Automatisch');

    const interest = await fieldOf(page, 'Interesse');
    await expect(interest.getByTestId('yr.choice')).toHaveCount(3);
    await interest.getByTestId('yr.choice').nth(1).click();
    await expect(interest.getByTestId('yr.field.shown')).toHaveText(
      'Julia war an vielen Themen interessiert und arbeitete gerne mit.',
    );
    const goals = await fieldOf(page, 'Ziele');
    await goals.getByTestId('yr.choice').nth(1).click();
    await expect(goals.getByTestId('yr.field.shown')).toHaveText(
      'Sie setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.',
    );
    await expect(goals.getByTestId('yr.field.other')).toBeFocused();
    await goals.getByTestId('yr.field.edit').click();
    const text = goals.getByTestId('yr.field.text');
    await expect(text).toBeFocused();
    await text.pressSequentially(' Besonders wichtig war ihr das Lesen.');
    // *Fertig bearbeitet* saves what is typed before it closes.
    await goals.getByTestId('yr.field.done').click();
    await expect(goals.getByTestId('yr.field.shown')).toHaveText(
      'Sie setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran. Besonders wichtig war ihr das Lesen.',
    );
    await expect(goals.getByTestId('yr.field.state')).toHaveText('Angepasst');

    const practice = await fieldOf(page, 'Üben');
    await practice.getByTestId('yr.field.omit').click();
    await expect(practice.getByTestId('yr.field.state')).toHaveText('Weggelassen');
    await expect(practice.getByTestId('yr.field.takeBack')).toHaveText('Wieder aufnehmen');
    await expect(practice.getByTestId('yr.choice')).toHaveCount(0);
    // Three of seven open parts are done: two sentences and the one left out.
    await expect(page.getByTestId('yr.report.progress')).toHaveText('7 von 11 geschrieben');
    await shot('UJ-02.S82', 'YearReport');

    // The text of the school for the special weeks, changed for Julia and set back.
    const weeks = page.getByTestId('yr.chapter').filter({ hasText: 'Besondere Wochen und Anlässe' });
    if (!(await weeks.getByTestId('yr.field').isVisible())) await weeks.locator('summary').click();
    await weeks.getByTestId('yr.field.edit').click();
    await weeks.getByTestId('yr.field.text').fill('Julia leitete in der Projektwoche eine Gruppe.');
    await weeks.getByTestId('yr.field.text').blur();
    await expect(weeks.getByTestId('yr.field.state')).toHaveText('Angepasst');
    await weeks.getByTestId('yr.field.reset').click();
    await expect(weeks.getByTestId('yr.field.shown')).toHaveText(
      'Im Juni verbrachte Julia mit der ganzen Schule eine Projektwoche zum Thema Wasser.',
    );
    await expect(weeks.getByTestId('yr.field.state')).toHaveText('Automatisch');

    // The guide is one click away also at the end of the report, and opens in view; what is typed and not saved yet stays.
    const closing = await fieldOf(page, 'Persönlicher Schlusssatz');
    await closing.getByTestId('yr.field.text').fill('Wir wünschen Julia einen guten Start.');
    await expect(page.getByTestId('yr.report.guide')).toBeInViewport();
    await page.getByTestId('yr.report.guide').click();
    await expect(page.getByTestId('yr.guide.shown')).toBeInViewport();
    await expect(page.getByTestId('yr.guide.shown')).toContainText('Schreibe in der Vergangenheit');
    await expect(closing.getByTestId('yr.field.text')).toHaveValue('Wir wünschen Julia einen guten Start.');
    await expect(closing.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
    await page.getByTestId('yr.guide.close').click();
    await expect(page.getByTestId('yr.report.guide')).toBeFocused();
    await page.getByTestId('yr.report.guide').click();
    await shot('UJ-02.S82', 'YearReport');
    await page.reload();
    await expect((await fieldOf(page, 'Persönlicher Schlusssatz')).getByTestId('yr.field.text')).toHaveValue(
      'Wir wünschen Julia einen guten Start.',
    );
    await expect(page.getByTestId('shell.bell.count')).toHaveCount(0);

    // Back in the list with its filter, at her row.
    await page.getByTestId('yr.report.back').click();
    await expect(
      page.getByTestId('yr.row').filter({ hasText: 'Julia Widmer' }).getByTestId('yr.row.open'),
    ).toBeFocused();

    // Denied: a teacher outside the team, the secretary and Julia's mother.
    const get = (rpc: Parameters<typeof getReport>[0]) => getReport(rpc, w.julia);
    for (const who of [LUKAS, ANDREA, 'katrin.widmer@example.ch']) {
      const other = await enter(await newPage(), server, mail, who);
      expect(await answerOf(other, server, get), who).toMatch(new RegExp(`^${PERMISSION_DENIED}:`));
    }
  });

  test('Levin: the coach ticks Vorname statt sie/er, the office enters the day he came; unedited texts follow live, an edited one is to be checked, nobody else learns of the tick @UJ-02.S83 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, WRITING_DAY);
    const andrea = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, andrea);
    await enter(page, server, mail, RYSER);
    await withRpc(page, server, async (rpc) => {
      await saveField(rpc, w.levin, 'Ziele', 1);
      await saveField(rpc, w.levin, 'Verstehen', { $case: 'text', text: 'Er verstand Neues schnell.' });
    });
    const petra = await enter(await newPage(), server, mail, PETRA);
    await openReport(petra, w.levin, 'Levin Kaufmann');
    await openReport(page, w.levin, 'Levin Kaufmann');
    const opening = await fieldOf(page, 'Einstiegssatz');
    await expect(opening.getByTestId('yr.field.state')).toHaveText('Offen');
    await expect(opening.getByTestId('yr.field.entered')).toContainText('Eintritt prüfen');
    await expect(opening.getByTestId('yr.field.shown')).toHaveCount(0);
    await expect(opening).not.toContainText('2026');
    await expect(opening.getByTestId('yr.field.person')).toHaveText('Personenseite von Levin');
    await shot('UJ-02.S83', 'YearReport');
    await expect((await fieldOf(page, 'Ziele')).getByTestId('yr.field.shown')).toHaveText(
      'Er setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.',
    );

    await server.clock.advance('1m');
    await expect(page.getByTestId('yr.facts')).toContainText('Angaben zu Levin');
    await page.getByTestId('yr.facts.firstName').check();
    const now = 'Levin setzte sich gemeinsam mit uns Ziele und arbeitete selbständig daran.';
    await expect((await fieldOf(page, 'Ziele')).getByTestId('yr.field.shown')).toHaveText(now);
    await expect((await fieldOf(petra, 'Ziele')).getByTestId('yr.field.shown')).toHaveText(now);
    await expect((await fieldOf(page, 'Verstehen')).getByTestId('yr.field.shown')).toHaveText(
      'Er verstand Neues schnell.',
    );
    await expect(page.getByTestId('yr.report.check')).toContainText(
      'Name oder Form hat geändert. 1 Text wurde von Hand bearbeitet, bitte prüfen.',
    );
    await page.getByTestId('yr.report.check.go').click();
    await expect(await fieldOf(page, 'Verstehen')).toBeFocused();
    await shot('UJ-02.S83', 'YearReport');
    // Petra Lang sees the texts, neither the tick nor the note.
    await expect(petra.getByTestId('yr.facts')).toHaveCount(0);
    await expect(petra.getByTestId('yr.report.check')).toHaveCount(0);

    // The office sees the tick and enters the day.
    const office = await enter(await newPage(), server, mail, ANDREA);
    await office.goto(`/people/${w.levin}`);
    await expect(office.getByTestId('people.person.reportFirstName')).toHaveText('Ja');
    await expect(office.getByTestId('people.person.enteredOn')).toHaveText('unbekannt');
    await shot('UJ-02.S83', 'PersonDetail', office);
    await office.goto(`/people/${w.levin}/edit`);
    await expect(office.getByTestId('people.edit.reportFirstName')).toBeChecked();
    await office.getByTestId('people.edit.enteredOn').fill('16.08.2023');
    await shot('UJ-02.S83', 'PersonEdit', office);
    await office.getByTestId('people.edit.save').click();
    await expect(office.getByTestId('people.person.enteredOn')).toHaveText('16.08.2023');
    await expect(office.getByTestId('people.person.stats.sex')).toHaveText('männlich');
    const text = 'Levin Kaufmann kam am 16. August 2023 an unsere Schule (Spiel-Schule).';
    await expect((await fieldOf(page, 'Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(text);
    await expect((await fieldOf(petra, 'Einstiegssatz')).getByTestId('yr.field.shown')).toHaveText(text);

    // The person page a teacher reads has the day and not the tick, also not through the raw client.
    await petra.goto(`/student/${w.levin}`);
    await expect(petra.getByTestId('people.read.enteredOn')).toHaveText('16.08.2023');
    await expect(petra.locator('.sk-main')).not.toContainText('Vorname statt');
    const form = (await withRpc(petra, server, (rpc) => getReport(rpc, w.levin))).form;
    expect(form).toBeUndefined();
    const tick = await answerOf(petra, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(reports, reports.methods.setFirstNameForm, {
          idempotencyKey: crypto.randomUUID(),
          studentId: w.levin,
          firstName: false,
        }),
      ),
    );
    expect(tick).toBe(`${PERMISSION_DENIED}:tick`);

    // One audit row each, of the tick only that it changed; nobody is told.
    await andrea.goto('/audit');
    const trail = andrea.getByTestId('audit.row').filter({ hasText: 'Levin Kaufmann' });
    await expect(trail.filter({ hasText: 'Im Bericht Vorname statt sie/er' })).toHaveCount(1);
    await expect(trail.filter({ hasText: 'Eintritt in die Schule' })).toContainText('16.08.2023');
    await expect(page.getByTestId('shell.bell.count')).toHaveCount(0);
  });

  test('two people in one field: the second save is refused, the typed text stays with the saved one below it, and he decides @UJ-02.E80', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await onDay(server, WRITING_DAY);
    const karin = await enter(await newPage(), server, mail, KARIN);
    const w = await reportWorld(server, karin);
    const petra = await enter(await newPage(), server, mail, PETRA);
    const requests = await slowRequests(page);
    await enter(page, server, mail, RYSER);
    await openReport(petra, w.julia, 'Julia Widmer');
    await openReport(page, w.julia, 'Julia Widmer');
    const mine = await fieldOf(page, 'Persönlicher Schlusssatz');
    const hers = await fieldOf(petra, 'Persönlicher Schlusssatz');

    // What he types is on its way, but Petra Lang's text reaches the server first. Other parts of his page change live meanwhile.
    requests.hold();
    await mine.getByTestId('yr.field.text').pressSequentially('Julia war');
    await hers.getByTestId('yr.field.text').fill('Wir wünschen Julia einen guten Start.');
    await hers.getByTestId('yr.field.text').blur();
    await expect(hers.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
    await expect(mine.getByTestId('yr.field.text')).toHaveValue('Julia war');
    await mine.getByTestId('yr.field.text').pressSequentially(' uns eine Freude.');
    await mine.getByTestId('yr.field.text').blur();
    await expect(mine.getByTestId('yr.field.text.status')).toHaveText('Wird gespeichert …');
    requests.release();

    const conflict = mine.getByTestId('yr.field.text.conflict');
    await expect(conflict).toContainText(
      'Nicht gespeichert: Inzwischen hat Petra Lang diesen Text geändert. Dein Text steht noch hier.',
    );
    await expect(conflict.getByTestId('yr.field.text.other')).toHaveText('Wir wünschen Julia einen guten Start.');
    await expect(mine.getByTestId('yr.field.text')).toHaveValue('Julia war uns eine Freude.');
    await shot('UJ-02.E80', 'YearReport');
    await conflict.getByTestId('yr.field.text.keep').click();
    await expect(mine.getByTestId('yr.field.text.status')).toHaveText('Gespeichert um 14:02');
    await expect(hers.getByTestId('yr.field.text')).toHaveValue('Julia war uns eine Freude.');

    // Live, a text of hers that he is not in changes; one he is in is offered to him, also while he has typed nothing.
    await withRpc(petra, server, (rpc) => saveField(rpc, w.julia, 'Interesse', 0));
    await expect((await fieldOf(page, 'Interesse')).getByTestId('yr.field.shown')).toHaveText(
      /^Julia war an fast allen/,
    );
    await mine.getByTestId('yr.field.text').focus();
    await withRpc(petra, server, (rpc) =>
      saveField(rpc, w.julia, 'Persönlicher Schlusssatz', { $case: 'text', text: 'Danke, Julia.' }),
    );
    await expect(conflict).toContainText('Petra Lang hat diesen Text eben geändert.');
    await expect(mine.getByTestId('yr.field.text')).toHaveValue('Julia war uns eine Freude.');
    await mine.getByTestId('yr.field.text').blur();
    await expect(mine.getByTestId('yr.field.text')).toHaveValue('Danke, Julia.');

    // What cannot be saved is asked for before he leaves the page, and he may stay.
    await mine.getByTestId('yr.field.text').fill('x'.repeat(1501));
    await page.getByTestId('yr.report.back').click();
    await expect(page.getByTestId('yr.leave')).toContainText('Nicht gespeichert: Dein Text geht verloren');
    await expect(page.getByTestId('yr.leave.stay')).toBeFocused();
    await shot('UJ-02.E80', 'YearReport');
    await page.getByTestId('yr.leave.stay').click();
    await expect(mine.getByTestId('yr.field.text')).toHaveValue('x'.repeat(1501));
    await expect(mine.getByTestId('yr.field.text.error')).toHaveText('Höchstens 1500 Zeichen.');

    // The raw call on an old version is refused in the same way.
    const old = await answerOf(petra, server, async (rpc) => {
      const r = await getReport(rpc, w.julia);
      const f = r.sections.flatMap((s) => s.fields).find((x) => x.name === 'Persönlicher Schlusssatz')!;
      await firstValueFrom(
        rpc.transport.request(reports, reports.methods.saveYearReportField, {
          idempotencyKey: crypto.randomUUID(),
          studentId: w.julia,
          academicYearId: r.academicYearId,
          key: f.key,
          rowVersion: f.rowVersion - 1n,
          change: { $case: 'text', text: 'zu spät' },
        }),
      );
    });
    expect(old).toBe(`${ABORTED}:stale`);
  });
});
