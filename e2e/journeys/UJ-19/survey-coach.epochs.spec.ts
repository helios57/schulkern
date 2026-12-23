import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { SurveyKind } from '../../../frontend/src/gen/schulkern/epochs/v1/surveys';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { noticeTexts } from '../../fixtures/decide';
import { bytesOf, csvRows, downloadOf } from '../../fixtures/exports';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { seed } from '../../fixtures/seed';
import {
  CLOSED_DAY,
  SURVEY_DAY,
  coachIds,
  epoch2,
  everybodyAnswers,
  openSurvey,
  showLanguage,
  studentId,
} from '../../fixtures/surveys';

// UJ-19.S17, S18, E43 (slice 2H.2, feature epochs, boards SurveyAdmin, SurveyAnswer, SurveyResults; REQ-CUST-ACAD-033, -068): the anonymous
// survey about the coaches with the statements of the school. The accounts it reaches (69) and every refusal are proved in Go
// (backend/internal/domain/epochs/surveys).

const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;
const SECOND = 'Mein Coach nimmt sich Zeit für mich.';

const statement = (page: Page, n: number) => page.getByTestId('survey.statement').nth(n - 1);
const agree = (page: Page, n: number, rating: number) =>
  statement(page, n).getByRole('button', { name: `${rating} von 5`, exact: true });

