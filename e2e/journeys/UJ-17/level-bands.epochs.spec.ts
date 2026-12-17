import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import {
  BANDS_DAY,
  DEFAULTS,
  DEFAULT_PAIRS,
  LEVELS,
  type BandsWorld,
  MITTEL_BANDS,
  MITTEL_TEXT,
  bandAudit,
  bandsWorld,
  planOf,
  levelId,
  saveRefusal,
  stored,
} from '../../fixtures/level-bands';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-17.S83, E64: the workload bands of each level (slice 2D.25, feature epochs, boards SettingsSchool and CoachPlans;
// REQ-CUST-ACAD-048, ADR-27). The levels are those of UJ-17.S71; Leo Keller and Mael Wyss (*Mittelstufe*, Lukas Meier's
// coachees) and Nora Keller (*Oberstufe*) hold a plan of Epoch 2 on 22–24. The day is 2026-10-06. Nobody is notified of a
// change of the bands: the lists of Leo's mother, Mael's mother and Lukas Meier stay as they were.

const SANDRA = 'sandra@example.ch';
const mittelRow = (card: ReturnType<Page['getByTestId']>, page: Page) =>
  card
    .getByTestId('settings.bands.level')
    .filter({ has: page.getByTestId('settings.bands.name').getByText('Mittelstufe', { exact: true }) });

/** The coachee's row in the list of the coach. */
const row = (page: Page, name: string) =>
  page.getByTestId('coach.row').filter({ has: page.getByTestId('coach.row.name').getByText(name, { exact: true }) });

/** The way back to the list on a phone, where the plan is a view of its own. */
async function backToList(page: Page): Promise<void> {
  const back = page.getByTestId('coach.back');
  if (await back.isVisible()) await back.click();
}

interface World {
  lukas: Page;
  mirjam: Page;
  sandra: Page;
  /** The students and epochs of the set-up. */
  world: BandsWorld;
  /** The notice lists of Mirjam, Sandra and Lukas before the step. */
  before: string[][];
}

/** The levels and plans, Lukas Meier signed in, Leo's mother and Mael's father with their lists read. */
async function setUp(fx: {
  page: Page;
  server: Parameters<typeof withRpc>[1];
  mail: Parameters<typeof signInByLink>[2];
  newPage: () => Promise<Page>;
  mittel: boolean;
}): Promise<World> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(BANDS_DAY);
  await server.quiesce();
  await useSession(page, 'karin');
  const world = await withRpc(page, server, (admin) =>
    bandsWorld(admin, { plans: true, mittel: fx.mittel, mael: false }),
  );
  await server.quiesce();
  const [lukas, mirjam, sandra] = await Promise.all([newPage(), newPage(), newPage()]);
  await Promise.all([
    useSession(lukas, 'lukas'),
    signInByLink(mirjam, server, mail, seed.people.mirjam.email),
    signInByLink(sandra, server, mail, SANDRA),
  ]);
  await server.quiesce();
  const before = [await noticeList(mirjam), await noticeList(sandra), await noticeList(lukas)];
  return { lukas, mirjam, sandra, before, world };
}

/** Nobody was told: the lists of the three persons are as they were. */
async function expectNobodyTold(w: World): Promise<void> {
  expect(await noticeList(w.mirjam)).toEqual(w.before[0]);
  expect(await noticeList(w.sandra)).toEqual(w.before[1]);
  expect(await noticeList(w.lukas)).toEqual(w.before[2]);
}

