import { expect, test } from '../../fixtures';
import { JONAS, coachWorld } from '../../fixtures/coach';

// UJ-17.S23: the workload bands (slice 2C.1, feature epochs, boards SettingsSchool and CoachPlans). The
// school admin sets band 1 to 15–18; the lowest value is the new minimum, the coach chooses among the three
// bands, and Jonas Flury's plan of 15.5 WS no longer shows the minimum warning while it keeps its band 16–18.

test.describe('UJ-17 the workload bands and the coach', () => {
  test('Minimum 15 WS: the coach’s three bands follow, a plan of 15.5 WS is no longer below the minimum @UJ-17.S23', async ({
    server,
    mail,
    newPage,
    shot,
  }) => {
    const w = await coachWorld(server, mail, newPage, { jonasTenths: 155 });
    const jonas = w.lukas
      .getByTestId('coach.row')
      .filter({ has: w.lukas.getByTestId('coach.row.name').getByText(JONAS.name, { exact: true }) });
    await w.lukas.goto('/coachees');
    await expect(jonas.getByTestId('coach.row.low')).toHaveText('unter dem Minimum');
    await jonas.click();
    await expect(w.lukas.getByTestId('coach.band')).toHaveText(['16–18', '22–24', '28']);
    await expect(w.lukas.getByTestId('coach.hint.text')).toHaveText(
      '15,5 Wochenstunden, 0,5 unter dem Minimum (16 WS).',
    );
    await expect(w.lukas.getByTestId('coach.confirm')).toHaveText('Trotzdem bestätigen');

    // The school admin edits band 1 to 15–18; band 3 is a fixed value.
    await w.office.goto('/settings');
    const card = w.office.getByTestId('settings.bands');
    const level = card
      .getByTestId('settings.bands.level')
      .filter({ has: w.office.getByTestId('settings.bands.name').getByText('Orientierungsschule', { exact: true }) });
    await level.getByTestId('settings.bands.edit').click();
    const band = card.getByTestId('settings.bands.band');
    await band.nth(0).getByTestId('settings.bands.from').fill('15');
    await card.getByTestId('settings.bands.save').click();
    await expect(level.getByTestId('settings.bands.range')).toHaveText('15–18 · 22–24 · 28');
    await expect(level.getByTestId('settings.bands.min')).toHaveText('Minimum 15 WS');
    // The other levels keep the defaults.
    await expect(
      card
        .getByTestId('settings.bands.level')
        .filter({ has: w.office.getByTestId('settings.bands.name').getByText('Primarschule', { exact: true }) })
        .getByTestId('settings.bands.range'),
    ).toHaveText('16–18 · 22–24 · 28');
    await shot('UJ-17.S23', 'SettingsSchool', w.office);

    // The coach's open plan follows live: the three bands, no minimum warning, the plan keeps its band.
    await expect(w.lukas.getByTestId('coach.band')).toHaveText(['15–18', '22–24', '28']);
    await expect(w.lukas.getByTestId('coach.hint.text')).toHaveText('15,5 Wochenstunden, 0,5 unter dem Ziel.');
    await expect(w.lukas.getByTestId('coach.confirm')).toHaveText('Plan bestätigen');
    await expect(w.lukas.getByTestId('coach.reason')).toHaveCount(0);
    await expect(jonas.getByTestId('coach.row.low')).toHaveCount(0);
    await expect(jonas.getByTestId('coach.row.ws')).toHaveText('15,5 WS · Ziel 16–18');
    await shot('UJ-17.S23', 'CoachPlans', w.lukas);
  });
});
