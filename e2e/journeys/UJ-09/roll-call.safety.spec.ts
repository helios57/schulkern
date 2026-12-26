import { phones } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  addContact,
  finishOnPage,
  level,
  mondayAt,
  noticesOf,
  openLevel,
  readRolls,
  row,
} from '../../fixtures/roll-call';
import { seed } from '../../fixtures/seed';

// UJ-09.S1, E1: the check-in of a half-day and what follows when a child is missing (slice 7A.1; REQ-CUST-SAFE-001, -002, boards RollCall, MissingCase,
// Home, Dashboard). It needs the feature safety. The day is Monday 2027-01-11; the school has no sites, so each level has one list.

const LEVEL = 'Primarschule';
const RUTH = { name: 'Ruth Keller', phone: '033 000 43 50' };

test.describe('UJ-09 the check-in', () => {
  test('Leo is missing: his mother is alerted at once, nobody answers, Andrea takes the case, reaches the grandmother and closes it @UJ-09.S1 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [mirjam, andrea, karin] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await phones(karin, server, 'Mirjam Keller', { mobile: '079 000 11 22' });
    await server.clock.set(mondayAt('08:10'));
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await addContact(mirjam, karin, server, 'Leo Keller', RUTH);

    // His level is open, everybody is there, and one tap says that Leo is not.
    await lukas.goto('/attendance');
    const list = level(lukas, LEVEL);
    await expect(list).toHaveAttribute('open', '');
    const all = (await readRolls(lukas, server)).lists.find((l) => l.levelName === LEVEL)!.entries.length;
    await expect(list.getByTestId('roll.status')).toHaveText(`${all} von ${all} da`);
    await expect(list.getByTestId('roll.due')).toHaveText('Fertig bis 08:30');
    await row(lukas, 'Leo K.').getByTestId('roll.tick').click();
    await expect(list.getByTestId('roll.status')).toHaveText(`${all - 1} von ${all} da`);
    await expect(row(lukas, 'Leo K.').getByTestId('roll.missing')).toHaveText('fehlt');
    await expect(row(lukas, 'Leo K.').getByTestId('roll.meta')).toHaveText('Lukas Meier, 08:10');
    await list.getByTestId('roll.finish').click();
    await expect(list.getByTestId('roll.ask')).toContainText('1 Kind fehlt ohne Meldung:');
    await expect(list.getByTestId('roll.ask.told')).toHaveText('Die Eltern werden sofort informiert.');
    await shot('UJ-09.S1', 'RollCall', lukas);
    await list.getByTestId('roll.ask.back').click();
    await finishOnPage(lukas, LEVEL, ['Leo K.']);
    await expect(list.getByTestId('roll.status')).toHaveText('Fertig um 08:10, Lukas Meier');

    // His mother is asked on every page and by an email that says nothing about him.
    await mirjam.goto('/');
    const asked = mirjam.getByTestId('missing.card');
    await expect(asked).toContainText('Leo fehlt. Ist Leo bei dir?');
    await expect(asked).toContainText('Seit 08:10, am Vormittag nicht angekommen.');
    await shot('UJ-09.S1', 'Home', mirjam);
    await server.quiesce();
    const [letter] = await mail.to(seed.people.mirjam.email);
    expect(letter!.text).toContain('Wichtige Mitteilung der Schule');
    expect(letter!.text).not.toContain('Leo');
    await mirjam.goto('/notifications');
    await expect(mirjam.getByTestId('shell.main')).toContainText('Leo ist heute nicht in der Schule angekommen');
    // The secretary knows it from the first minute, and that his mother has been asked.
    await expect(andrea.getByTestId('missing.card.text')).toContainText('Die Eltern sind seit 08:10 informiert.');

    // Nobody has answered by 08:25: the secretary and the school admins are to call.
    await server.clock.set(mondayAt('08:25'));
    await server.quiesce();
    for (const p of [andrea, karin])
      await expect(p.getByTestId('missing.card.title')).toHaveText('Leo Keller, 3./4. Klasse, fehlt');
    await shot('UJ-09.S1', 'Dashboard', andrea);
    await andrea.goto('/notifications');
    await expect(andrea.getByTestId('shell.main')).toContainText(
      'Leo Keller fehlt seit 08:10, und die Eltern haben nicht bestätigt, wo das Kind ist. Bitte sofort anrufen.',
    );
    await andrea.getByTestId('missing.open').click();
    await expect(andrea.getByTestId('missing.callNow')).toHaveText('Bitte sofort anrufen.');
    await andrea.getByTestId('missing.take').click();
    await expect(andrea.getByTestId('missing.takenBy')).toHaveText('Andrea Brunner, 08:25');
    await expect(karin.getByTestId('missing.card')).toContainText('Andrea Brunner ruft an, seit 08:25.');

    await server.clock.set(mondayAt('08:27'));
    const number = (name: string) => andrea.getByTestId('missing.number').filter({ hasText: name });
    await expect(number('Mirjam Keller')).toContainText('+41 79 000 11 22');
    await number('Mirjam Keller').getByTestId('missing.call.open').click();
    await andrea.getByTestId('missing.call.missed').click();
    await expect(andrea.getByTestId('missing.call')).toContainText('Mirjam Keller, 08:27: Nicht erreicht');
    await number('Ruth Keller').getByTestId('missing.call.open').click();
    await andrea.getByTestId('missing.call.said').fill('krank, vergessen zu melden');
    await andrea.getByTestId('missing.call.reached').click();
    await expect(andrea.getByTestId('missing.call').nth(1)).toContainText(
      'Ruth Keller, 08:27: Erreicht, krank, vergessen zu melden',
    );
    await shot('UJ-09.S1', 'MissingCase', andrea);
    await andrea.getByTestId('missing.excuse').click();
    await andrea.getByTestId('missing.excuse.said').fill('Grossmutter: krank, vergessen zu melden');
    await andrea.getByTestId('missing.excuse.yes').click();
    await expect(andrea.getByTestId('missing.end')).toContainText('Leo ist entschuldigt, seit 08:27');
    await expect(andrea.getByTestId('missing.said')).toHaveText('Grossmutter: krank, vergessen zu melden');
    await expect(asked).toHaveCount(0);
    await mirjam.goto('/notifications');
    await expect(mirjam.getByTestId('shell.main')).toContainText(
      'Leo Keller ist entschuldigt. Der Fall ist geschlossen.',
    );
  });

  test('nobody finishes the list by 08:30: the team and the secretary are reminded, after five minutes the school admins, no parent; Andrea does it herself @UJ-09.E1', async ({
    page: andrea,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [lukas, karin, mirjam] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await lukas.goto('/attendance');
    await andrea.goto('/attendance');
    const due = `Die Check-in-Liste ${LEVEL} vom Vormittag ist noch nicht fertig (Frist 08:30).`;
    await server.clock.set(mondayAt('08:30'));
    await server.quiesce();
    for (const p of [lukas, andrea]) {
      await expect(level(p, LEVEL).getByTestId('roll.due')).toHaveText('Noch nicht fertig, Frist war 08:30');
      await p.goto('/notifications');
      await expect(p.getByTestId('shell.main')).toContainText(due);
    }
    await karin.goto('/notifications');
    expect(await noticesOf(karin, server)).not.toContain(due);
    await server.clock.set(mondayAt('08:35'));
    await server.quiesce();
    await expect(karin.getByTestId('shell.main')).toContainText(due);
    expect(await noticesOf(mirjam, server)).not.toContain('Check-in-Liste');
    await mirjam.goto('/');
    await expect(mirjam.getByTestId('missing.card')).toHaveCount(0);

    // Andrea has asked in the class: she finishes the list herself.
    await andrea.goto('/attendance');
    await openLevel(andrea, LEVEL);
    await shot('UJ-09.E1', 'RollCall', andrea);
    await level(andrea, LEVEL).getByTestId('roll.finish').click();
    await expect(level(andrea, LEVEL).getByTestId('roll.status')).toHaveText('Fertig um 08:35, Andrea Brunner');
    await lukas.goto('/attendance');
    await expect(level(lukas, LEVEL).getByTestId('roll.status')).toHaveText('Fertig um 08:35, Andrea Brunner');
  });
});
