import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { useSession } from '../../fixtures/login';
import {
  JOURNEY_DAY,
  noraAccepts,
  noraWithHerPlan,
  openOffering,
  plannerWorld,
  type PlannerWorld,
} from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';

// UJ-14.S2, S20, S21, S24: what a teacher writes about a module and its offering is live on the offering
// page of a student (slice 2B.3, feature epochs, boards ModuleEdit, OfferingEdit and OfferingInfo).
// Lukas Meier (UP-04) teaches Holzwerkstatt II (Tue W4-W5, max. 12), Nora (UP-03) reads the page; the
// offerings are written through the domain services by the school admin (fixtures/planner.ts).

const catalog = CatalogServiceDefinition;

type Fixtures = {
  page: Page;
  server: Parameters<typeof noraAccepts>[2];
  mail: Parameters<typeof noraAccepts>[3];
  newPage: () => Promise<Page>;
  newTab: () => Promise<Page>;
};

/** The card of a module of Lukas's list by its exact title. */
const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

/** Writes the world at the day and lets Nora accept her invitation (with her plan when asked). */
async function start(
  { page, server, mail, newPage }: Fixtures,
  day: string,
  withPlan: boolean,
): Promise<{ world: PlannerWorld; lukas: Page }> {
  await server.clock.set(day);
  await server.quiesce();
  const office = await newPage();
  await useSession(office, 'karin');
  const admin = await rawRpc(office.request, server.url);
  const world = await plannerWorld(admin).finally(() => admin.close());
  if (withPlan) await noraWithHerPlan(office, page, server, mail, world);
  else await noraAccepts(office, page, server, mail);
  const lukas = await newPage();
  await useSession(lukas, 'lukas');
  return { world, lukas };
}

/** Lukas opens the form of his module Holzwerkstatt II. */
async function editModule(lukas: Page): Promise<void> {
  await lukas.getByTestId('shell.nav.modules').click();
  await card(lukas, 'Holzwerkstatt II').getByTestId('modules.card.edit').click();
  await expect(lukas.getByTestId('moduleEdit.title')).toHaveValue('Holzwerkstatt II');
}

/** Lukas opens the form of his released offering of Holzwerkstatt II. */
async function editOffering(lukas: Page): Promise<void> {
  await lukas.getByTestId('shell.nav.modules').click();
  await (await openEpochs(card(lukas, 'Holzwerkstatt II'))).getByTestId('modules.card.change').click();
  await expect(lukas.getByTestId('offeringEdit.saveChange')).toBeVisible();
}

