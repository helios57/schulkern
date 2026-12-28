import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { LEO } from '../../fixtures/enrol-rules';
import { signIn, useSession } from '../../fixtures/login';
import {
  USUAL,
  WEEK_NAME,
  enrolSpecial,
  hut,
  mirjamIn,
  releasedWeek,
  specialDay,
  specialWorld,
} from '../../fixtures/special-days';
import { noticeList } from '../../fixtures/unlock';
import { PETRA } from '../../fixtures/weekplans';

// UJ-17.S230 to S235 (slice 2F.35, #562, feature epochs, boards SpecialDays and SpecialWeek; REQ-CUST-ACAD-110 to -114): a special week with its own
// offerings takes the place of the usual timetable of the children it holds for.

const child = (page: Page, name: string) => page.getByTestId('special.child').filter({ hasText: name });
const about = (texts: string[]) => texts.filter((n) => n.includes(WEEK_NAME));

async function showLeo(page: Page, name: 'plan' | 'week'): Promise<void> {
  await page.goto(`/${name}`);
  await page.getByTestId(`${name}.child`).filter({ hasText: LEO.firstName }).click();
}

test.describe('UJ-17 special days', () => {
  test('the school admin makes a special week with its days, children, times and window @UJ-17.S230 @phone', async ({
    page,
    server,
    shot,
  }) => {
    await specialWorld(server, page);
    await page.goto('/modules/special');
    await expect(page.getByTestId('specials.none')).toBeVisible();
    await page.getByTestId('specials.add').click();
    const at = (name: string) => page.getByTestId(`special.form.${name}`);
    await at('save').click();
    await expect(page.getByTestId('special.form')).toContainText('Bitte gib einen Namen ein.');
    await at('name').fill(WEEK_NAME);
    await at('first').fill('09.11.2026');
    await at('last').fill('13.11.2026');
    await at('save').click();
    await expect(at('for.error')).toHaveText('Bitte wähle, für wen der Spezialtag gilt.');
    await at('place.add').click();
    await at('place.site').selectOption({ label: 'Spielhausen' });
    await at('place.level').selectOption({ label: 'Mittelstufe' });
    await at('time.from').fill('08:00');
    await at('time.until').fill('12:00');
    await at('time.add').click();
    await at('time.from').nth(1).fill('13:30');
    await at('time.until').nth(1).fill('15:30');
    await at('opens').fill('05.10.2026');
    await at('closes').fill('16.10.2026');
    await expect(at('report')).toBeChecked();
    await shot('UJ-17.S230', 'SpecialDays');
    await at('save').click();

    await expect(page.getByTestId('special.title')).toHaveText(WEEK_NAME);
    await expect(page.getByTestId('special.state')).toHaveText('Entwurf');
    await expect(page.getByTestId('special.dates')).toHaveText('09.11.–13.11.2026');
    await expect(page.getByTestId('special.audience')).toContainText('Mittelstufe');
    await expect(page.getByTestId('special.audience')).toContainText('Spielhausen');
    await expect(page.getByTestId('special.times')).toHaveText('08:00–12:00 · 13:30–15:30');
    await expect(page.getByTestId('special.windowText')).toHaveText('05.10.2026, 08:00 – 16.10.2026, 18:00');
    await expect(page.getByTestId('special.report')).toHaveText('Ja');
    await page.goto('/modules/special');
    await expect(page.getByTestId('specials.day.name')).toHaveText([WEEK_NAME]);
    await expect(page.getByTestId('specials.day.dates')).toHaveText('09.11.–13.11.2026 · Epoche 2');
    await expect(page.getByTestId('specials.day.state')).toHaveText('Entwurf');
  });

  test('Petra Lang enters her offering as a draft, sees what she holds besides, and releases it herself @UJ-17.S231 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await specialWorld(server, page);
    const d = await withRpc(page, server, (admin) => specialDay(admin, world.epochId));
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto(`/modules/special/${d.id}`);
    await expect(petra.getByTestId('special.edit')).toHaveCount(0);
    await expect(petra.getByTestId('special.release')).toHaveCount(0);
    await petra.getByTestId('special.offer.add').click();
    const at = (name: string) => petra.getByTestId(`special.offer.${name}`);
    await expect(at('day')).toHaveCount(5);
    await expect(at('from')).toHaveValue('08:00');
    await expect(at('teacher').filter({ hasText: PETRA.name }).getByRole('checkbox')).toBeChecked();
    await at('title').fill('Tierspuren');
    await at('text').fill('Wir lesen Spuren im Wald.');
    for (const day of ['2026-11-11', '2026-11-12', '2026-11-13'])
      await petra.locator(`[data-e2e="special.offer.day"][data-day="${day}"]`).getByRole('checkbox').uncheck();
    await at('room').selectOption({ label: 'Werkraum' });
    await at('max').fill('12');
    await shot('UJ-17.S231', 'SpecialDays', petra);
    await at('save').click();
    await expect(at('name')).toHaveText(['Tierspuren']);
    await expect(at('state')).toHaveText('Entwurf');
    await expect(at('when')).toHaveText('Mo, 09.11. · Di, 10.11. · 08:00–12:00');
    await expect(at('count')).toHaveText('0 von 12 Plätzen');

    // Another teacher finds the special week, and no draft of hers.
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    await lukas.goto(`/modules/special/${d.id}`);
    await expect(lukas.getByTestId('special.offers.none')).toBeVisible();
    await at('release').click();
    await expect(at('state')).toHaveText('Freigegeben');
    await expect(lukas.getByTestId('special.offer.name')).toHaveText(['Tierspuren']);
    await expect(lukas.getByTestId('special.offer.editButton')).toHaveCount(0);
  });

  test('the family sees nothing before the release, then one notice, the special week in place of the usual one, and enrols @UJ-17.S232 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await specialWorld(server, page);
    const d = await withRpc(page, server, async (admin) => {
      const made = await specialDay(admin, world.epochId);
      await hut(admin, made);
      return made;
    });
    const mirjam = await newPage();
    await mirjamIn(mirjam, server, mail);
    await showLeo(mirjam, 'plan');
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
    await expect(mirjam.getByTestId('special.switch')).toHaveCount(0);

    await page.goto(`/modules/special/${d.id}`);
    await page.getByTestId('special.release').click();
    await expect(page.getByTestId('special.state')).toHaveText('Freigegeben');
    await expect(mirjam.getByTestId('special.pick')).toContainText(WEEK_NAME);
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
    await mirjam.getByTestId('special.pick').click();
    await expect(mirjam.getByTestId('plan.grid')).toHaveCount(0);
    await expect(mirjam.getByTestId('special.day')).toHaveCount(5);
    await expect(mirjam.getByTestId('special.slot')).toHaveCount(0);
    await expect(mirjam.getByTestId('special.window')).toHaveText(
      'Einschreiben von 05.10.2026, 08:00 bis 16.10.2026, 18:00',
    );
    await mirjam.getByTestId('special.offering').getByRole('button').click();
    await expect(mirjam.getByTestId('special.offering.state')).toHaveText('Eingeschrieben');
    await expect(mirjam.getByTestId('special.slot.title')).toHaveText(['Hütte bauen', 'Hütte bauen']);
    await shot('UJ-17.S232', 'SpecialWeek', mirjam);
    await mirjam.getByTestId('special.usual').click();
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();

    await server.quiesce();
    const told = about(await noticeList(mirjam));
    expect(told).toHaveLength(1);
    expect(told[0]).toContain('09.11.2026');
    // In the week itself the week plan opens on it.
    // Weeks later she signs in again.
    await server.clock.set('2026-11-09T08:00:00+01:00');
    await mirjamIn(mirjam, server, mail);
    await showLeo(mirjam, 'week');
    await expect(mirjam.getByTestId('special.name')).toHaveText(WEEK_NAME);
    await expect(mirjam.getByTestId('week.grid')).toHaveCount(0);
    await shot('UJ-17.S232', 'SpecialWeek', mirjam);
  });

  test('the school admin decides what happens to the usual offering whose teacher is away @UJ-17.S233 @phone', async ({
    page,
    newTab,
    server,
    shot,
  }) => {
    const world = await releasedWeek(server, page);
    await page.goto(`/modules/special/${world.id}`);
    const clash = page.getByTestId('special.clash');
    await expect(clash).toHaveCount(1);
    await expect(clash.getByTestId('special.clash.title')).toHaveText(USUAL);
    await expect(clash).toContainText(PETRA.name);
    await expect(clash.getByTestId('special.clash.children')).toHaveText('Geht für 1 Kind weiter');
    await expect(clash.getByTestId('special.clash.open')).toHaveText('Offen');
    await shot('UJ-17.S233', 'SpecialDays');
    await clash.getByTestId('special.clash.choice').selectOption({ label: 'Vertretung: Ruth Ammann' });
    await expect(clash.getByTestId('special.clash.open')).toHaveCount(0);
    await clash.getByTestId('special.clash.choice').selectOption({ label: 'Fällt aus' });
    // It is saved: another tab of hers shows it.
    const beside = await newTab();
    await beside.goto(`/modules/special/${world.id}`);
    await expect(beside.getByTestId('special.clash.choice')).toHaveValue('dropped');
    await expect(beside.getByTestId('special.clash.open')).toHaveCount(0);
    await expect(clash.getByTestId('special.clash.choice')).toHaveValue('dropped');
  });

  test('Petra enrols a child in her offering and finds the special week in her own timetable @UJ-17.S234 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await releasedWeek(server, page);
    const petra = await newPage();
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto(`/modules/special/${world.id}`);
    await petra.getByTestId('special.offer.children').click();
    await petra.getByTestId('search').fill(LEO.name);
    await expect(petra.getByTestId('special.child.name')).toHaveText([LEO.name]);
    await child(petra, LEO.name).getByTestId('special.child.enrol').click();
    await expect(child(petra, LEO.name).getByTestId('special.child.state')).toHaveText('Eingeschrieben');
    await expect(petra.getByTestId('special.offer.count')).toHaveText('1 eingeschrieben');
    await shot('UJ-17.S234', 'SpecialDays', petra);

    // Weeks later she signs in again.
    await server.clock.set('2026-11-09T08:00:00+01:00');
    await signIn(petra, server, mail, PETRA.email);
    await petra.goto('/week');
    await expect(petra.getByTestId('special.name')).toHaveText(WEEK_NAME);
    await expect(petra.getByTestId('special.slot.title')).toHaveText(['Hütte bauen', 'Hütte bauen']);
    await expect(petra.getByTestId('week.timetable')).toHaveCount(0);
    await shot('UJ-17.S234', 'SpecialWeek', petra);
  });

  test('a change and the deletion of a released special week are told once each, and the usual week holds again @UJ-17.S235 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await releasedWeek(server, page, (admin, id, w) => enrolSpecial(admin, id, w.leo));
    const mirjam = await newPage();
    await mirjamIn(mirjam, server, mail);
    expect(about(await noticeList(mirjam))).toHaveLength(1);
    await page.goto(`/modules/special/${world.id}`);
    await page.getByTestId('special.edit').click();
    await expect(page.getByTestId('special.form.tells')).toBeVisible();
    await page.getByTestId('special.form.last').fill('12.11.2026');
    await page.getByTestId('special.form.save').click();
    await expect(page.getByTestId('special.dates')).toHaveText('09.11.–12.11.2026');
    await server.quiesce();
    expect(about(await noticeList(mirjam))).toHaveLength(2);

    await showLeo(mirjam, 'plan');
    await expect(mirjam.getByTestId('special.pick')).toBeVisible();
    await page.getByTestId('special.remove').click();
    await expect(page.getByTestId('special.remove.ask')).toContainText('Danach gilt wieder der übliche Plan');
    await shot('UJ-17.S235', 'SpecialDays');
    await page.getByTestId('special.remove.yes').click();
    await expect(page.getByTestId('specials.none')).toBeVisible();
    await expect(mirjam.getByTestId('special.pick')).toHaveCount(0);
    await expect(mirjam.getByTestId('plan.grid')).toBeVisible();
    await server.quiesce();
    expect(about(await noticeList(mirjam))).toHaveLength(3);
  });
});
