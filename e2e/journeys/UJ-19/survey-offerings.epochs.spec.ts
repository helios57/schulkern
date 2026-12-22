import type { Page, WebSocketRoute } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { guardian } from '../../fixtures/behalf';
import { noticeTexts } from '../../fixtures/decide';
import { csvRows, bytesOf, downloadOf, pdfLines } from '../../fixtures/exports';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import {
  CLOSED_DAY,
  REMINDER_DAY,
  answerAs,
  everybodyAnswers,
  openSurvey,
  showLanguage,
  surveyWorld,
} from '../../fixtures/surveys';

// UJ-19.S14, S15, S16 and S40, S41, E31, E40, E42 (slices 2H.1 and 2H.3, feature epochs, boards SurveyAdmin, SurveyAnswer, SurveyResults, MyWeek;
// REQ-CUST-ACAD-032, -068): the anonymous survey on the offerings of Epoch 2. The rest of its counts and every refusal are proved in Go
// (backend/internal/domain/epochs/surveys).

const RUTH = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
const MIRIAM = seed.roster.staff.find((s) => s.name === 'Miriam Hofer')!;
const SANDRA = guardian('Sandra Wyss');
const OPEN_NOTICE = 'Befragung Angebote: Die anonyme Befragung zur Epoche 2 ist bis 18.12.2026 offen.';

/** The card of an offering in the form, by its title. */
const offering = (page: Page, title: string) =>
  page
    .getByTestId('survey.offering')
    .filter({ has: page.getByTestId('survey.offering.title').getByText(title, { exact: true }) });

const rate = (page: Page, title: string, n: number) =>
  offering(page, title).getByRole('button', { name: `${n} von 5`, exact: true });

