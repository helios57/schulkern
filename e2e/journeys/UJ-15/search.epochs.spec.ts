import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, keysOn, noraWithHerPlan, requestPlaces, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { clickIfNarrow } from '../../fixtures/viewport';

// UJ-15.S5, S6, S7, S8, S44, E8: the search list of a student (slice 2B.2, feature epochs, board Browse).
// Nora (UP-03) holds the plan of UJ-02's fixture table, 13 picks and 19 WS; her free windows are Mon W5,
// Tue W3 and Thu W3. The released Epoch 2 offerings are written through the domain services by the school
// admin (fixtures/planner.ts): 23 in all. The day is the journey's, 2026-10-06. The page lists all matches
// on one page; the text and the filters live in the address.

const FREE_FIT = ' · passend zu deinen freien Zeitfenstern';

/** The cards of the list by the module title and group. */
const titles = (page: Page) => page.getByTestId('browse.card.title');

/** The card of an offering by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('browse.card')
    .filter({ has: page.getByTestId('browse.card.title').getByText(title, { exact: true }) });

/** Writes the world, lets Nora hold her plan and opens her search list. */
async function openSearch(
  fx: {
    page: Page;
    server: Parameters<typeof noraWithHerPlan>[2];
    mail: Parameters<typeof noraWithHerPlan>[3];
    newPage: () => Promise<Page>;
  },
  before?: (world: Awaited<ReturnType<typeof searchWorld>>) => Promise<void>,
): Promise<void> {
  const { page, server, mail, newPage } = fx;
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const world = await searchWorld(admin).finally(() => admin.close());
  if (before) await before(world);
  await noraWithHerPlan(office, page, server, mail, world);
  await page.getByTestId('shell.nav.plan').click();
  await page.getByTestId('plan.nav.search').click();
  await expect(page).toHaveURL(/\/plan\/search/);
  await expect(page.getByTestId('browse.count')).toBeVisible();
}

/** Opens one of the filters and picks an option by its name. */
async function choose(page: Page, filter: 'subject' | 'day' | 'kind', option: string): Promise<void> {
  await page.getByTestId(`browse.chip.${filter}`).click();
  await page.getByTestId('browse.panel').getByRole('button', { name: option, exact: true }).click();
}

/** Scrolls the page to the middle and to the end: the stand card (and the bar) intersects no visible row. */
async function clearOfRows(page: Page, stand: string, rows: string, bar?: string): Promise<void> {
  const main = page.locator('.sk-main');
  for (const at of [0.5, 1]) {
    await main.evaluate((el, f) => el.scrollTo(0, el.scrollHeight * f), at);
    const covers = [page.getByTestId(stand), ...(bar ? [page.getByTestId(bar)] : [])];
    for (const cover of covers) {
      const c = (await cover.boundingBox())!;
      for (const row of await page.getByTestId(rows).all()) {
        const r = await row.boundingBox();
        if (!r) continue;
        const apart = c.y + c.height <= r.y + 1 || r.y + r.height <= c.y + 1;
        expect(apart, `${stand} ${JSON.stringify(c)} over a ${rows} ${JSON.stringify(r)} at ${at}`).toBe(true);
      }
    }
  }
}

