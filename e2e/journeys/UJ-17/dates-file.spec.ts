import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { expect, test } from '../../fixtures';
import { LERNWIL, SPIELHAUSEN, dateCard, dates, listDates, openDates, writeDates } from '../../fixtures/dates';
import { notices, noticeTexts } from '../../fixtures/decide';
import { bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { codeOf, withRpc } from '../../fixtures/health';
import { SANDRA_EMAIL, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { createNextYear } from '../../fixtures/next-school-year';
import { createYear } from '../../fixtures/school-year';
import { seed } from '../../fixtures/seed';

// UJ-17.S152 to S155, E147: the holidays from a calendar file and the letter with the dates (REQ-CUST-COMM-023, -024; boards DateImport, DateLetter). The day is
// Monday 11.01.2027. What a draft changes and how a file is compared: Go test UJ-17.E146; whose dates stand in a letter: UJ-17.E148.

const { mirjam } = seed.people;

/** A calendar file of whole days: the UID, the title and the first and the day after the last one. */
const ics = (...entries: readonly (readonly [string, string, string, string])[]) => ({
  name: 'ferien.ics',
  mimeType: 'text/calendar',
  buffer: Buffer.from(
    [
      'BEGIN:VCALENDAR',
      'VERSION:2.0',
      ...entries.flatMap(([uid, title, first, end]) => [
        'BEGIN:VEVENT',
        `UID:${uid}`,
        `SUMMARY:${title}`,
        `DTSTART;VALUE=DATE:${first}`,
        `DTEND;VALUE=DATE:${end}`,
        'END:VEVENT',
      ]),
      'END:VCALENDAR',
      '',
    ].join('\r\n'),
  ),
});

const AUTUMN = ['h', 'Herbstferien', '20271011', '20271023'] as const;
const SAINTS = ['a', 'Allerheiligen', '20271101', '20271102'] as const;
const CHRISTMAS = ['w', 'Weihnachtsferien', '20271224', '20280108'] as const;

const entry = (page: Page, title: string) =>
  page.getByTestId('import.entry').filter({ has: page.getByTestId('import.title').getByText(title, { exact: true }) });

test.describe('UJ-17 the holidays from a calendar file and the letter', () => {
  test('the secretary reads the holidays of the canton into the year in preparation, and they hold once they are released @UJ-17.S152 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    const karin = await newPage();
    await useSession(karin, 'karin');
    await createYear(karin, server);
    await useSession(page, 'andrea');
    await page.goto('/');
    await openDates(page);
    await page.getByTestId('dates.year').selectOption({ label: '2027/28' });
    await expect(page.getByTestId('dates.empty')).toBeVisible();
    await page.getByTestId('dates.import').click();
    await expect(page.getByTestId('import.year').locator('option:checked')).toHaveText('2027/28');
    await page
      .getByTestId('import.input')
      .setInputFiles(ics(AUTUMN, SAINTS, CHRISTMAS, ['s', 'Sportferien', '20270208', '20270213']));
    await expect(page.getByTestId('import.outside')).toHaveText(
      '1 Eintrag gehört nicht zu diesem Schuljahr und steht nicht hier.',
    );
    await expect(page.getByTestId('import.title')).toHaveText(['Herbstferien', 'Allerheiligen', 'Weihnachtsferien']);
    await expect(page.getByTestId('import.days')).toHaveText([
      'Mo, 11.10. – Fr, 22.10.2027',
      'Mo, 01.11.2027',
      'Fr, 24.12.2027 – Fr, 07.01.2028',
    ]);
    await expect(page.getByTestId('import.state')).toHaveText(['Neu', 'Neu', 'Neu']);
    // One entry is not taken.
    await entry(page, 'Allerheiligen').getByTestId('import.tick').uncheck();
    await expect(page.getByTestId('import.take')).toHaveText('2 Einträge als Entwurf übernehmen');
    await shot('UJ-17.S152', 'DateImport');
    await page.getByTestId('import.take').click();
    await expect(page.getByTestId('import.done')).toContainText('2 Entwürfe stehen unter den Terminen von 2027/28.');
    await page.getByTestId('import.toDates').click();
    await expect(page.getByTestId('dates.year').locator('option:checked')).toHaveText('2027/28');
    await expect(page.getByTestId('date.title')).toHaveText(['Herbstferien', 'Weihnachtsferien']);
    await expect(page.getByTestId('date.draft')).toHaveCount(2);
    await expect(page.getByTestId('dates.releaseAll')).toHaveCount(0);

    // Until the release the calendar of the school does not have them; it is the school admin's.
    await karin.goto('/dates');
    await karin.getByTestId('dates.year').selectOption({ label: '2027/28' });
    await expect(karin.getByTestId('dates.drafts')).toContainText('2 Entwürfe.');
    await dateCard(karin, 'Herbstferien').getByTestId('date.edit').click();
    await expect(karin.getByTestId('date.form.staysDraft')).toContainText('Bleibt ein Entwurf');
    await karin.getByTestId('date.form.note').fill('Der Hort ist offen.');
    await karin.getByTestId('date.form.save').click();
    await expect(dateCard(karin, 'Herbstferien').getByTestId('date.note')).toHaveText('Der Hort ist offen.');
    await expect(dateCard(karin, 'Herbstferien').getByTestId('date.draft')).toBeVisible();
    await karin.getByTestId('dates.releaseAll').click();
    await expect(karin.getByTestId('dates.saved')).toHaveText(
      '2 Termine freigegeben. Die Familien und das Team sehen sie jetzt.',
    );
    await expect(karin.getByTestId('date.draft')).toHaveCount(0);
    // Live on the page of the secretary.
    await expect(page.getByTestId('date.draft')).toHaveCount(0);
  });

  test('the same file adds nothing, a new one changes only what the school did not edit @UJ-17.S153', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await createNextYear(page, server);
    // No child is enrolled in the new year yet, so the team hears of it: Lukas Meier.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await page.goto('/dates');
    await page.getByTestId('dates.year').selectOption({ label: '2027/28' });
    await page.getByTestId('dates.import').click();
    await page.getByTestId('import.input').setInputFiles(ics(AUTUMN, SAINTS, CHRISTMAS));
    await page.getByTestId('import.take').click();
    await page.getByTestId('import.toDates').click();
    await page.getByTestId('dates.releaseAll').click();
    await expect(page.getByTestId('dates.saved')).toHaveText(
      '3 Termine freigegeben. Die Familien und das Team sehen sie jetzt.',
    );
    // The release of holidays has no notice of its own.
    await server.quiesce();
    expect(await notices(mail, seed.people.lukas.email)).toHaveLength(0);
    await dateCard(page, 'Allerheiligen').getByTestId('date.edit').click();
    await page.getByTestId('date.form.title').fill('Allerheiligen, schulfrei');
    await page.getByTestId('date.form.save').click();
    await expect(dateCard(page, 'Allerheiligen, schulfrei')).toBeVisible();

    await page.getByTestId('dates.import').click();
    await page.getByTestId('import.input').setInputFiles(ics(AUTUMN, SAINTS, CHRISTMAS));
    await expect(page.getByTestId('import.state')).toHaveText(['Unverändert', 'Von euch bearbeitet', 'Unverändert']);
    await expect(page.getByTestId('import.take')).toBeDisabled();
    // The canton moves the autumn holidays by a week.
    await page
      .getByTestId('import.input')
      .setInputFiles(ics(['h', 'Herbstferien', '20271018', '20271030'], SAINTS, CHRISTMAS));
    await expect(entry(page, 'Herbstferien').getByTestId('import.state')).toHaveText('Geändert');
    await expect(entry(page, 'Herbstferien').getByTestId('import.tick')).toBeChecked();
    await expect(entry(page, 'Herbstferien').getByTestId('import.current')).toHaveText(
      'Bei euch: Herbstferien, Mo, 11.10. – Fr, 22.10.2027',
    );
    await expect(entry(page, 'Allerheiligen').getByTestId('import.tick')).not.toBeChecked();
    await expect(entry(page, 'Weihnachtsferien').getByTestId('import.tick')).toHaveCount(0);
    await shot('UJ-17.S153', 'DateImport');
    await page.getByTestId('import.take').click();
    await page.getByTestId('import.toDates').click();
    // The holiday holds until the draft is released; then it moves and tells the families.
    await expect(page.getByTestId('date.changes')).toHaveText(
      'Ändert «Herbstferien», bisher Mo, 11.10. – Fr, 22.10.2027. Es gilt erst nach der Freigabe.',
    );
    await expect(dateCard(page, 'Herbstferien')).toHaveCount(2);
    // Meanwhile somebody writes a remark at the holiday that holds: the draft does not overwrite it without a choice.
    const held = dateCard(page, 'Herbstferien').filter({ hasNot: page.getByTestId('date.draft') });
    await held.getByTestId('date.edit').click();
    await page.getByTestId('date.form.note').fill('Der Hort ist offen.');
    await page.getByTestId('date.form.save').click();
    await expect(page.getByTestId('date.outdated')).toContainText('Was soll gelten?');
    await expect(page.getByTestId('dates.releaseAll')).toBeDisabled();
    await shot('UJ-17.S153', 'Dates');
    await page.getByTestId('date.outdated.take').click();
    await expect(dateCard(page, 'Herbstferien')).toHaveCount(1);
    await expect(dateCard(page, 'Herbstferien').getByTestId('date.days')).toHaveText('Mo, 18.10. – Fr, 29.10.2027');
    await expect(dateCard(page, 'Herbstferien').getByTestId('date.moved')).toHaveText('verschoben vom 11.10.–22.10.');
    expect(await noticeTexts(teacher)).toEqual(['Herbstferien: neu 18.10.–29.10.2027 (bisher 11.10.–22.10.2027)']);
  });

  test('a file that is none, one that repeats itself, and the calls of those who may not @UJ-17.E147', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.goto('/dates');
    // Without a next school year the button stands there and says why it does nothing.
    await expect(page.getByTestId('dates.copyAll')).toBeDisabled();
    await expect(page.getByTestId('dates.noCopy')).toContainText(
      'Das nächste Schuljahr ist noch nicht angelegt. Lege es zuerst in den Einstellungen unter «Schuljahr und Ferien» an.',
    );
    await shot('UJ-17.E147', 'Dates');
    await page.getByTestId('dates.noCopy.settings').click();
    await expect(page).toHaveURL('/settings');
    await page.goto('/dates/import');
    const input = page.getByTestId('import.input');
    await input.setInputFiles({ name: 'ferien.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.7') });
    await expect(page.getByTestId('import.problem')).toContainText('Das ist keine Kalenderdatei.');
    const repeats = ics(AUTUMN);
    repeats.buffer = Buffer.from(repeats.buffer.toString().replace('END:VEVENT', 'RRULE:FREQ=YEARLY\r\nEND:VEVENT'));
    await input.setInputFiles(repeats);
    await expect(page.getByTestId('import.problem')).toContainText('ein Eintrag, der sich wiederholt (RRULE)');
    await input.setInputFiles({ name: 'x.ics', mimeType: 'text/calendar', buffer: Buffer.alloc(160 * 1024) });
    await expect(page.getByTestId('import.problem')).toContainText('Die Datei ist zu gross.');
    await shot('UJ-17.E147', 'DateImport');
    await input.setInputFiles(ics(AUTUMN));
    await expect(page.getByTestId('import.empty')).toHaveText('In dieser Datei steht nichts für dieses Schuljahr.');

    const [andrea, lukas, mother] = [await newPage(), await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await signIn(mother, server, mail, mirjam.email);
    await lukas.goto('/dates/import');
    await expect(lukas).not.toHaveURL('/dates/import');
    const denied = GrpcStatus.PERMISSION_DENIED;
    for (const who of [andrea, lukas, mother])
      await withRpc(who, server, async (rpc) => {
        const { yearId } = await listDates(rpc);
        const idempotencyKey = crypto.randomUUID();
        const [m, send, file] = [dates.methods, rpc.transport, repeats.buffer];
        const letter = { yearId, guardianId: '', studentId: '', siteId: '', levelId: '' };
        const text = { idempotencyKey, yearId, text: 'x', textVersion: 0n };
        expect(await codeOf(firstValueFrom(send.request(dates, m.saveDateLetterText, text)))).toBe(denied);
        const office = [
          await codeOf(firstValueFrom(send.request(dates, m.previewHolidayFile, { yearId, file: ics(AUTUMN).buffer }))),
          await codeOf(firstValueFrom(send.request(dates, m.getDateLetter, letter))),
          await codeOf(firstValueFrom(send.request(dates, m.exportDateLetterPdf, { letter }).pipe(toArray()))),
          await codeOf(
            firstValueFrom(send.request(dates, m.importHolidayFile, { idempotencyKey, yearId, file, choices: [] })),
          ),
        ];
        expect(office).toEqual(
          who === andrea
            ? ['answered', 'answered', 'answered', GrpcStatus.INVALID_ARGUMENT]
            : [denied, denied, denied, denied],
        );
      });
  });

  test('the school admin writes the text once, sees the letter of a site and a level and prints it @UJ-17.S154 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await writeDates(page, server, [
      {
        kind: 'Elternabend',
        title: 'Abend Mitte',
        on: '2027-02-02',
        time: ['19:00', '21:00'],
        place: 'Aula',
        where: [`${SPIELHAUSEN} · Mittelstufe`],
      },
      { kind: 'Elternabend', title: 'Abend Oben', on: '2027-02-03', where: [`${LERNWIL} · Oberstufe`] },
      { kind: 'Spezialdatum', title: 'Teamtag', on: '2027-02-06', team: true },
      { kind: 'Aufführung', title: 'Theater', on: '2027-03-19', draft: true },
    ]);
    await page.goto('/dates/letters');
    await page.getByTestId('letters.view').click();
    await page.getByTestId('letter.edit').click();
    const text = 'Liebe Eltern\n\nDas sind die Termine des Schuljahres.';
    await page.getByTestId('letter.text').fill(text);
    // Typed text is not lost without a question.
    await page.getByTestId('letter.back').click();
    await page.getByTestId('shell.leave.stay').click();
    await page.getByTestId('letter.save').click();
    await expect(page.getByTestId('letter.form')).toHaveCount(0);
    await expect(page.getByTestId('letter.words')).toHaveText(text);
    const own = page.getByTestId('letter.title').filter({ hasText: /Abend|Teamtag|Theater/ });
    await expect(own).toHaveText(['Abend Mitte', 'Abend Oben']);
    await page.getByTestId('letter.site').selectOption({ label: SPIELHAUSEN });
    await page.getByTestId('letter.level').selectOption({ label: 'Mittelstufe' });
    await expect(own).toHaveText(['Abend Mitte']);
    await expect(page.getByTestId('letter.whom')).toHaveText(`${SPIELHAUSEN} · Mittelstufe`);
    await expect(page.getByTestId('letter.title').filter({ hasText: 'Sportferien' })).toBeVisible();
    await shot('UJ-17.S154', 'DateLetter');

    const file = await downloadOf(page, () => page.getByTestId('letter.pdf').click());
    expect(file.suggestedFilename()).toBe('termine-2026-27.pdf');
    const lines = pdfLines(await bytesOf(file));
    for (const line of [
      'Termine des Schuljahres 2026/27',
      `${SPIELHAUSEN} · Mittelstufe`,
      'Das sind die Termine des Schuljahres.',
      'Di, 02.02.2027',
      'Abend Mitte',
      '19:00–21:00 · Aula',
      'Sportferien',
    ])
      expect(lines).toContain(line);
    for (const line of ['Abend Oben', 'Teamtag', 'Theater']) expect(lines).not.toContain(line);
  });

  test('a family gets one letter that names the child at each date @UJ-17.S155', async ({ page, server, shot }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    await writeDates(page, server, [
      { kind: 'Elternabend', title: 'Abend Mitte', on: '2027-02-02', where: [`${SPIELHAUSEN} · Mittelstufe`] },
      { kind: 'Elternabend', title: 'Abend Oben', on: '2027-02-03', where: [`${LERNWIL} · Oberstufe`] },
      { kind: 'Abschlussfest', title: 'Abschlussfest', on: '2027-06-25' },
    ]);
    await useSession(page, 'andrea');
    await page.goto('/dates/letters');
    const family = page
      .getByTestId('letter')
      .filter({ has: page.getByTestId('letter.child').filter({ hasText: 'Leo Keller' }) });
    await family.getByTestId('letter.view').click();
    await expect(page.getByTestId('letter.to')).toHaveText(mirjam.name);
    await expect(page.getByTestId('letter.whom')).toHaveText(
      'Familie von Leo Keller (3./4. Klasse), Norah Keller (OS 7/8)',
    );
    const forWhom = (title: string) =>
      page
        .getByTestId('letter.date')
        .filter({ has: page.getByTestId('letter.title').getByText(title, { exact: true }) })
        .getByTestId('letter.for');
    await expect(forWhom('Abend Mitte')).toHaveText('Für Leo');
    await expect(forWhom('Abend Oben')).toHaveText('Für Norah');
    await expect(forWhom('Abschlussfest')).toHaveText('Für Leo, Norah');
    await expect(page.getByTestId('letter.edit')).toHaveCount(0);
    await shot('UJ-17.S155', 'DateLetter');
    const lines = pdfLines(await bytesOf(await downloadOf(page, () => page.getByTestId('letter.pdf').click())));
    expect(lines).toContain('Familie von Leo Keller (3./4. Klasse), Norah Keller (OS 7/8)');
    expect(lines.filter((l) => l.startsWith('Für '))).toEqual(expect.arrayContaining(['Für Leo', 'Für Norah']));

    // Back on the list the family is ticked, and the tick can be removed.
    await page.getByTestId('letter.back').click();
    await family.getByTestId('letter.tick').click();
    await page.getByTestId('letters.done').click();
    await expect(family.getByTestId('letter.tick')).toContainText('Haken entfernen');
  });

  test('a new date after the release tells whom it is for, and a moved one says from when, a corrected one nothing @UJ-17.S156', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setUpPlaces(page, server);
    const mother = await newPage();
    await signIn(mother, server, mail, mirjam.email);
    await page.goto('/dates');
    const form = (id: string) => page.getByTestId(`date.form.${id}`);
    await page.getByTestId('dates.add').click();
    await form('kind').selectOption({ label: 'Elternabend' });
    await form('from').fill('12.03.2027');
    await page.getByTestId('places.all').uncheck();
    await page.getByRole('group', { name: LERNWIL }).getByLabel('Oberstufe', { exact: true }).check();
    await expect(form('announces')).toHaveText('Alle, für die der Termin gilt, erhalten eine Mitteilung.');
    await form('save').click();
    await expect(page.getByTestId('dates.saved')).toContainText('Personen erhalten eine Mitteilung.');
    const fresh = 'Neuer Termin: Elternabend, 12.03.2027';
    expect(await noticeTexts(mother)).toEqual([fresh]);
    await server.quiesce();
    expect(await notices(mail, SANDRA_EMAIL)).toHaveLength(0);

    // A typing error: the box is taken away, and nobody hears of it.
    const card = dateCard(page, 'Elternabend');
    await card.getByTestId('date.edit').click();
    await expect(form('moved')).toHaveCount(0);
    await form('from').fill('11.03.2027');
    await expect(form('moved')).toBeChecked();
    await expect(form('movedHelp')).toContainText('«verschoben vom 12.03.»');
    await shot('UJ-17.S156', 'DateForm');
    await form('moved').uncheck();
    await expect(form('movedHelp')).toContainText('Niemand erhält eine Mitteilung.');
    await form('save').click();
    await expect(page.getByTestId('dates.saved')).toHaveText('«Elternabend» gespeichert.');
    await expect(card.getByTestId('date.days')).toHaveText('Do, 11.03.2027');
    await expect(card.getByTestId('date.moved')).toHaveCount(0);
    expect(await noticeTexts(mother)).toEqual([fresh]);

    // It moves, and says from which day, also to the family.
    await card.getByTestId('date.edit').click();
    await form('from').fill('18.03.2027');
    await form('save').click();
    await expect(card.getByTestId('date.moved')).toHaveText('verschoben vom 11.03.');
    expect(await noticeTexts(mother)).toEqual(['Elternabend: neu 18.03.2027 (bisher 11.03.2027)', fresh]);
    await openDates(mother);
    await expect(dateCard(mother, 'Elternabend').getByTestId('date.moved')).toHaveText('verschoben vom 11.03.');
    await shot('UJ-17.S156', 'Dates', mother);
  });
});
