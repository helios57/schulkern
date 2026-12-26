import { expect, test } from '../../fixtures';
import { coachWorld } from '../../fixtures/coach';
import { noticeTexts } from '../../fixtures/decide';
import { signIn } from '../../fixtures/login';
import {
  QUESTIONS,
  moduleRow,
  noraWorld,
  numbered,
  pick,
  reflectionsOf,
  schulband,
  solar,
} from '../../fixtures/reflections';
import { seed } from '../../fixtures/seed';
import { epochIdOf } from '../../fixtures/warnings';

// UJ-15.S47, E33 (slice 2F.11, feature epochs, boards SelfReflection and CoachPlans; REQ-CUST-ACAD-024): the epoch reflection with the
// school's six questions, and the first part of the weekly reflection with a module Nora withdrew from and her self module.

const FIRST = 'Ich kann jetzt mit der Säge umgehen, Brüche kürzen, und im Lauftreff bin ich 5 km gelaufen.';

test.describe('UJ-15 the epoch reflection', () => {
  test('Nora answers the school’s six questions on the last day of Epoch 2, Lukas and Mirjam read them, nobody is told, and after the epoch they are read-only @UJ-15.S47 @phone', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await noraWorld(server, mail, newPage);
    const back = async (email: string) => {
      const page = await newPage();
      await signIn(page, server, mail, email);
      return page;
    };

    // Friday 2026-12-18, the last day of the epoch.
    await server.clock.set('2026-12-18T09:00:00+01:00');
    await server.quiesce();
    let nora = await back(seed.people.nora.email);
    const lukas = w.lukas;
    const noticesBefore = await noticeTexts(lukas);
    await lukas.goto(`/coachees?student=${w.studentIds.nora}&epoch=${await epochIdOf(w.office, server, 2)}`);
    await expect(lukas.getByTestId('coach.notes.epoch')).toHaveText('leer');

    await nora.goto('/plan/reflections');
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('nt.epoch.card').locator('label')).toHaveText(numbered(QUESTIONS));
    await nora.getByTestId('re.answer.1').fill(FIRST);
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    for (const n of [2, 3, 4, 5]) await nora.getByTestId(`re.answer.${n}`).fill(`Antwort ${n}.`);
    // Lukas reads the answers live and read-only before the parents' meeting; question 6 stays empty.
    await expect(lukas.getByTestId('coach.notes.epoch')).toHaveText('ausgefüllt');
    await lukas.getByTestId('coach.notes.details').locator('summary').click();
    const read = lukas.getByTestId('coach.notes.epoch.answers');
    await expect(read.getByTestId('re.question')).toHaveText(numbered(QUESTIONS));
    await expect(read.getByTestId('re.answer.1')).toHaveText(FIRST);
    await expect(read.getByTestId('re.answer.5')).toHaveText('Antwort 5.');
    await expect(read.getByTestId('re.answer.6')).toHaveText('Keine Antwort.');
    await expect(read.locator('textarea')).toHaveCount(0);
    await shot('UJ-15.S47', 'SelfReflection', nora);
    await shot('UJ-15.S47', 'CoachPlans', lukas);
    await nora.reload();
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('re.answer.1')).toHaveValue(FIRST);

    const mirjam = await back(seed.people.mirjam.email);
    await mirjam.goto(`/plan/reflections?student=${w.studentIds.nora}`);
    await mirjam.getByTestId('nt.tab.epoch').click();
    await expect(mirjam.getByTestId('nt.status')).toHaveText('Nur lesen.');
    await expect(mirjam.getByTestId('re.answer.1')).toHaveText(FIRST);
    await expect(mirjam.getByTestId('nt.epoch.card').locator('textarea')).toHaveCount(0);
    await server.quiesce();
    expect(await noticeTexts(lukas)).toEqual(noticesBefore);

    // Monday 2027-01-04: read-only for her.
    await server.clock.set('2027-01-04T09:00:00+01:00');
    await server.quiesce();
    nora = await back(seed.people.nora.email);
    await nora.goto('/plan/reflections');
    await nora.getByTestId('nt.epoch.2').click();
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('nt.status')).toHaveText('Die Epoche ist zu Ende: nur lesen.');
    await expect(nora.getByTestId('re.answer.1')).toHaveText(FIRST);
    await expect(nora.getByTestId('nt.epoch.card').locator('textarea')).toHaveCount(0);
    await shot('UJ-15.S47', 'SelfReflection', nora);
  });

  test('the week lists Schulband as abgebrochen and the self module, 20,5 hours in total; 2001 characters are not saved and the earlier text stays @UJ-15.E33', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage);
    const band = await schulband(w, server);
    await solar(w, server);
    // Epoch 2 runs: she has the week open while her coach takes her out of Schulband.
    await server.clock.set('2026-11-10T09:00:00+01:00');
    await server.quiesce();
    const nora = await newPage();
    await signIn(nora, server, mail, seed.people.nora.email);
    await nora.goto('/plan/reflections');

    const week = nora.getByTestId('nt.week.card');
    const gone = moduleRow(week, nora, 'Schulband');
    await expect(gone.getByTestId('rw.module.ws')).toHaveText('1');
    await expect(gone.getByTestId('rw.module.withdrawn')).toHaveText('–');
    await expect(nora.getByTestId('rw.total')).toHaveText('Module gewählt für total 21,5 Wochenstunden');
    await band.withdraw();
    await expect(gone.getByTestId('rw.module.withdrawn')).toHaveText('Ja');
    const own = moduleRow(week, nora, 'Solar-Wetterstation');
    await expect(own.getByTestId('rw.module.subject')).toHaveText('Selbstmodul');
    await expect(own.getByTestId('rw.module.ws')).toHaveText('1,5');
    await expect(own.getByTestId('rw.module.withdrawn')).toHaveText('–');
    await expect(nora.getByTestId('rw.total')).toHaveText('Module gewählt für total 20,5 Wochenstunden');
    await pick(gone, 'gar nicht zufrieden').click();
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-15.E33', 'SelfReflection', nora);

    await nora.getByTestId('nt.tab.epoch').click();
    await nora.getByTestId('re.answer.4').fill('Die Zeit einteilen.');
    await expect
      .poll(async () => (await reflectionsOf(nora, server, w.studentIds.nora)).epochTexts[3])
      .toBe('Die Zeit einteilen.');
    await nora.getByTestId('re.answer.4').fill('x'.repeat(2001));
    await expect(nora.getByTestId('nt.epoch.card').getByRole('alert')).toHaveText('Höchstens 2000 Zeichen.');
    await shot('UJ-15.E33', 'SelfReflection', nora);
    await nora.reload();
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('re.answer.4')).toHaveValue('Die Zeit einteilen.');
  });
});
