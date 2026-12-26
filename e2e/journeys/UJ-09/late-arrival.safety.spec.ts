import { phones } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signIn, signInByLink, storedFactor, useSession } from '../../fixtures/login';
import { losesNetwork } from '../../fixtures/offline';
import { finishWithout, level, mondayAt, noticesOf, row, setRules } from '../../fixtures/roll-call';
import { seed } from '../../fixtures/seed';

// UJ-09.S11, S50, E5: who comes late, who is gone after the check-in, and two who tick at once (slice 7A.2; REQ-CUST-SAFE-001 to -003, boards RollCall,
// MissingCase, Home). It needs the feature safety. The day is Monday 2027-01-11.

const LEVEL = 'Primarschule';

test.describe('UJ-09 after the check-in', () => {
  test('Samuel comes at 08:35: the case closes, his mother reads nothing any more, and nobody is called @UJ-09.S11 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [brigitte, karin] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await setRules(karin, server, {}, { windowMinutes: 30 });
    await useSession(lukas, 'lukas');
    await server.clock.set(mondayAt('08:10'));
    await signInByLink(brigitte, server, mail, 'brigitte.rueegg@example.ch');
    await finishWithout(lukas, server, LEVEL, ['Samuel R.']);
    await brigitte.goto('/');
    await expect(brigitte.getByTestId('missing.card')).toContainText('Samuel fehlt. Ist Samuel bei dir?');
    await shot('UJ-09.S11', 'Home', brigitte);
    await server.clock.set(mondayAt('08:36'));
    await lukas.goto('/attendance');
    const samuel = row(lukas, 'Samuel R.');
    await expect(samuel.getByTestId('roll.missing')).toHaveText('fehlt');
    await samuel.getByTestId('roll.isHere').click();
    await samuel.getByTestId('roll.arrived').fill('8.35');
    await samuel.getByTestId('roll.arrived.save').click();
    await expect(samuel).toContainText('Bitte eine Uhrzeit wie 08:30 angeben.');
    await samuel.getByTestId('roll.arrived').fill('08:35');
    await samuel.getByTestId('roll.arrived.save').click();
    await expect(samuel.getByTestId('roll.meta')).toHaveText('da seit 08:35 · Lukas Meier, 08:36');
    await expect(samuel.getByTestId('roll.missing')).toHaveCount(0);
    await shot('UJ-09.S11', 'RollCall', lukas);
    await expect(brigitte.getByTestId('missing.card')).toHaveCount(0);
    await brigitte.goto('/notifications');
    await expect(brigitte.getByTestId('shell.main')).toContainText('Samuel Rüegg ist um 08:35 verspätet angekommen.');
    // The time of the parents would be over now, and still nobody is to call.
    await server.clock.set(mondayAt('08:45'));
    await server.quiesce();
    expect(await noticesOf(karin, server)).not.toContain('Samuel');
    await expect(karin.getByTestId('missing.card')).toHaveCount(0);
  });

  test('after the break Lea is gone: a case at once with where she was last, for her parents and the office, the check-in keeps that she was there, and gone and found without a network alarms nobody @UJ-09.S50 @phone', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [irene, andrea] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    const network = await losesNetwork(lukas);
    await phones(andrea, server, 'Irene Pfister', { mobile: '079 000 11 22' });
    await useSession(lukas, 'lukas');
    await server.clock.set(mondayAt('08:10'));
    await finishWithout(lukas, server, LEVEL, []);
    await server.clock.set(mondayAt('10:20'));
    await signInByLink(irene, server, mail, 'irene.pfister@example.ch');
    storedFactor(server, 'lukas', seed.people.lukas.email);
    await signIn(lukas, server, mail, seed.people.lukas.email);
    await lukas.goto('/attendance');
    const list = level(lukas, LEVEL);
    await list.getByTestId('roll.gone').click();
    await list.getByTestId('roll.gone.who').selectOption({ label: 'Lea P.' });
    await list.getByTestId('roll.gone.seen').fill('10:00, Pausenplatz');
    await shot('UJ-09.S50', 'RollCall', lukas);
    await list.getByTestId('roll.gone.report').click();
    await expect(row(lukas, 'Lea P.').getByTestId('roll.missing')).toHaveText('fehlt');

    await irene.goto('/');
    await expect(irene.getByTestId('missing.card')).toContainText('Seit 10:20, nicht mehr in der Klasse.');
    await shot('UJ-09.S50', 'Home', irene);
    await expect(andrea.getByTestId('missing.card.title')).toHaveText('Lea Pfister, 3./4. Klasse, fehlt');
    await row(lukas, 'Lea P.').getByTestId('roll.case').click();
    await expect(lukas.getByTestId('missing.over')).toContainText('nicht mehr in der Klasse');
    await expect(lukas.getByTestId('missing.lastSeen')).toHaveText('10:00, Pausenplatz');
    await lukas.getByTestId('missing.number').first().getByTestId('missing.call.open').click();
    await lukas.getByTestId('missing.call.missed').click();
    await shot('UJ-09.S50', 'MissingCase', lukas);
    await andrea.getByTestId('missing.open').click();
    await expect(andrea.getByTestId('missing.call')).toContainText('Nicht erreicht');
    await expect(andrea.getByTestId('missing.call')).toContainText('(Lukas Meier)');
    await lukas.getByTestId('missing.close').click();
    await lukas.getByTestId('missing.close.yes').click();
    await expect(irene.getByTestId('missing.card')).toHaveCount(0);
    await expect(andrea.getByTestId('missing.end')).toContainText('Gefunden um 10:20');
    // On the list nothing says any more that she is missing.
    await lukas.goto('/attendance');
    await expect(row(lukas, 'Lea P.')).toBeVisible();
    await expect(row(lukas, 'Lea P.').getByTestId('roll.missing')).toHaveCount(0);

    // Out in the wood without a network she is gone and found again: both ticks arrive together, and nobody is alarmed.
    await server.clock.set(mondayAt('11:00'));
    const heard = await noticesOf(irene, server);
    await network.lose();
    await expect(lukas.getByTestId('attendance.stale')).toBeVisible();
    await list.getByTestId('roll.gone').click();
    await list.getByTestId('roll.gone.who').selectOption({ label: 'Lea P.' });
    await list.getByTestId('roll.gone.report').click();
    await expect(row(lukas, 'Lea P.').getByTestId('roll.missing')).toHaveText('fehlt');
    await row(lukas, 'Lea P.').getByTestId('roll.isHere').click();
    await row(lukas, 'Lea P.').getByTestId('roll.arrived.save').click();
    await expect(lukas.getByTestId('roll.waits')).toContainText('2 Haken warten auf diesem Gerät');
    await network.find();
    await expect(lukas.getByTestId('roll.waits')).toHaveCount(0);
    await expect(lukas.getByTestId('roll.refused')).toHaveCount(0);
    await expect(row(lukas, 'Lea P.').getByTestId('roll.missing')).toHaveCount(0);
    await server.quiesce();
    expect(await noticesOf(irene, server)).toBe(heard);
    await andrea.goto('/');
    await expect(andrea.getByTestId('missing.card')).toHaveCount(0);
  });

  test('Lukas has no network and ticks Leo, whom Ruth has ticked too: his list says so, and with the network both ticks are there and Leo counts once @UJ-09.E5', async ({
    page: lukas,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [ruth, karin] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await setRules(karin, server, { ticking: true });
    await useSession(lukas, 'lukas');
    await signIn(ruth, server, mail, 'ruth.ammann@example.ch');
    const network = await losesNetwork(lukas);
    await lukas.goto('/attendance');
    await ruth.goto('/attendance');
    // Another level is not hers to finish: its list says whose it is.
    await expect(level(ruth, 'Orientierungsschule').getByTestId('roll.others')).toHaveText(
      'Fertig machen kann die Liste das Team der Stufe oder das Sekretariat.',
    );
    const status = (p: typeof ruth) => level(p, LEVEL).getByTestId('roll.status');
    await expect(status(lukas)).toHaveText(/0 von \d+ da/);
    await network.lose();
    await expect(lukas.getByTestId('attendance.stale')).toBeVisible();
    await row(lukas, 'Leo K.').getByTestId('roll.tick').click();
    await expect(lukas.getByTestId('roll.waits')).toHaveText(
      'Kein Netz: 1 Haken wartet auf diesem Gerät. Lass diese Seite offen.',
    );
    await expect(status(lukas)).toHaveText(/1 von \d+ da/);
    await shot('UJ-09.E5', 'RollCall', lukas);
    await row(ruth, 'Leo K.').getByTestId('roll.tick').click();
    await expect(status(ruth)).toHaveText(/1 von \d+ da/);
    await network.find();
    await expect(lukas.getByTestId('roll.waits')).toHaveCount(0);
    await expect(lukas.getByTestId('roll.refused')).toHaveCount(0);
    await row(ruth, 'Mael W.').getByTestId('roll.tick').click();
    for (const p of [ruth, lukas]) {
      await expect(status(p)).toHaveText(/2 von \d+ da/);
      await expect(row(p, 'Leo K.').getByTestId('roll.tick')).toHaveAttribute('aria-checked', 'true');
    }

    // Where everybody is there at first: Lukas has seen Samuel, without a network, and just after that Ruth misses him. Lukas says which holds before he finishes.
    await setRules(karin, server, { ticking: false });
    await lukas.goto('/attendance');
    await ruth.goto('/attendance');
    const tick = (p: typeof ruth) => row(p, 'Samuel R.').getByTestId('roll.tick');
    await expect(tick(lukas)).toHaveAttribute('aria-checked', 'true');
    await expect(tick(ruth)).toHaveAttribute('aria-checked', 'true');
    await network.lose();
    await expect(lukas.getByTestId('attendance.stale')).toBeVisible();
    await tick(lukas).click();
    await expect(tick(lukas)).toHaveAttribute('aria-checked', 'false');
    await tick(lukas).click();
    await expect(tick(lukas)).toHaveAttribute('aria-checked', 'true');
    await tick(ruth).click();
    await expect(row(ruth, 'Samuel R.').getByTestId('roll.missing')).toBeVisible();
    await network.find();
    await expect(lukas.getByTestId('roll.waits')).toHaveCount(0);
    for (const p of [ruth, lukas])
      await expect(row(p, 'Samuel R.').getByTestId('roll.differ')).toHaveText(
        /^Lukas Meier hat Samuel R\. um \d\d:\d\d gesehen, Ruth Ammann hat Samuel R\. um \d\d:\d\d als fehlend markiert\.$/,
      );
    const list = level(lukas, LEVEL);
    await list.getByTestId('roll.finish').click();
    await expect(list.getByTestId('roll.ask.differ')).toContainText('Was gilt?');
    await shot('UJ-09.E5', 'RollCall', lukas);
    await list.getByTestId('roll.differ.here').click();
    await expect(list.getByTestId('roll.ask.differ')).toHaveCount(0);
    await expect(row(ruth, 'Samuel R.').getByTestId('roll.differ')).toHaveCount(0);
    await list.getByTestId('roll.finish').click();
    await expect(status(lukas)).toContainText('Lukas Meier');

    // After the end Ruth misses him again, a moment after Lukas has seen him: he stays missing, both words stand on the case, and one of them decides there.
    await server.clock.set(mondayAt('08:05'));
    const listOfRuth = level(ruth, LEVEL);
    await listOfRuth.getByTestId('roll.gone').click();
    await listOfRuth.getByTestId('roll.gone.who').selectOption({ label: 'Samuel R.' });
    await listOfRuth.getByTestId('roll.gone.report').click();
    const samuel = row(lukas, 'Samuel R.');
    await expect(samuel.getByTestId('roll.missing')).toHaveText('fehlt');
    await expect(samuel.getByTestId('roll.decide.here')).toBeVisible();
    await expect(samuel.getByTestId('roll.decide.lacks')).toBeVisible();
    await samuel.getByTestId('roll.case').click();
    await expect(lukas.getByTestId('missing.tick').last()).toHaveText(/^\s*Ruth Ammann, um \d\d:\d\d: fehlt\s*$/);
    await expect(lukas.getByTestId('missing.decide')).toContainText('Zwei Personen sagen Verschiedenes über Samuel.');
    await shot('UJ-09.E5', 'MissingCase', lukas);
    await lukas.getByTestId('missing.decide.here').click();
    await expect(lukas.getByTestId('missing.end')).toBeVisible();
    await expect(row(ruth, 'Samuel R.').getByTestId('roll.missing')).toHaveCount(0);
  });
});
