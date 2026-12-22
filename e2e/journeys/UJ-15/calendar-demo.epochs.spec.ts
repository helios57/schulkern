import { expect, test } from '../../fixtures';
import { downloadedFile, parseIcs } from '../../fixtures/calendar';

// UJ-15.E67: a visitor of the demo asks for the calendar link of Nora, whose account she shares with every other visitor (feature
// epochs, board MyWeek; REQ-TECH-QA-012, REQ-CUST-COMM-009).

test.describe('UJ-15 the calendar on the demo', () => {
  test.use({ demo: true });

  test('Kalender abonnieren says why there is no link, nothing is stored, and the .ics file downloads @UJ-15.E67', async ({
    page,
    shot,
  }) => {
    await page.goto('/demo');
    await page.getByTestId('auth.demo.pick-UP-03').click();
    await expect(page.getByTestId('shell.demo.marker')).toHaveText('Demo');
    await expect(page.getByTestId('cal')).toHaveAttribute('data-kind', 'student');
    await expect(page.getByTestId('cal.demo')).toHaveCount(0);
    await page.getByTestId('cal.subscribe').click();
    await expect(page.getByTestId('cal.demo')).toHaveText(
      'In der Demo teilen alle Besucher dasselbe Konto, darum gibt es hier keinen Abo-Link. Die .ics-Datei kannst du herunterladen.',
    );
    await expect(page.getByTestId('cal.link')).toHaveCount(0);
    await expect(page.getByTestId('cal.failed')).toHaveCount(0);
    await shot('UJ-15.E67', 'MyWeek');

    // Her confirmed modules are in the one-time file.
    expect(parseIcs(await downloadedFile(page)).events.length).toBeGreaterThan(0);

    // Nothing was stored: after a reload there is still no link.
    await page.reload();
    await expect(page.getByTestId('cal.subscribe')).toBeVisible();
    await expect(page.getByTestId('cal.active')).toHaveCount(0);
  });
});
