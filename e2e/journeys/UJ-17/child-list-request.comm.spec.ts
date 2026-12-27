import { expect, test } from '../../fixtures';
import { addField, enter, onlyClass, openList, openLists, ownList, rowOf } from '../../fixtures/child-lists';
import { CLASS, SANDRA, at } from '../../fixtures/comm';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.S213: the questions of a list to the parents (slice 9B.22, core + comm; REQ-CUST-GOV-094; boards ChildListRequest, ListQuestions).
// Who may ask whom, both parents at once, two households, the last day and the hint: UJ-17.E213 to E215, Go tests.

const { mirjam } = seed.people;
const OVER = 'Die Frist ist abgelaufen. Bitte melden Sie sich bei der Schule.';

test('Lukas asks the parents of his list, moves the last day and reminds; Mirjam answers @UJ-17.S213 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'lukas');
  await ownList(page, 'Schulfest', async () => {
    await page.getByTestId('childlists.note').fill('Am Samstag feiern wir zusammen.');
    await addField(page, 'Anzahl Personen', 'Zahl', 'pro Familie');
    await addField(page, 'Spielt beim Theater mit', 'Ja oder Nein', 'pro Kind');
    await onlyClass(page, CLASS);
  });
  const reach = page.getByTestId('comm.request.reach');
  await expect(reach).toHaveText(/^Die Frage geht an \d+ Familien\.$/);
  const families = Number(/\d+/.exec((await reach.textContent())!)![0]);
  await page.getByTestId('comm.request.day').fill('13.01.2027');
  await page.getByTestId('comm.request.day').blur();
  await page.getByTestId('comm.request.send').click();
  await expect(page.getByTestId('comm.request.done')).toHaveText('Die Eltern sind gefragt.');
  const count = page.getByTestId('comm.request.count');
  await expect(count).toContainText(`0 von ${families} Familien`);
  await server.quiesce();

  // The email says that there is a message, and nothing of what it is about.
  const [asked] = await mail.to(mirjam.email);
  for (const word of ['Leo', 'Anzahl Personen', 'Theater']) expect(asked!.text).not.toContain(word);
  const parent = await newPage();
  await signInByLink(parent, server, mail, mirjam.email);
  await parent.goto('/post');
  await parent.getByTestId('comm.received.row').filter({ hasText: 'Schulfest' }).click();
  const questions = parent.getByTestId('comm.question');
  await expect(questions).toHaveCount(2);
  await expect(parent.getByTestId('comm.questions')).not.toContainText('Mael');
  await questions.filter({ hasText: 'Anzahl Personen' }).getByTestId('form.edit.number').fill('4');
  await questions.filter({ hasText: 'Theater' }).getByTestId('form.edit.yes').click();
  await parent.getByTestId('comm.questions.send').click();
  await expect(parent.getByTestId('comm.questions.saved')).toHaveText('Danke, deine Antworten sind gespeichert.');
  await shot('UJ-17.S213', 'ListQuestions', parent);
  const leo = rowOf(page, 'Leo Keller').getByTestId('childlists.cell');
  await expect(leo.nth(0)).toContainText('4');
  await expect(leo.nth(1)).toContainText('Ja');
  await expect(count).toContainText(`1 von ${families} Familien`);

  // A new last day and a reminder reach the others alone.
  await server.quiesce();
  const before = (await mail.to(mirjam.email)).length;
  const others = (await mail.to(SANDRA.email)).length;
  await page.getByTestId('comm.request.change').click();
  await page.getByTestId('comm.request.day').fill('15.01.2027');
  await page.getByTestId('comm.request.day').blur();
  await page.getByTestId('comm.request.change.save').click();
  await expect(page.getByTestId('comm.request.until')).toHaveText('15.01.2027');
  await page.getByTestId('comm.request.remind').click();
  await expect(page.getByTestId('comm.request.done')).toContainText('Erinnerte Familien:');
  await shot('UJ-17.S213', 'ChildListRequest');
  await server.quiesce();
  expect((await mail.to(SANDRA.email)).length).toBeGreaterThan(others);
  expect(await mail.to(mirjam.email)).toHaveLength(before);

  // The day after it the parents read what they answered, and the teacher still enters.
  await at(server, '2027-01-16T08:00:00+01:00');
  await parent.reload();
  await expect(parent.getByTestId('comm.questions.over')).toHaveText(OVER);
  await expect(questions.filter({ hasText: 'Anzahl Personen' }).getByTestId('form.edit.number')).toHaveValue('4');
  await expect(parent.getByTestId('comm.questions.send')).toHaveCount(0);
  await openLists(page);
  await openList(page, 'Schulfest');
  await expect(page.getByTestId('comm.request.over')).toBeVisible();
  await enter(page, 'Mael Wyss', 1, (form) => form.getByTestId('form.edit.no').click());
  await expect(rowOf(page, 'Mael Wyss').getByTestId('childlists.cell').nth(1)).toContainText('Nein');

  // Nobody can answer any more, so the parents do not hear that the list is gone.
  await server.quiesce();
  const heard = (await mail.to(mirjam.email)).length;
  await page.getByTestId('childlists.edit').click();
  await page.getByTestId('childlists.delete').click();
  await expect(page.getByTestId('childlists.delete.follows')).toHaveText(
    'Die Antworten auf der Liste gehen verloren. Läuft die Frist für die Eltern noch, erfahren sie, dass die Fragen zurückgezogen sind.',
  );
  await page.getByTestId('childlists.delete.yes').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gelöscht.');
  await server.quiesce();
  expect(await mail.to(mirjam.email)).toHaveLength(heard);
});
