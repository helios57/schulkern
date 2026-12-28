import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { newestAudit } from '../../fixtures/weekplans';

// UJ-17.S215 (slice 9B.52, #552; feature epochs, board SettingsSchool; REQ-CUST-ACAD-102, -103): the school's own words beside the module overview, with a
// preview, and what it asks for a completion.

test('UJ-17 Karin Tobler shortens the epochs in the explanation and asks for 70 per cent; an unknown placeholder is named @UJ-17.S215 @phone', async ({
  page,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await page.goto('/settings');
  const card = page.getByTestId('settings.overview');
  await expect(card.getByTestId('box.title')).toHaveText('Erklärungen zur Modulabschluss-Übersicht');
  await expect(card.getByTestId('box')).toContainText('Das Schuljahr an der Spiel-Schule wird in Einheiten');
  await expect(card.getByTestId('box')).toContainText('mit mindestens 60 % abgeschlossen');
  await expect(card.getByTestId('settings.overview.percent')).toHaveText('60 %');
  await shot('UJ-17.S215', 'SettingsSchool');

  await card.getByTestId('settings.overview.edit').click();
  const text = card.getByTestId('settings.overview.text');
  const before = await text.inputValue();
  expect(before).toContain('sieben bis acht Wochen');
  const changed = before.replace('sieben bis acht Wochen', '**sechs bis sieben Wochen**');
  await text.fill(`${changed}\n- Fragen beantwortet {Kanton}.`);
  await card.getByTestId('settings.overview.save').click();
  await expect(card.getByTestId('settings.overview.form')).toContainText(
    'Den Platzhalter {Kanton} gibt es nicht. Möglich sind: {Schule}, {Mindestprozent}.',
  );
  await expect(text).toBeFocused();
  await shot('UJ-17.S215', 'SettingsSchool');

  await text.fill(`${changed}\n- Fragen beantwortet die {Schule}.`);
  await card.getByTestId('settings.overview.percent.input').fill('70');
  const preview = card.getByTestId('settings.overview.preview');
  await expect(preview).toContainText('sechs bis sieben Wochen');
  await expect(preview).toContainText('mit mindestens 70 % abgeschlossen');
  await expect(preview.getByRole('listitem')).toHaveText('Fragen beantwortet die Spiel-Schule.');
  await shot('UJ-17.S215', 'SettingsSchool');
  await card.getByTestId('settings.overview.save').click();
  await expect(card.getByTestId('settings.overview.saved')).toHaveText('Gespeichert.');
  await expect(card.getByTestId('box')).toContainText('sechs bis sieben Wochen');
  await expect(card.getByTestId('settings.overview.percent')).toHaveText('70 %');
  await shot('UJ-17.S215', 'SettingsSchool');
  const audit = await newestAudit(page);
  for (const x of ['Modulabschluss-Übersicht', 'sechs bis sieben Wochen', '70 %']) expect(audit).toContain(x);

  // The secretary has settings of her own, but not this one.
  const andrea = await newPage();
  await useSession(andrea, 'andrea');
  await andrea.goto('/settings');
  await expect(andrea.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(andrea.getByTestId('settings.overview')).toHaveCount(0);
});
