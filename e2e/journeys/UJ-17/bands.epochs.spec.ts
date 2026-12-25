import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-17.E26: the workload bands of a level in the school settings (slices 2A.1 and 2D.25, board SettingsSchool). They are
// shown only with the epochs feature; the project alone-epochs runs this test with SCHULKERN_FEATURES=epochs. Every level
// starts with the defaults (seed.lists.workloadBands, in tenths of a WS).

/** A value in tenths as the page shows it: "16", "15,5". */
const ws = (tenths: number) => (tenths % 10 ? `${Math.trunc(tenths / 10)},${tenths % 10}` : String(tenths / 10));
const bands = seed.lists.workloadBands;
const shown = bands.map(({ from, to }) => (from === to ? ws(from) : `${ws(from)}–${ws(to)}`)).join(' · ');
const LEVEL = 'Orientierungsschule';

test.describe('UJ-17 the workload bands', () => {
  test('a band whose Von is above its Bis is not saved; the other bands keep their input @UJ-17.E26', async ({
    page,
    shot,
  }) => {
    await useSession(page, 'karin');
    await page.getByTestId('shell.nav.settings').click();
    await expect(page).toHaveURL('/settings');
    const card = page.getByTestId('settings.bands');
    const level = card
      .getByTestId('settings.bands.level')
      .filter({ has: page.getByTestId('settings.bands.name').getByText(LEVEL, { exact: true }) });
    await expect(level.getByTestId('settings.bands.range')).toHaveText(shown);
    await expect(level.getByTestId('settings.bands.min')).toHaveText(`Minimum ${ws(bands[0]!.from)} WS`);
    // The name stands beside the hours or above them, and never over them, on the phone too (#507).
    const wide = page.viewportSize()!;
    for (const width of [320, 390, wide.width]) {
      await page.setViewportSize({ width, height: wide.height });
      const over = await card.getByTestId('settings.bands.level').evaluateAll((rows) =>
        rows.flatMap((row) => {
          const parts = [...row.children].map((part) => {
            const text = document.createRange();
            text.selectNodeContents(part);
            return { text: part.textContent, box: text.getBoundingClientRect() };
          });
          return parts.flatMap((a, i) =>
            parts
              .slice(i + 1)
              .filter(
                (b) =>
                  a.box.right > b.box.left + 1 &&
                  b.box.right > a.box.left + 1 &&
                  a.box.bottom > b.box.top + 1 &&
                  b.box.bottom > a.box.top + 1,
              )
              .map((b) => `${a.text?.trim()} / ${b.text?.trim()}`),
          );
        }),
      );
      expect(over, `texts over each other at ${width} px`).toEqual([]);
    }

    await level.getByTestId('settings.bands.edit').click();
    const band = card.getByTestId('settings.bands.band');
    await expect(band).toHaveCount(3);
    // Band 1 gets a new lowest value, band 2 is entered the wrong way round.
    await band.nth(0).getByTestId('settings.bands.from').fill('15');
    await band.nth(1).getByTestId('settings.bands.from').fill('24');
    await band.nth(1).getByTestId('settings.bands.to').fill('22');
    await card.getByTestId('settings.bands.save').click();

    await expect(band.nth(1).getByTestId('settings.bands.error')).toHaveText(
      'Von muss grösser als 0 und höchstens bis sein.',
    );
    await expect(card.getByTestId('settings.bands.error')).toHaveCount(1);
    await expect(band.nth(1).getByTestId('settings.bands.from')).toHaveAttribute('aria-invalid', 'true');
    // The other bands keep their input.
    await expect(band.nth(0).getByTestId('settings.bands.from')).toHaveValue('15');
    await expect(band.nth(0).getByTestId('settings.bands.to')).toHaveValue(ws(bands[0]!.to));
    await expect(band.nth(2).getByTestId('settings.bands.from')).toHaveValue(ws(bands[2]!.from));
    await expect(card.getByTestId('settings.bands.saved')).toHaveText('');
    await shot('UJ-17.E26', 'SettingsSchool');

    // Not saved: after Abbrechen the card shows the bands as before, also after a reload.
    await card.getByTestId('settings.bands.cancel').click();
    await expect(level.getByTestId('settings.bands.range')).toHaveText(shown);
    await page.reload();
    await expect(level.getByTestId('settings.bands.range')).toHaveText(shown);
  });
});