test.describe('UJ-19 the survey on the coaching', () => {
  test('Karin rewords the second statement in four languages and opens the survey; Nora rates her coach once @UJ-19.S17 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(SURVEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);

    await page.goto('/surveys');
    const card = page.getByTestId('survey.settings');
    await expect(card.getByTestId('survey.settings.shown.statement')).toHaveCount(5);
    await card.getByTestId('survey.settings.edit').click();
    const texts = card.getByTestId('survey.settings.statement');
    for (const [language, text] of [
      ['Deutsch', SECOND],
      ['Französisch', 'Mon coach prend du temps pour moi.'],
      ['Italienisch', 'Il mio coach si prende tempo per me.'],
      ['Englisch', 'My coach takes time for me.'],
    ] as const) {
      await showLanguage(card, language);
      await texts.nth(1).fill(text);
    }
    // Eight statements are the most; the form offers no ninth, and an empty one is refused next to it.
    const add = card.getByTestId('survey.settings.statement.add');
    for (let n = 6; n <= 8; n++) await add.click();
    await expect(add).toHaveCount(0);
    await expect(card.getByTestId('survey.settings.statement.most')).toHaveText('Höchstens 8 Aussagen.');
    await card.getByTestId('survey.settings.save').click();
    await expect(card).toContainText(
      'Bitte in mindestens einer Sprache einen Text eingeben oder die Aussage entfernen.',
    );
    await shot('UJ-19.S17', 'SurveyAdmin');
    for (let n = 8; n >= 6; n--) await card.getByRole('button', { name: `Aussage ${n} entfernen` }).click();
    await card.getByTestId('survey.settings.save').click();
    await expect(card.getByTestId('survey.settings.shown.statement').nth(1)).toHaveText(SECOND);

    const form = page.getByTestId('survey.new');
    await form.getByRole('button', { name: 'Umfrage zum Coaching' }).click();
    await form.getByTestId('survey.new.save').click();
    const item = page.getByTestId('survey.item');
    await expect(item.getByTestId('survey.item.name')).toHaveText('Umfrage zum Coaching · Epoche 2');
    await expect(item.getByTestId('survey.item.count')).toHaveText('0 von 55 haben geantwortet');

    await nora.goto('/');
    await nora.getByTestId('survey.todo').getByTestId('survey.mine.answer').click();
    await expect(nora.getByTestId('survey.title')).toHaveText('Umfrage zum Coaching');
    await expect(nora.getByTestId('survey.anonymous')).toContainText('Deine Antworten sind anonym');
    await expect(nora.getByTestId('survey.promise').nth(2)).toHaveText(
      'Nach dem letzten Tag lesen dein Coach und die Schulleitung die Bewertungen und Kommentare, ohne Namen, und wie viele geantwortet haben.',
    );
    await expect(nora.getByTestId('survey.coach')).toHaveText('Dein Coach: Lukas Meier');
    await expect(nora.getByTestId('survey.scale')).toHaveText('1 = stimmt gar nicht · 5 = stimmt genau');
    await expect(nora.getByTestId('survey.statement.text')).toHaveCount(5);
    await expect(statement(nora, 2)).toContainText(SECOND);
    for (const [n, rating] of [4, 5, 5, 4].entries()) await agree(nora, n + 1, rating).click();
    await nora.getByTestId('survey.coach.comment').fill('Gute Gespräche.');
    await expect(nora.getByTestId('survey.count')).toHaveText('4 von 5 bewertet');
    await nora.getByTestId('survey.send').click();
    await expect(statement(nora, 5).getByTestId('survey.statement.missing')).toHaveText('Bitte bewerten.');
    await expect(nora.getByTestId('survey.statement.missing')).toHaveCount(1);
    await shot('UJ-19.S17', 'SurveyAnswer', nora);
    await agree(nora, 5, 5).click();
    await expect(nora.getByTestId('survey.coach.comment')).toHaveValue('Gute Gespräche.');
    await nora.getByTestId('survey.send').click();
    await expect(nora.getByTestId('survey.sent')).toContainText(
      'Abgeschickt: Deine Antworten sind gespeichert. Danke!',
    );
    await expect(item.getByTestId('survey.item.count')).toHaveText('1 von 55 haben geantwortet');
    expect(await noticeTexts(nora)).toContain(
      'Umfrage zum Coaching: Die anonyme Umfrage zur Epoche 2 ist bis 18.12.2026 offen.',
    );
  });

  test('after closing Lukas reads 8 von 10 and Petra Lang 4 von 11 with the average and the distribution per statement, Karin both, Simon Hunziker none @UJ-19.S18', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(SURVEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const surveyId = await openSurvey(page, server, await epoch2(page, server), SurveyKind.SURVEY_KIND_COACH);
    const { lukas: lukasId, petra: petraId } = await coachIds(page, server);
    const about = (coachUserId: string, first: number, name: string, extra = {}) => ({
      name,
      answer: { coachUserId, statementRatings: [first, 5, 4, 4, 5], ...extra },
    });
    await everybodyAnswers(server, mail, surveyId, [
      ...['Jonas Flury', 'Elin Bucher', 'Finn Gerber', 'Lara Wenger', 'Mia Roth', 'Tim Aebi'].map((name, i) =>
        about(lukasId, i < 4 ? 5 : 4, name),
      ),
      about(lukasId, 5, 'Mirjam Keller', { studentId: await studentId(page, server, 'Leo Keller') }),
      about(lukasId, 4, 'Sandra Wyss', {
        studentId: await studentId(page, server, 'Mael Wyss'),
        comment: 'Gute Gespräche.',
      }),
      ...['Noah Stucki', 'Yara Sommer', 'Ronja Zürcher', 'Selina Liechti'].map((name, i) =>
        about(petraId, i === 0 ? 5 : 4, name),
      ),
    ]);
    await server.clock.set(CLOSED_DAY);
    await server.quiesce();

    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const notice = 'Umfrage zum Coaching: Ergebnisse liegen vor';
    expect(await noticeTexts(lukas)).toContain(notice);
    await lukas.goto(`/surveys/results/${surveyId}`);
    await expect(lukas.getByTestId('survey.results.coach.name')).toHaveText(['Lukas Meier']);
    await expect(lukas.getByTestId('survey.results.coach.count')).toHaveText('8 von 10 haben geantwortet');
    await expect(lukas.getByTestId('survey.results.statement')).toHaveCount(5);
    await expect(lukas.getByTestId('survey.score').first()).toHaveText('8 Antworten · Durchschnitt 4,63');
    await lukas.getByTestId('survey.comments.show').click();
    await expect(lukas.getByTestId('survey.results.comment')).toHaveText(['Gute Gespräche.']);
    await shot('UJ-19.S18', 'SurveyResults', lukas);

    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto(`/surveys/results/${surveyId}`);
    await expect(petra.getByTestId('survey.results.coach.name')).toHaveText(['Petra Lang']);
    await expect(petra.getByTestId('survey.results.coach.count')).toHaveText('4 von 11 haben geantwortet');
    const first = petra.getByTestId('survey.results.statement').first();
    await expect(first.getByTestId('survey.results.statement.text')).toHaveText('Mein Coach hört mir zu.');
    await expect(first.getByTestId('survey.score')).toHaveText('4 Antworten · Durchschnitt 4,25');
    await expect(first.getByTestId('survey.star')).toHaveText(['5★ 1', '4★ 3', '3★ 0', '2★ 0', '1★ 0']);

    await page.goto(`/surveys/results/${surveyId}`);
    await expect(page.getByTestId('survey.results.answered')).toHaveText('12 von 55 haben geantwortet');
    const card = (name: string) =>
      page
        .getByTestId('survey.results.coach')
        .filter({ has: page.getByTestId('survey.results.coach.name').getByText(name) });
    await expect(card('Petra Lang').getByTestId('survey.results.coach.count')).toHaveText('4 von 11 haben geantwortet');
    await expect(card('Lukas Meier').getByTestId('survey.results.coach.count')).toHaveText(
      '8 von 10 haben geantwortet',
    );
    const rows = csvRows(await bytesOf(await downloadOf(page, () => page.getByTestId('survey.results.csv').click())));
    expect(rows.find((r) => r[0] === 'statement' && r[1] === 'Petra Lang')?.slice(2, 6)).toEqual([
      'Mein Coach hört mir zu.',
      '',
      '4',
      '4.25',
    ]);
    // The school admin is told nothing: her list has loaded and is empty.
    await page.goto('/notifications');
    await expect(page.getByTestId('notifications.empty')).toBeVisible();
  });

  test('Mael gets another coach while Sandra fills in the form: it names his coach and asks before her ratings go to the new one @UJ-19.E43', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(SURVEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const surveyId = await openSurvey(page, server, await epoch2(page, server), SurveyKind.SURVEY_KIND_COACH);
    const [coaches, mael] = [await coachIds(page, server), await studentId(page, server, 'Mael Wyss')];
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, seed.roster.guardians.find((g) => g.name === 'Sandra Wyss')!.email);
    await sandra.goto(`/surveys/answer/${surveyId}/${mael}`);
    await expect(sandra.getByTestId('survey.coach')).toHaveText('Coach von Mael: Lukas Meier');
    await expect(sandra.getByTestId('survey.promise').nth(2)).toHaveText(
      'Nach dem letzten Tag lesen der Coach von Mael und die Schulleitung die Bewertungen und Kommentare, ohne Namen, und wie viele geantwortet haben.',
    );
    for (let n = 1; n <= 5; n++) await agree(sandra, n, 2).click();
    await sandra.getByTestId('survey.coach.comment').fill('Selten Zeit');

    const people = MasterDataServiceDefinition;
    await withRpc(page, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(people, people.methods.moveCoachees, {
          idempotencyKey: crypto.randomUUID(),
          studentIds: [mael],
          coachUserId: coaches.petra,
          message: '',
          undoable: false,
        }),
      ),
    );
    await sandra.getByTestId('survey.send').click();
    await expect(sandra.getByTestId('survey.moved')).toContainText(
      'Der Coach ist jetzt Petra Lang. Deine Bewertungen und dein Kommentar waren für Lukas Meier. Sollen sie auch für Petra Lang gelten?',
    );
    await expect(sandra.getByTestId('survey.failed')).toHaveText('Nicht gesendet: Der Coach hat gewechselt.');
    await expect(sandra.getByTestId('survey.coach')).toHaveText('Coach von Mael: Petra Lang');
    await expect(sandra.getByTestId('survey.send')).toHaveCount(0);
    await expect(sandra.getByTestId('survey.moved.keep')).toHaveText('Ja, auch für Petra Lang');
    await shot('UJ-19.E43', 'SurveyAnswer', sandra);
    await sandra.getByTestId('survey.moved.clear').click();
    await expect(sandra.getByTestId('survey.count')).toHaveText('0 von 5 bewertet');
    await expect(sandra.getByTestId('survey.coach.comment')).toHaveValue('');
    for (let n = 1; n <= 5; n++) await agree(sandra, n, 5).click();
    await sandra.getByTestId('survey.send').click();
    await expect(sandra.getByTestId('survey.sent')).toBeVisible();

    // The answer counts for Petra Lang alone.
    await server.clock.set(CLOSED_DAY);
    await server.quiesce();
    await page.goto(`/surveys/results/${surveyId}`);
    const count = (name: string) =>
      page
        .getByTestId('survey.results.coach')
        .filter({ has: page.getByTestId('survey.results.coach.name').getByText(name) })
        .getByTestId('survey.results.coach.count');
    await expect(count('Petra Lang')).toHaveText('1 von 12 haben geantwortet');
    await expect(count('Lukas Meier')).toHaveText('0 von 9 haben geantwortet');
  });
});