test.describe('UJ-19 the survey on the offerings', () => {
  test('Karin opens the survey of the closing week: 52 are asked, Nora and Sandra find it on their start page and in the notices, the reminder reaches only who has not answered @UJ-19.S14 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page, { tim: await newPage(), mail });
    const [nora, sandra, daniela] = [await newPage(), await newPage(), await newPage()];
    await noraAccepts(page, nora, server, mail);
    await signInByLink(sandra, server, mail, SANDRA.email);
    await signInByLink(daniela, server, mail, guardian('Daniela Aeschlimann').email);
    await nora.goto('/');
    await expect(nora.getByTestId('week.title')).toHaveText('Meine Woche');
    await expect(nora.getByTestId('survey.todo')).toHaveCount(0);
    await daniela.goto('/');
    await expect(daniela.getByTestId('week.children').or(daniela.getByTestId('week.title')).first()).toBeVisible();

    await page.goto('/modules/catalog');
    await page.getByTestId('catalog.surveys').click();
    await expect(page.getByTestId('survey.admin.none')).toHaveText('Noch keine Befragung.');
    await expect(page.getByTestId('survey.new.epoch').locator('option:checked')).toHaveText(
      'Epoche 2 · 26.10.2026–18.12.2026',
    );
    await expect(page.getByTestId('survey.new.opens')).toHaveValue('14.12.2026');
    await expect(page.getByTestId('survey.new.closes')).toHaveValue('18.12.2026');
    const before = await mail.recipients();
    await page.getByTestId('survey.new.save').click();
    await expect(page.getByTestId('survey.new.saved')).toHaveText(
      'Geöffnet: Wer antworten kann, hat eine Mitteilung erhalten.',
    );
    const item = page.getByTestId('survey.item');
    await expect(item.getByTestId('survey.item.name')).toHaveText('Befragung Angebote · Epoche 2');
    await expect(item.getByTestId('survey.item.state')).toHaveText('Offen');
    await expect(item.getByTestId('survey.item.count')).toHaveText('0 von 52 haben geantwortet');
    await expect(page.getByTestId('survey.new.exists')).toBeVisible();
    // Who has not answered, by name and class: only here and only while the survey is open.
    const names = item.getByTestId('survey.missing.name');
    await expect(item.getByTestId('survey.item.missing')).toHaveText('Wer fehlt noch? (52)');
    await item.getByTestId('survey.item.missing').click();
    await expect(names).toHaveCount(52);
    await expect(names.filter({ hasText: 'Mael Wyss 3./4. Klasse' })).toHaveCount(1);
    await expect(names.filter({ hasText: 'Keller OS' })).toHaveCount(1);
    await shot('UJ-19.S14', 'SurveyAdmin');

    // The to-do comes live, for Nora herself and for Sandra's child; a guardian whose child is not asked sees none.
    const todo = nora.getByTestId('survey.todo');
    await expect(todo.getByTestId('survey.mine.title')).toHaveText('Befragung Angebote');
    await expect(todo.getByTestId('survey.mine.meta')).toHaveText('Epoche 2 · offen bis 18.12.2026');
    await shot('UJ-19.S14', 'MyWeek', nora);
    await sandra.goto('/');
    await expect(sandra.getByTestId('survey.todo').getByTestId('survey.mine.title')).toHaveText(
      'Befragung Angebote für Mael',
    );
    await daniela.goto('/surveys');
    await expect(daniela.getByTestId('survey.mine.none')).toHaveText('Zurzeit ist keine Befragung offen.');
    expect(await noticeTexts(nora)).toContain(OPEN_NOTICE);
    // One neutral email per account that is active, none to staff.
    await server.quiesce();
    const told = (await mail.recipients()).slice(0);
    for (const address of before) told.splice(told.indexOf(address), 1);
    expect(told).toContain(mail.address(SANDRA.email));
    expect(told).toHaveLength(new Set(told).size);
    for (const staff of [RUTH.email, MIRIAM.email]) expect(told).not.toContain(mail.address(staff));

    // Nora answers: her name leaves the list live. On 16.12. the reminder goes to Sandra and not to her.
    const surveyId = (await nora.goto('/surveys'), await nora.getByTestId('survey.mine.answer').getAttribute('href'))!
      .split('/')
      .at(-2)!;
    await answerAs(nora, server, {
      surveyId,
      offerings: [{ offeringId: w.offerings['holz']!, rating: 5, comment: '' }],
    });
    await expect(item.getByTestId('survey.item.count')).toHaveText('1 von 52 haben geantwortet');
    await expect(names).toHaveCount(51);
    await expect(names.filter({ hasText: 'Keller OS' })).toHaveCount(0);
    await server.clock.set(REMINDER_DAY);
    await server.quiesce();
    await page.reload();
    await item.getByTestId('survey.item.remind').click();
    await expect(item.getByTestId('survey.item.saved')).toHaveText('Erinnert am 16.12.2026');
    await expect(item.getByTestId('survey.item.remind')).toBeDisabled();
    const reminder = 'ist noch bis 18.12.2026 offen. Deine Antwort fehlt noch.';
    expect((await noticeTexts(sandra)).filter((t) => t.includes(reminder))).toHaveLength(1);
    expect((await noticeTexts(nora)).filter((t) => t.includes(reminder))).toHaveLength(0);
  });

  test('Nora rates three of her 13 offerings, writes two comments and sends: the form says what anonymous means, Karin sees 1 von 52 and who is missing, never an answer @UJ-19.S15 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await openSurvey(page, server, w.epoch);
    await page.goto('/surveys');
    const count = page.getByTestId('survey.item.count');
    await expect(count).toHaveText('0 von 52 haben geantwortet');

    await nora.goto('/');
    await nora.getByTestId('survey.todo').getByTestId('survey.mine.answer').click();
    await expect(nora.getByTestId('survey.title')).toHaveText('Befragung Angebote');
    await expect(nora.getByTestId('survey.anonymous')).toContainText(
      'Deine Antworten sind anonym und können nach dem Senden nicht geändert werden.',
    );
    await expect(nora.getByTestId('survey.promise')).toHaveText([
      'Anonym heisst: Die Schule speichert nicht, wer was geschrieben hat. Antwortet nur eine Person, erkennt man, von wem es ist. Antworten wenige, kann es jemand erraten.',
      'Ein Kommentar kann dich durch seinen Inhalt verraten.',
      'Nach dem letzten Tag lesen die Lehrpersonen eines Angebots seine Bewertungen und Kommentare, ohne Namen. Die Schulleitung liest alle, auch die Kommentare zur Umgebung.',
      'Bis zum letzten Tag sieht die Schulleitung, wer geantwortet hat und wer noch nicht.',
    ]);
    await expect(nora.getByTestId('survey.question')).toHaveText('Wie hat dir dieses Angebot gefallen?');
    await expect(nora.getByTestId('survey.scale')).toHaveText('1 = gar nicht · 5 = sehr gut');
    await expect(nora.getByTestId('survey.offering')).toHaveCount(13);
    await expect(nora.getByTestId('survey.offering.title').getByText('Lernzeit')).toHaveCount(0);
    // Nobody else is in Theater: the form says so. Holzwerkstatt II has eleven and no such line.
    await expect(offering(nora, 'Theater').getByTestId('survey.offering.small')).toHaveText(
      'Nur du kannst dieses Angebot bewerten: Eine Antwort ist sicher erkennbar.',
    );
    await expect(offering(nora, 'Holzwerkstatt II').getByTestId('survey.offering.small')).toHaveCount(0);
    await expect(nora.getByTestId('survey.count')).toHaveText('0 von 13 bewertet');

    // Sending nothing is refused at the button.
    await nora.getByTestId('survey.send').click();
    await expect(nora.getByTestId('survey.failed')).toHaveText(
      'Nicht gesendet: Bitte mindestens ein Angebot bewerten oder etwas schreiben.',
    );
    await rate(nora, 'Holzwerkstatt II', 5).click();
    await offering(nora, 'Holzwerkstatt II')
      .getByTestId('survey.comment')
      .fill('Mehr Zeit an der Drechselbank wäre gut.');
    await rate(nora, 'Theater', 4).click();
    await rate(nora, 'Geografie: Alpen · G1', 3).click();
    // A fourth rating is taken back; a comment without a rating is refused next to its field.
    await rate(nora, 'Chor', 2).click();
    await offering(nora, 'Chor').getByTestId('survey.comment').fill('Zu laut');
    await rate(nora, 'Chor', 2).click();
    await expect(nora.getByTestId('survey.count')).toHaveText('3 von 13 bewertet');
    await nora.getByTestId('survey.send').click();
    await expect(offering(nora, 'Chor')).toContainText('Zum Kommentar gehört eine Bewertung.');
    await offering(nora, 'Chor').getByTestId('survey.comment').fill('');
    await nora.getByTestId('survey.surroundings.text').fill('Die Zimmer sind im Winter zu kalt.');
    await shot('UJ-19.S15', 'SurveyAnswer', nora);
    await nora.getByTestId('survey.send').click();
    await expect(nora.getByTestId('survey.sent')).toContainText(
      'Abgeschickt: Deine Antworten sind gespeichert. Danke!',
    );
    await expect(count).toHaveText('1 von 52 haben geantwortet');
    await page.getByTestId('survey.item.missing').click();
    await expect(page.getByTestId('survey.missing.name')).toHaveCount(51);
    await expect(page.getByTestId('survey.missing.name').filter({ hasText: 'Keller OS' })).toHaveCount(0);
    await expect(page.locator('main')).not.toContainText('Drechselbank');

    // Her entry reads *Abgeschickt*, the form cannot be opened again, and the to-do is gone.
    await nora.getByTestId('survey.back').click();
    await expect(nora.getByTestId('survey.mine.sent')).toHaveText('Abgeschickt');
    await expect(nora.getByTestId('survey.mine.answer')).toHaveCount(0);
    await shot('UJ-19.S15', 'SurveyAnswer', nora);
    await nora.goto('/');
    await expect(nora.getByTestId('week.title')).toHaveText('Meine Woche');
    await expect(nora.getByTestId('survey.todo')).toHaveCount(0);
  });

  test('after closing Lukas and Ruth read their own offerings, Miriam 0 Antworten, Karin all of them with the comment on the surroundings, CSV and PDF @UJ-19.S16 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const surveyId = await openSurvey(page, server, w.epoch);
    const lukas = await newPage();
    await useSession(lukas, 'lukas');

    // Before the last day is over the list says when the results come, and the page of the survey shows nothing else.
    await lukas.goto('/modules?view=mine');
    await lukas.getByTestId('modules.surveys').click();
    await expect(lukas.getByTestId('survey.results.early')).toHaveText('Die Ergebnisse liegen nach Abschluss vor.');
    await lukas.goto(`/surveys/results/${surveyId}`);
    await expect(lukas.getByTestId('survey.results.early')).toHaveText('Die Ergebnisse liegen nach Abschluss vor.');
    await expect(lukas.getByTestId('survey.score')).toHaveCount(0);

    // Ten answers about Holzwerkstatt II (6 × 5, 3 × 4, 1 × 3), two about Töpfern (5 and 3), nobody about Chor.
    const holz = w.offerings['holz']!;
    await answerAs(nora, server, {
      surveyId,
      offerings: [{ offeringId: holz, rating: 5, comment: 'Mehr Zeit an der Drechselbank wäre gut.' }],
      surroundings: 'Die Zimmer sind im Winter zu kalt.',
    });
    const about = (name: string, offeringId: string, rating: number, comment = '') => ({
      name,
      answer: { offerings: [{ offeringId, rating, comment }] },
    });
    const toepfern = w.offerings['toepfern']!;
    await everybodyAnswers(server, mail, surveyId, [
      ...[5, 5, 5, 5, 5, 4, 4, 4, 3].map((rating, i) => about(w.holz[i]!, holz, rating)),
      about(w.toepfern[0]!, toepfern, 5, 'Die Glasur war toll.'),
      about(w.toepfern[1]!, toepfern, 3),
    ]);

    // Lukas' open page shows the results as soon as the survey closes.
    await server.clock.set(CLOSED_DAY);
    await server.quiesce();
    await expect(lukas.getByTestId('survey.results.offering.title')).toHaveText(['Holzwerkstatt II']);
    await expect(lukas.getByTestId('survey.score')).toHaveText('10 Antworten · Durchschnitt 4,5');
    await expect(lukas.getByTestId('survey.star')).toHaveText(['5★ 6', '4★ 3', '3★ 1', '2★ 0', '1★ 0']);
    await lukas.getByTestId('survey.comments.show').click();
    await expect(lukas.getByTestId('survey.results.comment')).toHaveText(['Mehr Zeit an der Drechselbank wäre gut.']);
    await expect(lukas.getByTestId('survey.results.surroundings')).toHaveCount(0);
    await expect(lukas.getByTestId('survey.results.csv')).toHaveCount(0);
    await shot('UJ-19.S16', 'SurveyResults', lukas);
    expect(await noticeTexts(lukas)).toContain('Befragung Angebote: Ergebnisse liegen vor');

    const ruth = await newPage();
    await signIn(ruth, server, mail, RUTH.email);
    await ruth.goto(`/surveys/results/${surveyId}`);
    await expect(ruth.getByTestId('survey.results.offering.title')).toHaveText(['Töpfern']);
    await expect(ruth.getByTestId('survey.score')).toHaveText('2 Antworten · Durchschnitt 4,0');
    await ruth.getByTestId('survey.comments.show').click();
    await expect(ruth.getByTestId('survey.results.comment')).toHaveText(['Die Glasur war toll.']);
    const miriam = await newPage();
    await signIn(miriam, server, mail, MIRIAM.email);
    await miriam.goto(`/surveys/results/${surveyId}`);
    await expect(miriam.getByTestId('survey.results.nobody')).toContainText('0 Antworten');

    // Karin: 13 offerings of Nora, Töpfern, the one comment on the surroundings, and the files.
    await page.goto('/surveys');
    await expect(page.getByTestId('survey.item.state')).toHaveText('Abgeschlossen');
    await page.getByTestId('survey.item.results').click();
    await expect(page.getByTestId('survey.results.answered')).toHaveText('12 von 52 haben geantwortet');
    await expect(page.getByTestId('survey.results.offering')).toHaveCount(14);
    await expect(
      page
        .getByTestId('survey.results.offering')
        .filter({ has: page.getByTestId('survey.results.offering.title').getByText('Chor', { exact: true }) })
        .getByTestId('survey.score'),
    ).toHaveText('0 Antworten');
    const surroundings = page.getByTestId('survey.results.surroundings');
    await surroundings.getByTestId('survey.comments.show').click();
    await expect(surroundings.getByTestId('survey.results.comment')).toHaveText(['Die Zimmer sind im Winter zu kalt.']);
    await shot('UJ-19.S16', 'SurveyResults');
    const csv = await downloadOf(page, () => page.getByTestId('survey.results.csv').click());
    expect(csv.suggestedFilename()).toBe('befragung-angebote-epoche-2.csv');
    const rows = csvRows(await bytesOf(csv));
    expect(rows.find((r) => r[0] === 'offering' && r[1] === 'Holzwerkstatt II')?.slice(3, 10)).toEqual([
      '10',
      '4.50',
      '0',
      '0',
      '1',
      '3',
      '6',
    ]);
    const pdf = await downloadOf(page, () => page.getByTestId('survey.results.pdf').click());
    const lines = pdfLines(await bytesOf(pdf));
    expect(lines).toContain('10 Antworten · Durchschnitt 4,5');
    for (const text of [JSON.stringify(rows), lines.join('\n')])
      for (const name of ['Nora', w.holz[0]!, w.toepfern[0]!]) expect(text).not.toContain(name);
  });

  test('Karin changes the question in two languages and the reminder; the open survey keeps its question, the next one asks the new one @UJ-19.S40 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await page.goto('/surveys');
    const card = page.getByTestId('survey.settings');
    await expect(card.getByTestId('survey.settings.shown.offering')).toHaveText('Wie hat dir dieses Angebot gefallen?');
    await expect(card.getByTestId('survey.settings.shown.audience')).toHaveText(
      'Schülerinnen und Schüler mit Login selbst · Eltern für Kinder ohne Login',
    );
    await card.getByTestId('survey.settings.edit').click();
    await card.getByTestId('survey.settings.offering').fill('Was hast du hier gelernt?');
    await showLanguage(card, 'Französisch');
    await card.getByTestId('survey.settings.offering').fill('');
    await expect(card.getByTestId('survey.settings.missing')).toHaveText('Es fehlen Texte in: Französisch');
    await card.getByTestId('survey.settings.offering').fill("Qu'as-tu appris ici ?");
    await expect(card.getByTestId('survey.settings.missing')).toHaveCount(0);
    await card.getByTestId('survey.settings.reminder').selectOption({ label: '2 Tage vor dem letzten Tag' });
    await card.getByTestId('survey.settings.showMissing').uncheck();
    await shot('UJ-19.S40', 'SurveyAdmin');
    await card.getByTestId('survey.settings.save').click();
    await expect(card.getByTestId('survey.settings.saved')).toHaveText(
      'Gespeichert. Gilt für jede Befragung, die ab jetzt öffnet.',
    );
    await expect(card.getByTestId('survey.settings.shown.offering')).toHaveText('Was hast du hier gelernt?');

    // The survey that opens now asks the new question; a later change does not reach it.
    await openSurvey(page, server, w.epoch);
    await nora.goto('/surveys');
    await nora.getByTestId('survey.mine.answer').click();
    await expect(nora.getByTestId('survey.question')).toHaveText('Was hast du hier gelernt?');
    await expect(nora.getByTestId('survey.promise').last()).toHaveText(
      'Die Schulleitung sieht nur, wie viele geantwortet haben. Haben alle oder niemand geantwortet, weiss sie auch, wer.',
    );
    await expect(page.getByTestId('survey.item.count')).toHaveText('0 haben geantwortet');
    await expect(page.getByTestId('survey.item.countOnly')).toHaveText(
      'Gezählt sind die Antworten, ohne Namen. Von wie vielen, steht hier nach dem Ende.',
    );
    await expect(page.getByTestId('survey.item.missing')).toHaveCount(0);
    await card.getByTestId('survey.settings.edit').click();
    await card.getByTestId('survey.settings.restore').click();
    await card.getByTestId('survey.settings.save').click();
    await expect(card.getByTestId('survey.settings.shown.offering')).toHaveText('Wie hat dir dieses Angebot gefallen?');
    await nora.reload();
    await expect(nora.getByTestId('survey.question')).toHaveText('Was hast du hier gelernt?');
    // Two days before the last one the reminder goes out by itself.
    await server.clock.set(REMINDER_DAY);
    await server.quiesce();
    await expect(page.getByTestId('survey.item.reminded')).toHaveText('Erinnert am 16.12.2026');
  });

  test('Karin plans the survey, moves its days and it opens by itself; once open only the last day moves, and who has not answered is told @UJ-19.S41', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await surveyWorld(server, page);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await page.goto('/surveys');
    // A survey for Epoch 3, planned and withdrawn: nobody hears of it.
    const epoch3 = page.getByTestId('survey.new.epoch').locator('option', { hasText: 'Epoche 3' });
    await page.getByTestId('survey.new.epoch').selectOption((await epoch3.getAttribute('value'))!);
    await page.getByTestId('survey.new.save').click();
    await expect(page.getByTestId('survey.item.name')).toHaveText('Befragung Angebote · Epoche 3');
    await page.getByTestId('survey.item.withdraw').click();
    await expect(page.getByTestId('survey.new.saved')).toHaveText('Zurückgezogen. Niemand war informiert worden.');
    await expect(page.getByTestId('survey.item')).toHaveCount(0);

    const epoch2 = page.getByTestId('survey.new.epoch').locator('option', { hasText: 'Epoche 2' });
    await page.getByTestId('survey.new.epoch').selectOption((await epoch2.getAttribute('value'))!);
    // The epoch brings its own proposal into the field.
    await expect(page.getByTestId('survey.new.opens')).toHaveValue('14.12.2026');
    await page.getByTestId('survey.new.opens').fill('15.12.2026');
    await expect(page.getByTestId('survey.new.save')).toHaveText('Befragung planen');
    await page.getByTestId('survey.new.save').click();
    await expect(page.getByTestId('survey.new.saved')).toHaveText('Geplant: Die Befragung öffnet am 15.12.2026.');
    const item = page.getByTestId('survey.item');
    await expect(item.getByTestId('survey.item.state')).toHaveText('Geplant');
    await expect(item.getByTestId('survey.item.count')).toHaveText('52 würden heute gefragt');
    await nora.goto('/surveys');
    await expect(nora.getByTestId('survey.mine.none')).toBeVisible();

    await item.getByTestId('survey.item.change').click();
    await item.getByTestId('survey.days.opens').fill('16.12.2026');
    await shot('UJ-19.S41', 'SurveyAdmin');
    await item.getByTestId('survey.days.save').click();
    await expect(item.getByTestId('survey.item.saved')).toHaveText('Gespeichert: 16.12.2026–18.12.2026');
    await server.clock.set(REMINDER_DAY);
    await server.quiesce();
    await expect(item.getByTestId('survey.item.state')).toHaveText('Offen');
    await expect(nora.getByTestId('survey.mine.title')).toHaveText('Befragung Angebote');

    await item.getByTestId('survey.item.change').click();
    await expect(item.getByTestId('survey.days.opens')).not.toBeEditable();
    await expect(item.getByTestId('survey.item.withdraw')).toHaveCount(0);
    await item.getByTestId('survey.days.closes').fill('22.12.2026');
    await item.getByTestId('survey.days.save').click();
    await expect(item.getByTestId('survey.item.days')).toHaveText('2026/27 · 16.12.2026–22.12.2026');
    await expect(nora.getByTestId('survey.mine.meta')).toHaveText('Epoche 2 · offen bis 22.12.2026');
    expect(await noticeTexts(nora)).toContain(
      'Befragung Angebote: Die anonyme Befragung zur Epoche 2 ist neu bis 22.12.2026 offen.',
    );
  });

  test('two windows change the same settings and the same days: the second saves nothing, says so and keeps what is typed; wrong entries stand next to their field @UJ-19.E40', async ({
    page,
    newTab,
    server,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    await openSurvey(page, server, w.epoch);
    await page.goto('/surveys');
    const other = await newTab();
    await other.goto('/surveys');

    const card = page.getByTestId('survey.settings');
    await card.getByTestId('survey.settings.edit').click();
    await card.getByTestId('survey.settings.scaleHigh').fill('super');
    const theirs = other.getByTestId('survey.settings');
    await theirs.getByTestId('survey.settings.edit').click();
    await theirs.getByTestId('survey.settings.scaleHigh').fill('prima');
    await theirs.getByTestId('survey.settings.save').click();
    await expect(theirs.getByTestId('survey.settings.shown.scaleHigh')).toHaveText('prima');
    await card.getByTestId('survey.settings.save').click();
    const stale = 'Nicht gespeichert: Jemand anderes hat inzwischen gespeichert. Deine Eingaben stehen noch da.';
    await expect(card.getByTestId('survey.settings.failed')).toHaveText(stale);
    await expect(card.getByTestId('survey.settings.scaleHigh')).toHaveValue('super');
    await shot('UJ-19.E40', 'SurveyAdmin');
    await card.getByTestId('survey.settings.failed.reload').click();
    await expect(card.getByTestId('survey.settings.scaleHigh')).toHaveValue('prima');

    // Nobody would answer, and the question is empty in every language.
    await card.getByTestId('survey.settings.students').uncheck();
    await card.getByTestId('survey.settings.guardians').uncheck();
    for (const language of ['Deutsch', 'Französisch', 'Italienisch', 'Englisch']) {
      await showLanguage(card, language);
      await card.getByTestId('survey.settings.offering').fill('');
    }
    await card.getByTestId('survey.settings.save').click();
    await expect(card.getByTestId('survey.settings.audience.error')).toHaveText('Bitte mindestens eine Gruppe wählen.');
    await expect(card).toContainText('Bitte in mindestens einer Sprache eine Frage eingeben.');
    await card.getByTestId('survey.settings.cancel').click();
    await expect(card.getByTestId('survey.settings.shown.offering')).toHaveText('Wie hat dir dieses Angebot gefallen?');

    // The days: the live event of the other window's save leaves the typed day alone, and the save is refused.
    const [mine, their] = [page.getByTestId('survey.item'), other.getByTestId('survey.item')];
    await mine.getByTestId('survey.item.change').click();
    await mine.getByTestId('survey.days.closes').fill('20.12.2026');
    await their.getByTestId('survey.item.change').click();
    await their.getByTestId('survey.days.closes').fill('21.12.2026');
    await their.getByTestId('survey.days.save').click();
    await expect(mine.getByTestId('survey.item.days')).toContainText('14.12.2026–21.12.2026');
    await expect(mine.getByTestId('survey.days.closes')).toHaveValue('20.12.2026');
    await mine.getByTestId('survey.days.save').click();
    await expect(mine.getByTestId('survey.item.failed')).toHaveText(stale);
    await expect(mine.getByTestId('survey.days.closes')).toHaveValue('20.12.2026');
    await mine.getByTestId('survey.item.failed.reload').click();
    await expect(mine.getByTestId('survey.days.closes')).toHaveValue('21.12.2026');
    await mine.getByTestId('survey.days.closes').fill('01.12.2026');
    await mine.getByTestId('survey.days.save').click();
    await expect(mine).toContainText('Der letzte Tag liegt vor dem ersten oder vor heute.');
    await expect(their.getByTestId('survey.item.days')).toContainText('14.12.2026–21.12.2026');
  });

  test('while Sandra fills in the form for Mael, his answer comes from another device: her page says so and keeps what she typed, her send stores nothing; an answer of the server that Nora never gets counts once and is hers @UJ-19.E42', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    const surveyId = await openSurvey(page, server, w.epoch);
    const [sandra, tim] = [await newPage(), await newPage()];
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/surveys');
    await sandra.getByTestId('survey.mine.answer').click();
    await expect(sandra.getByTestId('survey.over')).toHaveText('für Mael · Epoche 2 · offen bis 18.12.2026');
    await rate(sandra, 'Geografie: Alpen · G1', 4).click();
    const comment = offering(sandra, 'Geografie: Alpen · G1').getByTestId('survey.comment');
    await comment.fill('Die Reise nach');

    // Another family's answer and a new last day move her page's data, never her form.
    await signInByLink(tim, server, mail, seed.roster.students.find((s) => s.name === 'Tim Aebi')!.email);
    const geo = { offeringId: w.offerings['geo1']!, rating: 2, comment: '' };
    await answerAs(tim, server, { surveyId, offerings: [geo] });
    const secondDevice = await newPage();
    await signInByLink(secondDevice, server, mail, SANDRA.email);
    await answerAs(secondDevice, server, { surveyId, studentId: w.ids.get('Mael Wyss')!, offerings: [geo] });
    const said =
      'Für diese Person wurde schon geantwortet, zum Beispiel vom anderen Elternteil oder auf einem anderen Gerät. Deine Eingaben hier zählen nicht.';
    await expect(sandra.getByTestId('survey.failed')).toHaveText(said);
    await expect(comment).toHaveValue('Die Reise nach');
    await expect(rate(sandra, 'Geografie: Alpen · G1', 4)).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-19.E42', 'SurveyAnswer', sandra);
    await sandra.getByTestId('survey.send').click();
    await expect(sandra.getByTestId('survey.failed')).toHaveText(said);
    await sandra.reload();
    await expect(sandra.getByTestId('survey.sent.text')).toHaveText('Für Mael wurde schon geantwortet.');
    await page.goto('/surveys');
    const count = page.getByTestId('survey.item.count');
    await expect(count).toHaveText('2 von 52 haben geantwortet');

    // Nora sends, the server stores it, and its answer never reaches her: her socket goes silent and breaks.
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    let silent = false;
    const sockets: WebSocketRoute[] = [];
    await nora.routeWebSocket(/\/rpc$/, (socket) => {
      const upstream = socket.connectToServer();
      sockets.push(socket);
      socket.onMessage((m) => upstream.send(m));
      upstream.onMessage((m) => {
        if (!silent) socket.send(m);
      });
    });
    await nora.goto('/surveys');
    await nora.getByTestId('survey.mine.answer').click();
    await rate(nora, 'Holzwerkstatt II', 5).click();
    silent = true;
    await nora.getByTestId('survey.send').click();
    await expect(count).toHaveText('3 von 52 haben geantwortet');
    await expect(nora.getByTestId('survey.sent')).toHaveCount(0);
    silent = false;
    await sockets.at(-1)!.close();
    await expect(nora.getByTestId('survey.sent.text')).toHaveText(
      'Abgeschickt: Deine Antworten sind gespeichert. Danke!',
    );
    await nora.reload();
    await expect(nora.getByTestId('survey.sent.text')).toHaveText('Deine Antworten sind gespeichert.');
    await expect(count).toHaveText('3 von 52 haben geantwortet');
  });

  test('a comment of 501 characters is refused next to its field, the rest stays, and 500 characters are sent @UJ-19.E31', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await surveyWorld(server, page);
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    await openSurvey(page, server, w.epoch);
    await nora.goto('/surveys');
    await nora.getByTestId('survey.mine.answer').click();
    const holz = offering(nora, 'Holzwerkstatt II');
    await rate(nora, 'Holzwerkstatt II', 5).click();
    await rate(nora, 'Theater', 4).click();
    await holz.getByTestId('survey.comment').fill('ä'.repeat(501));
    await expect(holz).toContainText('Höchstens 500 Zeichen.');
    await nora.getByTestId('survey.surroundings.text').fill('Kalt');
    await nora.getByTestId('survey.send').click();
    await expect(nora.getByTestId('survey.failed')).toHaveText('Nicht gesendet: Eine Angabe stimmt noch nicht.');
    await shot('UJ-19.E31', 'SurveyAnswer', nora);
    await expect(holz.getByTestId('survey.comment')).toHaveValue('ä'.repeat(501));
    await expect(rate(nora, 'Theater', 4)).toHaveAttribute('aria-pressed', 'true');
    await expect(nora.getByTestId('survey.surroundings.text')).toHaveValue('Kalt');
    await page.goto('/surveys');
    await expect(page.getByTestId('survey.item.count')).toHaveText('0 von 52 haben geantwortet');
    await holz.getByTestId('survey.comment').fill('ä'.repeat(500));
    await expect(holz).not.toContainText('Höchstens 500 Zeichen.');
    await nora.getByTestId('survey.send').click();
    await expect(nora.getByTestId('survey.sent')).toBeVisible();
    await expect(page.getByTestId('survey.item.count')).toHaveText('1 von 52 haben geantwortet');
  });
});
