import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import {
  isMissing,
  openAlarm,
  plannedAtLernwil,
  readAlarm,
  startByRpc,
  tapsAt,
  tickTheRest,
} from '../../fixtures/alarm';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { DANIEL, KATRIN, URS, addFather, announceVisit } from '../../fixtures/missing';
import { seed } from '../../fixtures/seed';

// UJ-09.S89, E91: who is missing when an alarm ends (slice 7B.5; REQ-CUST-SAFE-015, boards SettingsDaily, AssemblyPoint, MissingCase, Dashboard, Home). It
// needs the feature safety. The day is Tuesday 2027-01-12.

test.describe('UJ-09 somebody is missing after a drill', () => {
  test('the parents wait for the school admin, who tells them; their answers close the case @UJ-09.S89 @phone', async ({
    page: karin,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [claudia, daniel, andrea, katrin, urs] = [
      await newPage(),
      await newPage(),
      await newPage(),
      await newPage(),
      await newPage(),
    ];
    await useSession(karin, 'karin');
    storedFactor(server, 'karin', seed.people.karin.email);
    storedFactor(server, 'andrea', seed.people.andrea.email);
    await addFather(karin, urs, server, mail);

    // The setting: the school admins and the coach at once, the parents when a school admin decides it.
    await karin.goto('/settings');
    await karin.getByTestId('settings.missing').click();
    await expect(karin.getByTestId('missing.settings.office')).toBeChecked();
    await expect(karin.getByTestId('missing.settings.now')).toBeChecked();
    await expect(karin.getByTestId('missing.settings.risk')).toHaveCount(0);
    await karin.getByTestId('missing.settings.office').uncheck();
    await karin.getByTestId('missing.settings.coach').check();
    await karin.getByTestId('missing.settings.wait').check();
    await expect(karin.getByTestId('missing.settings.risk')).toContainText(
      'Die Eltern wissen dann noch nicht, dass ihr Kind fehlt',
    );
    await shot('UJ-09.S89', 'SettingsDaily');
    await karin.getByTestId('missing.settings.save').click();
    await expect(karin.getByTestId('missing.settings.saved')).toHaveText('Gespeichert.');
    await karin.reload();
    await expect(karin.getByTestId('missing.settings.coach')).toBeChecked();
    await expect(karin.getByTestId('missing.settings.minutes')).toHaveValue('5');

    await plannedAtLernwil(karin, server);
    await server.clock.set(tapsAt('14:05'));
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await signIn(daniel, server, mail, DANIEL);
    await signIn(andrea, server, mail, seed.people.andrea.email);
    await signIn(katrin, server, mail, KATRIN);
    await signIn(urs, server, mail, URS.email);
    const id = await startByRpc(claudia, server, 'drill');
    await tickTheRest(claudia, server, id, ['Julia Widmer']);

    // Claudia ends it and says whom she told; Julia's case is open at once.
    await openAlarm(claudia, id);
    await claudia.getByTestId('alarm.end').click();
    await expect(claudia.getByTestId('alarm.end.cases')).toHaveText(
      'Für jedes fehlende Kind wird ein Vermisstenfall eröffnet.',
    );
    await claudia.getByTestId('alarm.end.told').fill('Karin Tobler');
    await claudia.getByTestId('alarm.end.yes').click();
    await expect(claudia.getByTestId('alarm.ended')).toHaveText('Übung in Lernwil beendet');
    for (const p of [claudia, karin, daniel]) {
      const card = p.getByTestId('missing.card');
      await expect(card.getByTestId('missing.card.title')).toHaveText(
        'Julia Widmer, 5./6. Klasse, fehlt: Die Eltern wissen es noch nicht',
      );
      await expect(card.getByTestId('missing.card.text')).toHaveText(
        'Seit 14:05, nach der Übung in Lernwil. Informiert: Schulleitung und Daniel Ryser (Coach).',
      );
      await expect(card.getByTestId('missing.tell')).toHaveCount(p === karin ? 1 : 0);
    }
    await shot('UJ-09.S89', 'AssemblyPoint', claudia);
    await karin.goto('/overview');
    await expect(karin.getByTestId('missing.card')).toBeVisible();
    await shot('UJ-09.S89', 'Dashboard');
    await daniel.goto('/');
    await expect(daniel.getByTestId('missing.card')).toBeVisible();
    await shot('UJ-09.S89', 'Home', daniel);
    // Neither the secretary nor the parents were told: she hears of the drill without a name and may read the case, they find nothing.
    await andrea.goto('/notifications');
    await expect(andrea.getByTestId('notifications.list')).toContainText('Übung in Lernwil beendet: 1 Kind fehlt.');
    await expect(andrea.getByTestId('notifications.list')).not.toContainText('Julia');
    for (const p of [katrin, urs]) {
      await p.goto('/notifications');
      await expect(p.getByTestId('notifications.empty')).toBeVisible();
      await expect(p.getByTestId('shell.main')).not.toContainText('Julia');
    }
    await expect(katrin.getByTestId('missing.card')).toHaveCount(0);

    // Before the take-over time Daniel reads whom to call, not the numbers of the parents.
    await daniel.goto('/');
    await daniel.getByTestId('missing.open').click();
    await expect(daniel.getByTestId('missing.waits')).toContainText('Die Eltern von Julia Widmer wissen es noch nicht');
    await expect(daniel.getByTestId('missing.waits')).toContainText('Eine Schulleitung entscheidet');
    await expect(daniel.getByTestId('missing.tell')).toHaveCount(0);
    await expect(daniel.getByTestId('missing.numbersLater')).toBeVisible();
    await expect(daniel.getByTestId('missing.number')).toHaveCount(0);

    // Five minutes later nobody has decided: Karin is told again, and the numbers are there.
    await server.clock.set(tapsAt('14:11'));
    await server.quiesce();
    await karin.goto('/notifications');
    await expect(karin.getByTestId('shell.main')).toContainText(
      'Julia Widmer fehlt seit 14:05, und die Eltern wissen es noch nicht. Bitte entscheide jetzt.',
    );
    await daniel.reload();
    await expect(daniel.getByTestId('missing.number').filter({ hasText: 'Urs Widmer' })).toContainText(
      '+41 79 000 11 22',
    );
    await daniel.getByTestId('missing.police.on').click();
    await expect(daniel.getByTestId('missing.waits')).toContainText(
      'Die Polizei ist seit 14:11 informiert (Daniel Ryser)',
    );

    // Karin is asked in the same breath, opens the case and tells the parents.
    await karin.goto('/overview');
    await expect(karin.getByTestId('missing.card.police')).toHaveText(
      'Die Polizei ist seit 14:11 informiert (Daniel Ryser). Sollen es die Eltern jetzt erfahren?',
    );
    await karin.getByTestId('missing.open').click();
    await expect(karin.getByTestId('missing.name')).toHaveText('Julia Widmer, 5./6. Klasse');
    await expect(karin.getByTestId('missing.close')).toBeDisabled();
    await shot('UJ-09.S89', 'MissingCase');
    await karin.getByTestId('missing.tell').click();
    await expect(karin.getByTestId('missing.parentsTold')).toContainText('Seit 14:11, entschieden von Karin Tobler.');
    await expect(daniel.getByTestId('missing.parentsTold')).toContainText('entschieden von Karin Tobler');
    await expect(claudia.getByTestId('missing.card.title')).toHaveText('Julia Widmer, 5./6. Klasse, fehlt');

    // Both parents are asked, wherever they are; the mother has not seen her, the father has her.
    for (const p of [katrin, urs]) {
      await expect(p.getByTestId('missing.card')).toContainText('Julia fehlt. Ist Julia bei dir?');
      await expect(p.getByTestId('missing.card.police')).toHaveText('Die Polizei ist seit 14:11 informiert.');
    }
    await katrin.goto('/');
    await shot('UJ-09.S89', 'Home', katrin);
    await katrin.getByTestId('missing.notWithMe').click();
    await expect(katrin.getByTestId('missing.card.answered')).toHaveText(
      'Du hast um 14:11 geantwortet: Nicht bei mir.',
    );
    await expect(karin.getByTestId('missing.answer')).toHaveText('Katrin Widmer, 14:11: Nicht bei mir');
    await karin.getByTestId('missing.police.off').click();
    await expect(karin.getByTestId('missing.close')).toBeEnabled();
    await urs.getByTestId('missing.withMe').click();
    await expect(karin.getByTestId('missing.end')).toContainText('Julia ist bei Urs Widmer, seit 14:11');
    await shot('UJ-09.S89', 'MissingCase');
    for (const p of [claudia, katrin, urs]) await expect(p.getByTestId('missing.card')).toHaveCount(0);
    for (const p of [katrin, daniel]) {
      await p.goto('/notifications');
      await expect(p.getByTestId('shell.main')).toContainText('Julia Widmer ist bei Urs Widmer.');
    }
  });

  test('an adult and a visitor are missing, no child: both names stay in red, and no case opens @UJ-09.E91', async ({
    page: claudia,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const [karin, petra] = [await newPage(), await newPage()];
    await useSession(karin, 'karin');
    await plannedAtLernwil(karin, server, ['Simon Hunziker']);
    await announceVisit(karin, server, { firstName: 'Sara', lastName: 'Wenger' });
    await server.clock.set(tapsAt('14:05'));
    storedFactor(server, 'karin', seed.people.karin.email);
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await signIn(karin, server, mail, seed.people.karin.email);
    await signIn(petra, server, mail, PETRA.email);
    const id = await startByRpc(claudia, server, 'drill');
    await openAlarm(claudia, id);
    await expect(isMissing(claudia, 'Sara W.')).toHaveCount(1);
    await tickTheRest(claudia, server, id, ['Simon Hunziker', 'Sara W.']);
    await expect(claudia.getByTestId('alarm.open')).toHaveText('2');
    await claudia.getByTestId('alarm.end').click();
    await expect(claudia.getByTestId('alarm.end.names')).toContainText('Simon Hunziker');
    await expect(claudia.getByTestId('alarm.end.names')).toContainText('Sara W.');
    await expect(claudia.getByTestId('alarm.end.cases')).toHaveCount(0);
    await claudia.getByTestId('alarm.end.told').fill('Karin Tobler');
    await claudia.getByTestId('alarm.end.yes').click();
    await expect(claudia.getByTestId('alarm.ended.missing')).toHaveText('1 erwachsene Person und 1 Besuch fehlen');
    const still = claudia.getByTestId('alarm.still');
    await expect(still).toHaveCount(2);
    await shot('UJ-09.E91', 'AssemblyPoint', claudia);
    await expect(claudia.getByTestId('missing.card')).toHaveCount(0);

    // Karin learns the numbers and says *Gefunden* for both; the log keeps it.
    await karin.goto('/notifications');
    await expect(karin.getByTestId('shell.main')).toContainText(
      'Übung in Lernwil beendet: 1 erwachsene Person und 1 Besuch fehlen.',
    );
    await expect(karin.getByTestId('missing.card')).toHaveCount(0);
    await openEnded(karin, id);
    await expect(karin.getByTestId('alarm.case')).toHaveCount(0);
    for (const name of ['Simon Hunziker', 'Sara W.'])
      await karin.getByTestId('alarm.still').filter({ hasText: name }).getByTestId('alarm.found').click();
    await expect(karin.getByTestId('alarm.still')).toHaveCount(0);
    await karin.goto(`/attendance/alarms/${id}`);
    const missed = karin.getByTestId('alarm.log.missed');
    await expect(missed).toContainText('Simon Hunziker');
    await expect(missed).toContainText('Sara W.');
    await expect(missed).toContainText('gefunden');
    expect((await readAlarm(karin, server, id)).evacuation!.unanswered).toBe(0);
  });
});

const openEnded = async (page: Page, id: string): Promise<void> => {
  await page.goto(`/attendance/assembly/${id}`);
  await expect(page.getByTestId('alarm.ended')).toBeVisible();
};
