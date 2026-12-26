import { phones } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { finishWithout, mondayAt } from '../../fixtures/roll-call';
import { seed } from '../../fixtures/seed';

// UJ-09.E3, E30: what a mother answers when her child did not arrive (slice 7A.1; REQ-CUST-SAFE-002, boards MissingCase, Dashboard). It needs the feature
// safety. The day is Monday 2027-01-11, and Leo Keller is missing since 08:10.

test.describe('UJ-09 the answer of a mother', () => {
  test('while the secretary calls, Mirjam says that Leo is with her: the case is closed for everybody @UJ-09.E3', async ({
    page: andrea,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [lukas, mirjam] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await server.clock.set(mondayAt('08:10'));
    await finishWithout(lukas, server, 'Primarschule', ['Leo K.']);
    await server.clock.set(mondayAt('08:25'));
    await server.quiesce();
    await andrea.getByTestId('missing.open').click();
    await andrea.getByTestId('missing.take').click();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/');
    await mirjam.getByTestId('missing.withMe').click();
    await expect(andrea.getByTestId('missing.end')).toContainText('Leo ist bei Mirjam Keller, seit 08:25');
    await expect(andrea.getByTestId('missing.take')).toHaveCount(0);
    await shot('UJ-09.E3', 'MissingCase', andrea);
    await expect(mirjam.getByTestId('missing.card')).toHaveCount(0);
    await lukas.goto('/notifications');
    await expect(lukas.getByTestId('shell.main')).toContainText('Leo Keller ist bei Mirjam Keller.');
  });

  test('Mirjam does not know where Leo is: the secretary is called at once, before the time of the parents is over @UJ-09.E30', async ({
    page: andrea,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [lukas, mirjam] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await phones(andrea, server, 'Mirjam Keller', { mobile: '079 000 11 22' });
    await server.clock.set(mondayAt('08:10'));
    await finishWithout(lukas, server, 'Primarschule', ['Leo K.']);
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mirjam.goto('/');
    await server.clock.set(mondayAt('08:14'));
    await mirjam.getByTestId('missing.notWithMe').click();
    await expect(mirjam.getByTestId('missing.card.answered')).toHaveText(
      'Du hast um 08:14 geantwortet: Nicht bei mir.',
    );
    await expect(andrea.getByTestId('missing.card.title')).toHaveText('Leo Keller, 3./4. Klasse, fehlt');
    await shot('UJ-09.E30', 'Dashboard', andrea);
    await andrea.getByTestId('missing.open').click();
    await expect(andrea.getByTestId('missing.callNow')).toHaveText('Bitte sofort anrufen.');
    await expect(andrea.getByTestId('missing.answer')).toContainText('Mirjam Keller, 08:14: Nicht bei mir');
    await expect(andrea.getByTestId('missing.number').first()).toContainText('+41 79 000 11 22');
    await shot('UJ-09.E30', 'MissingCase', andrea);
  });
});
