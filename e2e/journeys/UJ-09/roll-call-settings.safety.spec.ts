import { phones, rights } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { finishWithout, level, mondayAt, setRules } from '../../fixtures/roll-call';

// UJ-09.S31, E42: what the school sets for the check-in, and a guardian who may only know (slice 7A.3; REQ-CUST-SAFE-001, -002, -006, boards SettingsDaily,
// MissingCase). It needs the feature safety. The day is Monday 2027-01-11.

const ROLF = 'rolf.suter@example.ch';

test.describe('UJ-09 the settings of the check-in', () => {
  test('Karin sets how each level checks in, the deadlines and the time of the parents; from then on they hold @UJ-09.S31 @phone', async ({
    page: karin,
    server,
    newPage,
    shot,
  }) => {
    const [lukas, andrea] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await useSession(lukas, 'lukas');
    await useSession(andrea, 'andrea');
    await karin.goto('/settings');
    await karin.getByTestId('settings.checkIn').click();
    const school = karin.getByTestId('roll.settings.school');
    await expect(school.getByTestId('roll.settings.present')).toBeChecked();
    await expect(school.getByTestId('roll.settings.now')).toBeChecked();
    await school.getByTestId('roll.settings.morning').fill('8.30h');
    await karin.getByTestId('roll.settings.minutes').fill('45');
    await karin.getByTestId('roll.settings.save').click();
    await expect(school).toContainText('Bitte eine Uhrzeit wie 08:30 angeben.');
    await expect(karin.getByTestId('roll.settings')).toContainText('Bitte 5 bis 30 Minuten angeben.');
    await expect(karin.getByTestId('roll.settings.saved')).not.toHaveText('Gespeichert.');

    await school.getByTestId('roll.settings.morning').fill('08:45');
    await school.getByTestId('roll.settings.afternoon').fill('14:00');
    await karin.getByTestId('roll.settings.minutes').fill('20');
    await karin.getByTestId('roll.settings.infoOnly').check();
    await karin.getByTestId('roll.settings.count').fill('4');
    // The upper school ticks everybody, and its team decides when the parents hear of it.
    const upper = karin.getByTestId('roll.settings.level').filter({ hasText: 'Orientierungsschule' });
    await upper.getByTestId('roll.settings.own').check();
    await upper.getByTestId('roll.settings.ticking').check();
    await upper.getByTestId('roll.settings.wait').check();
    await expect(upper.getByTestId('roll.settings.risk')).toContainText(
      'Die Eltern wissen dann noch nicht, dass ihr Kind fehlt',
    );
    await shot('UJ-09.S31', 'SettingsDaily', karin);
    await karin.getByTestId('roll.settings.save').click();
    await expect(karin.getByTestId('roll.settings.saved')).toHaveText('Gespeichert.');
    await karin.reload();
    await expect(school.getByTestId('roll.settings.morning')).toHaveValue('08:45');
    await expect(upper.getByTestId('roll.settings.ticking')).toBeChecked();

    // The deadlines are the new ones, and each level checks in in its own way.
    await server.clock.set(mondayAt('08:30'));
    await server.quiesce();
    await lukas.goto('/attendance');
    await expect(level(lukas, 'Primarschule').getByTestId('roll.due')).toHaveText('Fertig bis 08:45');
    await expect(level(lukas, 'Orientierungsschule').getByTestId('roll.status')).toHaveText(/0 von \d+ da/);
    await finishWithout(lukas, server, 'Primarschule', ['Leo K.']);
    await server.clock.set(mondayAt('08:45'));
    await server.quiesce();
    await andrea.goto('/notifications');
    const notices = (text: string) => andrea.getByTestId('notifications.entry.what').filter({ hasText: text });
    await expect(notices('Die Check-in-Liste Orientierungsschule vom Vormittag ist noch nicht fertig')).toHaveCount(1);
    await expect(notices('Leo Keller')).toHaveCount(0);
    await expect(notices('Check-in-Liste Primarschule')).toHaveCount(0);
    await server.clock.set(mondayAt('08:50'));
    await server.quiesce();
    await expect(notices('Leo Keller fehlt seit 08:30')).toHaveCount(1);
  });

  test('Rolf may only know: he says that Tobias is with him, and the case stays open until his mother is asked @UJ-09.E42', async ({
    page: andrea,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, lukas, rolf] = [await newPage(), await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    await rights(karin, server, 'Rolf Suter', 'Tobias Suter', {
      custody: false,
      academicView: false,
      billing: false,
      pickup: false,
      consentAuthority: false,
      infoOnly: true,
    });
    await phones(karin, server, 'Anita Suter', { mobile: '079 000 11 22' });
    await setRules(karin, server, {}, { tellsInfoOnly: true });
    await server.clock.set(mondayAt('08:10'));
    await signInByLink(rolf, server, mail, ROLF);
    await finishWithout(lukas, server, 'Primarschule', ['Tobias S.']);
    await rolf.goto('/');
    await rolf.getByTestId('missing.withMe').click();
    await expect(rolf.getByTestId('missing.card.answered')).toHaveText('Du hast um 08:10 geantwortet: Bei mir.');
    await server.clock.set(mondayAt('08:25'));
    await server.quiesce();
    await expect(andrea.getByTestId('missing.card.title')).toHaveText('Tobias Suter, 3./4. Klasse, fehlt');
    await andrea.getByTestId('missing.open').click();
    await expect(andrea.getByTestId('missing.answer')).toContainText('Rolf Suter, 08:10: Bei mir');
    await expect(andrea.getByTestId('missing.hint')).toHaveText(
      'Nur ein Hinweis: Bitte frag einen Elternteil mit Sorgerecht.',
    );
    await expect(andrea.getByTestId('missing.number').first()).toContainText('Anita Suter');
    await shot('UJ-09.E42', 'MissingCase', andrea);
  });
});