test.describe('UJ-15 search list', () => {
  test('text search over module, subject and teacher; one action per card; subject colours; all matches on one page @UJ-15.S5 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage });
    // With the filter off every released offering is listed on one page, without paging.
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.count')).toHaveText('23 Module');
    await expect(page.getByTestId('browse.card')).toHaveCount(23);

    const q = page.getByTestId('browse.q');
    await q.fill('holz');
    await expect(titles(page)).toHaveText(['Holzwerkstatt II']);
    const holz = card(page, 'Holzwerkstatt II');
    await expect(holz.getByTestId('browse.card.subject')).toHaveText('Werken');
    await expect(holz.getByTestId('browse.card.subject')).toHaveAttribute('data-colour', '2');
    await expect(holz.getByTestId('browse.card.kind')).toHaveText('Treffpunkt');
    await expect(holz.getByTestId('browse.card.ws')).toHaveText('2 WS');
    await expect(holz.getByTestId('browse.card.when')).toHaveText('Di 13:30–15:45');
    await expect(holz.getByTestId('browse.card.teacher')).toHaveText('Lukas Meier');
    await expect(holz.getByTestId('browse.card.places')).toHaveText('1 von 12 Plätzen angefragt');
    // Enrolled: the state with Entfernen, no other action.
    await expect(holz.getByTestId('browse.card.state')).toHaveText('Platz angefragt');
    await expect(holz.getByTestId('browse.card.remove')).toHaveCount(1);
    await expect(holz.getByTestId('browse.card.act')).toHaveCount(0);
    await shot('UJ-15.S5', 'Browse');

    await q.fill('musik');
    await expect(titles(page)).toHaveText(['Chor']);
    await expect(card(page, 'Chor').getByTestId('browse.card.subject')).toHaveText('Musik');
    await expect(card(page, 'Chor').getByTestId('browse.card.subject')).not.toHaveAttribute('data-colour');

    await q.fill('meier');
    await expect(titles(page)).toHaveText([
      'Mathematik: Prozentrechnen',
      'Lernzeit',
      'Holzwerkstatt II',
      'Geometrie: Dreiecke',
      'Klassenrat',
    ]);
    const mathe = card(page, 'Mathematik: Prozentrechnen');
    await expect(mathe.getByTestId('browse.card.subject')).toHaveAttribute('data-colour', '8');
    await expect(mathe.getByTestId('browse.card.state')).toHaveText('Eingeschrieben');
    await expect(mathe.getByTestId('browse.card.remove')).toHaveCount(1);
    await expect(mathe.getByTestId('browse.card.act')).toHaveCount(0);

    // A module without a subject is neutral; its card has exactly one action.
    await q.fill('café');
    await expect(titles(page)).toHaveText(['Lesecafé']);
    const cafe = card(page, 'Lesecafé');
    await expect(cafe.getByTestId('browse.card.subject')).toHaveText('ohne Fach');
    await expect(cafe.getByTestId('browse.card.subject')).not.toHaveAttribute('data-colour');
    await expect(cafe.getByTestId('browse.card.act')).toHaveCount(1);
    await expect(cafe.getByTestId('browse.card.remove')).toHaveCount(0);

    // Einschreiben and Platz anfragen (a limited offering) in a free window.
    await q.fill('lesetagebuch');
    await expect(card(page, 'Lesetagebuch').getByTestId('browse.card.act')).toHaveText('Einschreiben');
    await expect(card(page, 'Lesetagebuch').getByTestId('browse.card.when')).toHaveText('Ohne feste Zeit');
    await q.fill('handarbeit');
    await expect(card(page, 'Handarbeit').getByTestId('browse.card.act')).toHaveText('Platz anfragen');
    expect(new URL(page.url()).searchParams.get('q')).toBe('handarbeit');
  });

  test('weekday and time on every offering of the planner and the list, the weekday filter, a stand card and a plan bar that cover nothing @UJ-15.S44 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    const WEDNESDAY = 3;
    const timed = /^(Mo|Di|Mi|Do|Fr) \d\d:\d\d–\d\d:\d\d$/;
    await openSearch({ page, server, mail, newPage });
    await page.getByTestId('browse.chip.free').click();
    const all = 23;
    await expect(page.getByTestId('browse.card')).toHaveCount(all);

    // Every card names its weekday and window; only the offering without a fixed time says so.
    const whens = await page.getByTestId('browse.card.when').allTextContents();
    expect(whens.filter((w) => timed.test(w))).toHaveLength(all - 1);
    expect(whens.filter((w) => w === 'Ohne feste Zeit')).toHaveLength(1);

    // All filter chips are in sight, none scrolls away sideways.
    const width = page.viewportSize()!.width;
    for (const chip of ['subject', 'day', 'kind', 'free', 'places']) {
      const box = (await page.getByTestId(`browse.chip.${chip}`).boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(0);
      expect(box.x + box.width).toBeLessThanOrEqual(width);
    }

    // Tag: Mi leaves the Wednesday offerings only.
    await expect(page.getByTestId('browse.count')).toHaveText(`${all} Module`);
    const holz = card(page, 'Holzwerkstatt II');
    await expect(holz.getByTestId('browse.card.when')).toHaveText('Di 13:30–15:45');
    await choose(page, 'day', 'Mi');
    const world = keysOn(WEDNESDAY);
    await expect(page.getByTestId('browse.card')).toHaveCount(world.length);
    await expect(page.getByTestId('browse.count')).toHaveText(`${world.length} von ${all} Modulen`);
    expect(world.length).toBeLessThan(all);
    for (const when of await page.getByTestId('browse.card.when').allTextContents()) {
      expect(when).toMatch(/^Mi \d\d:\d\d–\d\d:\d\d$/);
    }
    await shot('UJ-15.S44', 'Browse');

    // The search list: the stand card with the deadline and every control stay clear of the cards.
    await clearOfRows(page, 'browse.stand', 'browse.card');

    // The planner: the day tabs name the weekdays, Tuesday shows the real time of Holzwerkstatt II.
    await page.getByTestId('browse.nav.week').click();
    await expect(page).toHaveURL(/\/plan(\?|$)/);
    const tabs = page.getByTestId('plan.day');
    if ((page.viewportSize()?.width ?? 1280) < 900) {
      await expect(tabs).toHaveText([/^\s*Mo /, /^\s*Di /, /^\s*Mi /, /^\s*Do /, /^\s*Fr /]);
      await tabs.nth(1).click();
    }
    const holzRow = page
      .locator('[data-e2e="plan.cell"][data-day="2"] [data-e2e="plan.option"]')
      .filter({ hasText: 'Holzwerkstatt II' });
    await expect(holzRow.getByTestId('plan.option.when')).toHaveText('Di 13:30–15:45');
    const wednesdayTab = tabs.nth(WEDNESDAY - 1);
    await clickIfNarrow(wednesdayTab);
    const wednesday = page.locator(`[data-e2e="plan.cell"][data-day="${WEDNESDAY}"]`);
    const optionWhens = wednesday.getByTestId('plan.option.when');
    await expect(optionWhens).toHaveCount(world.length);
    for (const when of await optionWhens.allTextContents()) {
      expect(when).toMatch(/^Mi \d\d:\d\d–\d\d:\d\d$/);
    }
    await shot('UJ-15.S44', 'Planner');

    // The stand card and the plan bar scroll with the page: they cover no row and no control.
    await clearOfRows(page, 'plan.stand', 'plan.option', 'plan.actions');
    const bar = page.getByTestId('plan.actions');
    const box = async (l: typeof bar) => (await l.boundingBox())!;
    const main = page.locator('.sk-main');
    await main.evaluate((el) => el.scrollTo(0, 0));
    const top = await box(bar);
    await main.evaluate((el) => el.scrollTo(0, el.scrollHeight));
    const end = await box(bar);
    expect(top.y - end.y).toBeGreaterThan(0);
    const l = await box(page.getByTestId('plan.nofixed'));
    expect(end.y + end.height).toBeLessThanOrEqual(l.y + 1);
  });

  test('filters by subject, weekday and kind narrow the list and the count; Ohne feste Zeit; the state stays in the address and on return; Filter zurücksetzen @UJ-15.S6', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage });
    await page.getByTestId('browse.chip.free').click();

    await choose(page, 'subject', 'Mathematik');
    await expect(page.getByTestId('browse.chip.subject')).toHaveText('Fach: Mathematik');
    await expect(titles(page)).toHaveText([
      'Mathematik: Prozentrechnen',
      'Mathematik: Gleichungen',
      'Geometrie: Dreiecke',
    ]);
    await expect(page.getByTestId('browse.count')).toHaveText('3 von 23 Modulen');
    await choose(page, 'day', 'Mo');
    await expect(page.getByTestId('browse.chip.day')).toHaveText('Tag: Mo');
    await expect(page.getByTestId('browse.count')).toHaveText('2 von 23 Modulen');
    await choose(page, 'kind', 'Treffpunkt mit Aufträgen');
    await expect(page.getByTestId('browse.chip.kind')).toHaveText('Art: Treffpunkt mit Aufträgen');
    await expect(titles(page)).toHaveText(['Mathematik: Prozentrechnen', 'Mathematik: Gleichungen']);
    await expect(page.getByTestId('browse.count')).toHaveText('2 von 23 Modulen');
    await shot('UJ-15.S6', 'Browse');

    // The way to the planner and back keeps the filters.
    await page.getByTestId('browse.nav.week').click();
    await expect(page).toHaveURL('/plan');
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.chip.subject')).toHaveText('Fach: Mathematik');
    await expect(page.getByTestId('browse.chip.kind')).toHaveText('Art: Treffpunkt mit Aufträgen');
    await expect(titles(page)).toHaveText(['Mathematik: Prozentrechnen', 'Mathematik: Gleichungen']);
    const address = new URL(page.url()).searchParams;
    expect([address.get('subject'), address.get('day'), address.get('kind'), address.get('free')]).toEqual([
      'Mathematik',
      '1',
      '2',
      '0',
    ]);

    // Ohne feste Zeit alone lists Lesetagebuch.
    await choose(page, 'subject', 'Alle');
    await choose(page, 'kind', 'Alle');
    await choose(page, 'day', 'Ohne feste Zeit');
    await expect(titles(page)).toHaveText(['Lesetagebuch']);
    await expect(page.getByTestId('browse.count')).toHaveText('1 von 23 Modulen');

    // No match: the empty state; Filter zurücksetzen restores the default (free windows on).
    await choose(page, 'subject', 'Mathematik');
    await expect(page.getByTestId('browse.empty')).toBeVisible();
    await page.getByTestId('browse.reset').click();
    await expect(page.getByTestId('browse.empty')).toHaveCount(0);
    await expect(page.getByTestId('browse.chip.subject')).toHaveText('Fach');
    await expect(page.getByTestId('browse.chip.day')).toHaveText('Tag');
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('browse.count')).toHaveText(`6 von 23 Modulen${FREE_FIT}`);
    expect(new URL(page.url()).search).toBe('');
  });

  test('Nur freie Zeitfenster: on lists only the free windows and offerings without a time; off marks the clashing ones @UJ-15.S7', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage });
    // On, the default: Mon W5, Tue W3 and what has no fixed time; nothing in an occupied window.
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'true');
    await expect(titles(page)).toHaveText([
      'Bewegung und Entspannung',
      'Mathematik: Gleichungen',
      'Geografie: Alpen · G2',
      'Handarbeit',
      'Lernzeit',
      'Lesetagebuch',
    ]);
    await expect(page.getByTestId('browse.count')).toHaveText(`6 von 23 Modulen${FREE_FIT}`);
    await expect(page.getByTestId('browse.card.clash')).toHaveCount(0);
    await shot('UJ-15.S7', 'Browse');

    // Off: every released offering, the others marked with the module that holds the window.
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.card')).toHaveCount(23);
    await expect(page.getByTestId('browse.count')).toHaveText('23 Module');
    await expect(card(page, 'Sport: Ballspiele').getByTestId('browse.card.clash')).toHaveText(
      'Zeitfenster schon belegt: Mathematik: Prozentrechnen',
    );
    await expect(card(page, 'Kochen').getByTestId('browse.card.clash')).toHaveText(
      'Zeitfenster schon belegt: Geschichte: Entdeckungen',
    );
    await expect(card(page, 'Bewegung und Entspannung').getByTestId('browse.card.clash')).toHaveCount(0);
    // An offering the plan holds is not marked as clashing with itself.
    await expect(card(page, 'Chor').getByTestId('browse.card.clash')).toHaveCount(0);
    await shot('UJ-15.S7', 'Browse');
  });

  test('Noch Plätze frei hides the offering whose places are taken; Kochen and offerings without a maximum stay @UJ-15.S8', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage }, (world) => requestPlaces(newPage, server, mail, world));
    await page.getByTestId('browse.chip.free').click();
    await expect(card(page, 'Robotik-Labor').getByTestId('browse.card.places')).toHaveText('11 Anfragen für 8 Plätze');
    await expect(card(page, 'Kochen').getByTestId('browse.card.places')).toHaveText('5 von 8 Plätzen angefragt');
    await expect(page.getByTestId('browse.card')).toHaveCount(23);

    await page.getByTestId('browse.chip.places').click();
    await expect(page.getByTestId('browse.chip.places')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('browse.card')).toHaveCount(22);
    await expect(card(page, 'Robotik-Labor')).toHaveCount(0);
    await expect(card(page, 'Kochen')).toHaveCount(1);
    await expect(card(page, 'Lesetagebuch')).toHaveCount(1);
    await expect(page.getByTestId('browse.count')).toHaveText('22 von 23 Modulen');
    await shot('UJ-15.S8', 'Browse');
  });

  test('a search without a match says so and offers Filter zurücksetzen; no error @UJ-15.E8', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage });
    await page.getByTestId('browse.q').fill('xyz');
    const empty = page.getByTestId('browse.empty');
    await expect(empty).toContainText('Kein Modul passt zu deiner Suche.');
    await expect(page.getByTestId('browse.card')).toHaveCount(0);
    await expect(page.getByTestId('browse.error')).toHaveCount(0);
    await expect(page.getByTestId('browse.failed')).toHaveCount(0);
    await shot('UJ-15.E8', 'Browse');

    await page.getByTestId('browse.reset').click();
    await expect(page.getByTestId('browse.q')).toHaveValue('');
    await expect(page.getByTestId('browse.card')).toHaveCount(6);
    expect(new URL(page.url()).searchParams.get('q')).toBeNull();
  });

  test('the list keeps its place: text, filters, count and the card she opened survive the way back and a reload @UJ-15.S26', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openSearch({ page, server, mail, newPage });
    await page.getByTestId('browse.q').fill('a');
    await choose(page, 'day', 'Di');
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'false');
    const cards = page.getByTestId('browse.card');
    // The list has settled on the last filter (text «a», Tuesday, free time windows off): 7 of the 23 modules.
    const count = '7 von 23 Modulen';
    const n = 7;
    await expect(page.getByTestId('browse.count')).toHaveText(count);
    await expect(cards).toHaveCount(n);
    const last = cards.nth(n - 1);
    const title = await last.getByTestId('browse.card.title').innerText();
    await last.scrollIntoViewIfNeeded();
    await last.getByTestId('browse.card.info').click();
    await expect(page.getByTestId('info.title')).toHaveText(title);
    await shot('UJ-15.S26', 'OfferingInfo');
    await page.getByTestId('info.back').click();

    // Nothing is reset: the same text, filters and count, and the card she opened is in view again.
    const same = async () => {
      await expect(page.getByTestId('browse.q')).toHaveValue('a');
      await expect(page.getByTestId('browse.chip.day')).toHaveText('Tag: Di');
      await expect(page.getByTestId('browse.chip.free')).toHaveAttribute('aria-pressed', 'false');
      await expect(page.getByTestId('browse.count')).toHaveText(count);
      await expect(cards).toHaveCount(n);
    };
    await same();
    await expect(titles(page).nth(n - 1)).toHaveText(title);
    await expect(cards.nth(n - 1)).toBeInViewport();
    await shot('UJ-15.S26', 'Browse');

    // Search and filters are part of the address, so a reload shows the same list.
    const address = page.url();
    await page.reload();
    await same();
    expect(page.url()).toBe(address);
    await shot('UJ-15.S26', 'Browse');
  });
});