test.describe('UJ-14 the offering page', () => {
  test('a new description is live on the offering page, the offering keeps its 2 WS and the next one proposes 3 WS @UJ-14.S2', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    const { world, lukas } = await start({ page, server, mail, newPage, newTab }, JOURNEY_DAY, false);
    await openOffering(page, world.offerings['holz']!);
    await expect(page.getByTestId('info.ws')).toHaveText('2 WS');
    await server.quiesce();
    const before = await mail.recipients();

    await editModule(lukas);
    await lukas
      .getByTestId('moduleEdit.description')
      .fill('Du baust ein Möbelstück aus Massivholz und lernst die Bandsäge kennen.');
    await lukas.getByTestId('moduleEdit.ws.30').click();
    await lukas.getByTestId('moduleEdit.save').click();
    await expect(lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-14.S2', 'ModuleEdit', lukas);

    // Live on Nora's page, without a reload; the released offering has its own workload.
    await expect(page.getByTestId('info.desc')).toHaveText(
      'Du baust ein Möbelstück aus Massivholz und lernst die Bandsäge kennen.',
    );
    await expect(page.getByTestId('info.ws')).toHaveText('2 WS');
    await shot('UJ-14.S2', 'OfferingInfo');

    // The next new offering proposes the module's 3 WS.
    await lukas.getByTestId('moduleEdit.offer').click();
    await lukas.getByTestId('offeringEdit.more').click();
    await expect(lukas.getByTestId('offeringEdit.ws.30')).toHaveAttribute('aria-pressed', 'true');
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('completion criteria, three learning goals with the third moved to the top, and additional information are live below the overview @UJ-14.S20', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    const { world, lukas } = await start({ page, server, mail, newPage, newTab }, JOURNEY_DAY, false);
    await openOffering(page, world.offerings['holz']!);
    // Without them the three blocks are not shown.
    for (const block of ['criteria', 'goals', 'extra']) await expect(page.getByTestId(`info.${block}`)).toHaveCount(0);

    await editModule(lukas);
    await lukas.getByTestId('moduleEdit.about').click();
    await lukas.getByTestId('moduleEdit.criteria').fill('Anwesenheit, Werkstück, Lernkontrolle');
    const goals = [
      'Ich kann genau messen und anreissen.',
      'Ich kann sicher sägen und feilen.',
      'Ich kann eine Holzverbindung herstellen.',
    ];
    for (const [i, text] of goals.entries()) {
      await lukas.getByTestId('moduleEdit.goal.add').click();
      await lukas.getByTestId('moduleEdit.goal.text').nth(i).fill(text);
    }
    await lukas.getByTestId('moduleEdit.goal.up').nth(2).click();
    await lukas.getByTestId('moduleEdit.goal.up').nth(1).click();
    await expect(lukas.getByTestId('moduleEdit.goal.text').nth(0)).toHaveValue(goals[2]!);
    await lukas.getByTestId('moduleEdit.info').fill('Arbeitskleidung mitbringen');
    await lukas.getByTestId('moduleEdit.save').click();
    await expect(lukas.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-14.S20', 'ModuleEdit', lukas);

    // Live on Nora's page: the goals as a numbered list in his order, each block with text only.
    await expect(page.getByTestId('info.criteria')).toContainText('Anwesenheit, Werkstück, Lernkontrolle');
    await expect(page.getByTestId('info.goal')).toHaveText([goals[2]!, goals[0]!, goals[1]!]);
    await expect(page.getByTestId('info.goals').locator('ol')).toHaveCount(1);
    await expect(page.getByTestId('info.extra')).toContainText('Arbeitskleidung mitbringen');
    await shot('UJ-14.S20', 'OfferingInfo');

    // A module without the three blocks is valid and shows none of them.
    await openOffering(page, world.offerings['theater']!);
    for (const block of ['criteria', 'goals', 'extra']) await expect(page.getByTestId(`info.${block}`)).toHaveCount(0);
  });

  test('the topic Vogelhaus and the pass mark 60 % are live on the search card, the offering page and the planner; the search finds the topic @UJ-14.S21', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    const { world, lukas } = await start({ page, server, mail, newPage, newTab }, JOURNEY_DAY, true);
    const info = await newTab();
    await openOffering(info, world.offerings['holz']!);
    const planner = await newTab();
    await planner.goto('/plan');
    await expect(planner.getByTestId('plan.grid')).toBeVisible();
    await page.getByTestId('shell.nav.plan').click();
    await page.getByTestId('plan.nav.search').click();
    await expect(page.getByTestId('browse.count')).toBeVisible();
    await page.getByTestId('browse.chip.free').click();
    await expect(page.getByTestId('browse.count')).toHaveText('17 Module');
    await page.getByTestId('browse.q').fill('vogelhaus');
    await expect(page.getByTestId('browse.empty')).toBeVisible();
    await server.quiesce();
    const before = await mail.recipients();

    await editOffering(lukas);
    await lukas.getByTestId('offeringEdit.topic').fill('Vogelhaus');
    await lukas.getByTestId('offeringEdit.more').click();
    await lukas.getByTestId('offeringEdit.pass').fill('60');
    await lukas.getByTestId('offeringEdit.saveChange').click();
    await expect(lukas.getByTestId('offeringEdit.status')).toHaveText('Gespeichert.');
    await shot('UJ-14.S21', 'OfferingEdit', lukas);

    // Live for Nora: the search finds the offering by its topic, the title and the topic on the card.
    const found = page.getByTestId('browse.card');
    await expect(found).toHaveCount(1);
    await expect(found.getByTestId('browse.card.title')).toHaveText('Holzwerkstatt II');
    await expect(found.getByTestId('browse.card.topic')).toHaveText('Thema dieser Epoche: Vogelhaus');
    await shot('UJ-14.S21', 'Browse');
    await expect(info.getByTestId('info.topic')).toHaveText('Thema dieser Epoche: Vogelhaus');
    await shot('UJ-14.S21', 'OfferingInfo', info);
    const option = planner
      .locator('[data-e2e="plan.cell"][data-day="2"][data-window="4"]')
      .getByTestId('plan.option')
      .filter({ hasText: 'Holzwerkstatt II' });
    await expect(option).toContainText('Thema: Vogelhaus');
    await shot('UJ-14.S21', 'Planner', planner);

    // The module's description is unchanged; the pass mark is saved; nobody is notified.
    await expect(info.getByTestId('info.desc')).not.toHaveText('');
    const rpc = await rawRpc(lukas.request, server.url);
    try {
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const holz = mine.offerings.find((o) => o.id === world.offerings['holz'])!;
      expect(holz.fields?.passPercent).toBe(60);
      expect(holz.fields?.topic).toBe('Vogelhaus');
    } finally {
      rpc.close();
    }
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('the week programme: weeks 1, 2 and 8 are listed with their texts, the five empty weeks are hidden, week 1 is Diese Woche on 2026-10-27, an offering without one shows no section @UJ-14.S24', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // The programme is written while the epoch can still be offered; the clock then moves to 2026-10-27.
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office0 = await newPage();
    await useSession(office0, 'karin');
    const admin0 = await rawRpc(office0.request, server.url);
    const world = await plannerWorld(admin0).finally(() => admin0.close());
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await server.quiesce();
    const before = await mail.recipients();

    // Lukas fills week 1 and week 8; the form has one row per school week of Epoch 2, week 8 is the closing week.
    await editOffering(lukas);
    await expect(lukas.locator('[data-e2e^="offeringEdit.week."][data-e2e$=".title"]')).toHaveCount(8);
    await expect(lukas.getByTestId('offeringEdit.week.1.title')).toHaveText('Woche 1 · 26.–30.10.');
    await expect(lukas.getByTestId('offeringEdit.week.8.title')).toHaveText('Woche 8 · 14.–18.12.');
    await expect(lukas.getByTestId('offeringEdit.week.8.closing')).toHaveText('Abschlusswoche');
    const fill = async (week: number, texts: Record<string, string>) => {
      for (const [field, text] of Object.entries(texts))
        await lukas.getByTestId(`offeringEdit.week.${week}.${field}`).fill(text);
    };
    await fill(1, {
      topic: 'Messen und Anreissen',
      input: 'Werkzeuge kennenlernen',
      tasks: 'Brett nach Plan anreissen',
      handIn: 'Anriss zeigen',
      timeNeeded: '1 h',
    });
    await fill(8, { topic: 'Lernkontrolle', handIn: 'Werkstück abgeben' });
    await lukas.getByTestId('offeringEdit.weeks.save').click();
    await expect(lukas.getByTestId('offeringEdit.weeks.status')).toHaveText('Wochenprogramm gespeichert.');
    await shot('UJ-14.S24', 'OfferingEdit', lukas);

    // The school admin edits like the offering's teacher: week 2 gets a topic, the saved weeks stay.
    const admin = await rawRpc(office0.request, server.url);
    try {
      const weeks = (
        await firstValueFrom(
          admin.transport.request(catalog, catalog.methods.getWeekProgramme, { offeringId: world.offerings['holz']! }),
        )
      ).weeks;
      await firstValueFrom(
        admin.transport.request(catalog, catalog.methods.saveWeekProgramme, {
          idempotencyKey: crypto.randomUUID(),
          offeringId: world.offerings['holz']!,
          weeks: weeks
            .map((w) => (w.position === 2 ? { ...w, texts: { ...w.texts!, topic: 'Werkzeugpflege' } } : w))
            .filter((w) => Object.values(w.texts!).some((t) => t !== ''))
            .map((w) => ({ weekStart: w.weekStart, texts: w.texts })),
        }),
      );
    } finally {
      admin.close();
    }

    // Both saves told nobody.
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);

    // On 2026-10-27 Nora opens the page: the section lists weeks 1, 2 and 8 and hides the five empty ones.
    await server.clock.set('2026-10-27T09:00:00+01:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await noraAccepts(office, page, server, mail);
    await openOffering(page, world.offerings['holz']!);
    await expect(page.getByTestId('info.weeks')).toBeVisible();
    for (const n of [1, 2, 8]) await expect(page.getByTestId(`info.week.${n}`)).toBeVisible();
    for (const n of [3, 4, 5, 6, 7]) await expect(page.getByTestId(`info.week.${n}`)).toHaveCount(0);
    await expect(page.getByTestId('info.week.1.title')).toHaveText('Woche 1 · 26.–30.10.');
    await expect(page.getByTestId('info.week.1.current')).toHaveText('Diese Woche');
    await expect(page.getByTestId('info.week.2.current')).toHaveCount(0);
    await expect(page.getByTestId('info.week.8.closing')).toHaveText('Abschlusswoche');
    await expect(page.getByTestId('info.week.1')).toContainText('Messen und Anreissen');
    await expect(page.getByTestId('info.week.1')).toContainText('Werkzeuge kennenlernen');
    await expect(page.getByTestId('info.week.1')).toContainText('Brett nach Plan anreissen');
    await expect(page.getByTestId('info.week.1')).toContainText('Anriss zeigen');
    await expect(page.getByTestId('info.week.1')).toContainText('1 h');
    await expect(page.getByTestId('info.week.2')).toContainText('Werkzeugpflege');
    await expect(page.getByTestId('info.week.8')).toContainText('Lernkontrolle');
    await expect(page.getByTestId('info.week.8')).toContainText('Werkstück abgeben');
    await shot('UJ-14.S24', 'OfferingInfo');

    // An offering without a programme shows no such section; nobody was notified.
    await openOffering(page, world.offerings['theater']!);
    await expect(page.getByTestId('info.weeks')).toHaveCount(0);
  });
});