test.describe('UJ-17 the workload bands of each level', () => {
  test('UP-09 sets 16–18 and 20–22 for Mittelstufe and removes band 3: the other levels keep the defaults, Lukas’s choice follows live, no plan changes, nobody is told @UJ-17.S83 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage, mittel: false });
    const { lukas } = w;
    // UP-04 has Coachees open with Leo: the choice offers the three defaults, his plan holds 22–24.
    await lukas.goto('/coachees');
    await row(lukas, 'Leo Keller').click();
    await expect(lukas.getByTestId('coach.band')).toHaveText(['16–18', '22–24', '28']);
    await expect(lukas.getByTestId('coach.band').nth(1)).toHaveAttribute('aria-pressed', 'true');

    // UP-09 opens Wochenstunden in the settings: every level shows the defaults.
    await page.goto('/settings');
    const card = page.getByTestId('settings.bands');
    await expect(card.getByTestId('settings.bands.name')).toHaveText(LEVELS);
    await expect(card.getByTestId('settings.bands.range')).toHaveText(LEVELS.map(() => DEFAULTS));
    await expect(card.getByTestId('settings.bands.min')).toHaveText(LEVELS.map(() => 'Minimum 16 WS'));
    await shot('UJ-17.S83', 'SettingsSchool');

    // She picks Mittelstufe, sets band 1 to 16–18 and band 2 to 20–22, removes band 3 and saves.
    const mittel = mittelRow(card, page);
    await mittel.getByTestId('settings.bands.edit').click();
    const band = card.getByTestId('settings.bands.band');
    await expect(band).toHaveCount(3);
    await band.nth(0).getByTestId('settings.bands.from').fill('16');
    await band.nth(0).getByTestId('settings.bands.to').fill('18');
    await band.nth(1).getByTestId('settings.bands.from').fill('20');
    await band.nth(1).getByTestId('settings.bands.to').fill('22');
    await band.nth(2).getByTestId('settings.bands.remove').click();
    await expect(band).toHaveCount(2);
    await shot('UJ-17.S83', 'SettingsSchool');
    await card.getByTestId('settings.bands.save').click();

    await expect(card.getByTestId('settings.bands.saved')).toContainText('Gespeichert');
    await expect(card.getByTestId('settings.bands.band')).toHaveCount(0);
    await expect(mittel.getByTestId('settings.bands.range')).toHaveText(MITTEL_TEXT);
    await expect(mittel.getByTestId('settings.bands.min')).toHaveText('Minimum 16 WS');
    await expect(card.getByTestId('settings.bands.range')).toHaveText(
      LEVELS.map((name) => (name === 'Mittelstufe' ? MITTEL_TEXT : DEFAULTS)),
    );
    expect(await bandAudit(page, server)).toEqual([`${stored(DEFAULT_PAIRS)} → ${stored(MITTEL_BANDS)}`]);
    await shot('UJ-17.S83', 'SettingsSchool');

    // Live in the coach's open choice for Leo and for Mael; their plans keep 22–24, which is no band of Mittelstufe any more.
    await expect(lukas.getByTestId('coach.band')).toHaveText(['16–18', '20–22']);
    for (const i of [0, 1])
      await expect(lukas.getByTestId('coach.band').nth(i)).toHaveAttribute('aria-pressed', 'false');
    await shot('UJ-17.S83', 'CoachPlans', lukas);
    await backToList(lukas);
    await row(lukas, 'Mael Wyss').click();
    await expect(lukas.getByTestId('coach.band')).toHaveText(['16–18', '20–22']);
    for (const i of [0, 1])
      await expect(lukas.getByTestId('coach.band').nth(i)).toHaveAttribute('aria-pressed', 'false');
    await withRpc(lukas, server, async (rpc) => {
      for (const student of [w.world.leo, w.world.mael]) {
        expect(await planOf(rpc, student, w.world.epoch2)).toEqual({
          target: '220-240',
          individual: false,
          minimum: 160,
          bands: ['160-180', '200-220'],
        });
      }
    });

    // Nobody is told.
    await expectNobodyTold(w);
  });

  test('24–22 for Oberstufe is refused; an empty list returns Mittelstufe to the defaults with the hint; the secretary and UP-04 are refused through the raw RPC @UJ-17.E64', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const w = await setUp({ page, server, mail, newPage, mittel: true });
    await page.goto('/settings');
    const card = page.getByTestId('settings.bands');
    const rowOf = (name: string) =>
      card
        .getByTestId('settings.bands.level')
        .filter({ has: page.getByTestId('settings.bands.name').getByText(name, { exact: true }) });
    await expect(mittelRow(card, page).getByTestId('settings.bands.range')).toHaveText(MITTEL_TEXT);
    expect(await bandAudit(page, server)).toHaveLength(1);

    // Oberstufe band 1 as 24–22: the message next to the fields, nothing saved.
    await rowOf('Oberstufe').getByTestId('settings.bands.edit').click();
    const band = card.getByTestId('settings.bands.band');
    await band.nth(0).getByTestId('settings.bands.from').fill('24');
    await band.nth(0).getByTestId('settings.bands.to').fill('22');
    await card.getByTestId('settings.bands.save').click();
    await expect(band.nth(0).getByTestId('settings.bands.error')).toHaveText(
      'Von muss grösser als 0 und höchstens bis sein.',
    );
    await expect(card.getByTestId('settings.bands.saved')).toHaveText('');
    await shot('UJ-17.E64', 'SettingsSchool');
    await card.getByTestId('settings.bands.cancel').click();
    await expect(rowOf('Oberstufe').getByTestId('settings.bands.range')).toHaveText(DEFAULTS);
    expect(await bandAudit(page, server)).toHaveLength(1);
    // The server refuses it too, with the same code a raw call gets.
    const oberstufe = await withRpc(page, server, (rpc) => levelId(rpc, 'Oberstufe'));
    expect(
      await withRpc(page, server, (rpc) =>
        saveRefusal(rpc, oberstufe, [
          [240, 220],
          [220, 240],
        ]),
      ),
    ).toBe('3:band');

    // All bands of Mittelstufe removed and saved: the hint, one more audit row, the defaults again.
    await mittelRow(card, page).getByTestId('settings.bands.edit').click();
    await expect(band).toHaveCount(2);
    await band.nth(1).getByTestId('settings.bands.remove').click();
    await band.nth(0).getByTestId('settings.bands.remove').click();
    await expect(band).toHaveCount(0);
    await expect(card.getByTestId('settings.bands.empty')).toHaveText(
      'Ohne Bereiche gelten die Vorgaben 16–18 · 22–24 · 28.',
    );
    await card.getByTestId('settings.bands.save').click();
    await expect(card.getByTestId('settings.bands.hint')).toHaveText(
      'Ohne eigene Bereiche gelten die Vorgaben 16–18 · 22–24 · 28.',
    );
    await expect(mittelRow(card, page).getByTestId('settings.bands.range')).toHaveText(DEFAULTS);
    expect(await bandAudit(page, server)).toEqual([
      `${stored(DEFAULT_PAIRS)} → ${stored(MITTEL_BANDS)}`,
      `${stored(MITTEL_BANDS)} → ${stored(DEFAULT_PAIRS)}`,
    ]);
    await shot('UJ-17.E64', 'SettingsSchool');

    // The secretary and UP-04 call SaveLevelWorkloadBands through the raw RPC: PERMISSION_DENIED; nothing changes.
    const andrea = await newPage();
    await useSession(andrea, 'andrea');
    const mittel = await withRpc(page, server, (rpc) => levelId(rpc, 'Mittelstufe'));
    for (const who of [andrea, w.lukas]) {
      expect(await withRpc(who, server, (rpc) => saveRefusal(rpc, mittel, [[100, 120]]))).toMatch(/^7:/);
    }
    expect(await bandAudit(page, server)).toHaveLength(2);
    await page.reload();
    await expect(mittelRow(card, page).getByTestId('settings.bands.range')).toHaveText(DEFAULTS);

    // Nobody is told.
    await expectNobodyTold(w);
  });
});
