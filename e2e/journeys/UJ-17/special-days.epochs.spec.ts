import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { downloadedFile, parseIcs, timed } from '../../fixtures/calendar';
import { withRpc } from '../../fixtures/catalog';
import { LEO } from '../../fixtures/enrol-rules';
import { signIn, useSession } from '../../fixtures/login';
import {
  EMMA,
  EMPTY,
  USUAL,
  WEEK_NAME,
  coachingOn,
  coachingWithEmma,
  emptyOffering,
  enrolSpecial,
  hut,
  hutLater,
  mirjamIn,
  releasedWeek,
  silviaIn,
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

/**
 * The offerings and fixed blocks that the week on the page says take place from 9 to 13 November are what the calendar file of the page has. An agreed
 * coaching appointment stands in the week alone: no calendar has one, on a usual day either.
 */
async function sameAsCalendar(page: Page): Promise<void> {
  const shown = await page.getByTestId('special.day').evaluateAll((days) =>
    days.flatMap((d) =>
      [...d.querySelectorAll('[data-e2e="special.slot"]:not(.sk-sp-off):not([data-kind="coaching"])')].map((slot) => {
        const text = (name: string) => slot.querySelector(`[data-e2e="special.slot.${name}"]`)?.textContent?.trim();
        return `${d.getAttribute('data-day')} ${text('time')} ${text('title')}`;
      }),
    ),
  );
  const { events } = parseIcs(await downloadedFile(page));
  const clock = (t: string) => `${t.slice(9, 11)}:${t.slice(11, 13)}`;
  const held = timed(events)
    .filter((e) => e.start >= '20261109' && e.start < '20261114')
    .map((e) => {
      const day = `${e.start.slice(0, 4)}-${e.start.slice(4, 6)}-${e.start.slice(6, 8)}`;
      return `${day} ${clock(e.start)}–${clock(e.end)} ${e.summary}`;
    });
  expect(held.length).toBeGreaterThan(0);
  expect(shown.sort()).toEqual(held.sort());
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
    await expect(page.getByTestId('special.times')).toHaveText('W1 08:00–12:00 · W2 13:30–15:30');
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
    newPage,
    newTab,
    server,
    mail,
    shot,
  }) => {
    const world = await releasedWeek(server, page, (admin, _, w) => emptyOffering(admin, w.epochId));
    await page.goto(`/modules/special/${world.id}`);
    const clash = page.getByTestId('special.clash').filter({ hasText: USUAL });
    await expect(clash).toHaveCount(1);
    await expect(clash.getByTestId('special.clash.title')).toHaveText(USUAL);
    await expect(clash).toContainText(PETRA.name);
    await expect(clash.getByTestId('special.clash.children')).toHaveText('Geht für 1 Kind weiter');
    await expect(clash.getByTestId('special.clash.open')).toHaveText('Offen');
    await shot('UJ-17.S233', 'SpecialDays');
    await clash.getByTestId('special.clash.choice').selectOption({ label: 'Vertretung: Ruth Ammann' });
    await expect(clash.getByTestId('special.clash.open')).toHaveCount(0);
    // Taken back, it is open again; then she decides that it is dropped.
    await clash.getByTestId('special.clash.choice').selectOption('');
    await expect(clash.getByTestId('special.clash.open')).toHaveText('Offen');
    await clash.getByTestId('special.clash.choice').selectOption({ label: 'Fällt aus' });
    // It is saved: another tab of hers shows it.
    const beside = await newTab();
    await beside.goto(`/modules/special/${world.id}`);
    const saved = beside.getByTestId('special.clash').filter({ hasText: USUAL });
    await expect(saved.getByTestId('special.clash.choice')).toHaveValue('dropped');
    await expect(beside.getByTestId('special.clash.open')).toHaveCount(0);
    await expect(clash.getByTestId('special.clash.choice')).toHaveValue('dropped');

    // An offering without children that the special week covers drops out by itself: there is nothing to decide.
    await expect(page.getByTestId('special.clash').filter({ hasText: EMPTY })).toHaveCount(0);

    // Emma has no special week: above her usual one it says what drops out, and it is not next.
    await server.clock.set('2026-11-09T07:00:00+01:00');
    const silvia = await newPage();
    await silviaIn(silvia, server, mail);
    await silvia.goto('/week');
    await expect(silvia.getByTestId('special.change.title')).toHaveText([USUAL]);
    await expect(silvia.getByTestId('special.change.when')).toContainText('Mo, 09.11.');
    await expect(silvia.getByTestId('special.change.what')).toHaveText('Fällt aus');
    await expect(silvia.getByTestId('special.switch')).toHaveCount(0);
    await expect(silvia.getByTestId('week.next.none')).toBeVisible();
    await shot('UJ-17.S233', 'SpecialWeek', silvia);
  });

  test('Petra enrols a child in her offering and finds the special week in her own timetable @UJ-17.S234 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await releasedWeek(server, page, coachingOn);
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
    await withRpc(petra, server, (rpc) => coachingWithEmma(rpc, world.emma));
    await petra.goto('/week');
    await expect(petra.getByTestId('special.name')).toHaveText(WEEK_NAME);
    await expect(petra.getByTestId('week.timetable')).toHaveCount(0);
    // Emma goes on in the usual offering, so both stand there, and in the calendar too.
    const monday = petra.locator('[data-e2e="special.day"][data-day="2026-11-09"]').getByTestId('special.slot');
    await expect(monday).toHaveCount(2);
    const agreed = petra.locator('[data-e2e="special.day"][data-day="2026-11-10"] [data-kind="coaching"]');
    await expect(agreed.getByTestId('special.slot.title')).toHaveText('Coaching');
    await expect(agreed.getByTestId('special.slot.time')).toHaveText('14:00–14:30');
    await expect(agreed).toContainText(EMMA);
    await sameAsCalendar(petra);
    // The school admin lets it drop out while Petra looks: her page says so live, and the calendar has it no more.
    await useSession(page, 'karin');
    await page.goto(`/modules/special/${world.id}`);
    await page
      .getByTestId('special.clash')
      .filter({ hasText: USUAL })
      .getByTestId('special.clash.choice')
      .selectOption({ label: 'Fällt aus' });
    await expect(monday.filter({ hasText: USUAL }).getByTestId('special.slot.state')).toHaveText('Fällt aus');
    await sameAsCalendar(petra);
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

    // An epoch that would end before the special week is held back with its name.
    await page.goto('/modules/epochs');
    await page.getByRole('button', { name: 'Epoche 2 bearbeiten' }).click();
    await expect(page.getByTestId('epochs.form.title')).toHaveText('Epoche 2 bearbeiten');
    await page.getByTestId('epochs.end').fill('06.11.2026');
    await page.getByTestId('epochs.clFrom').fill('02.11.2026');
    await page.getByTestId('epochs.clTo').fill('06.11.2026');
    await page.getByTestId('epochs.save').click();
    await expect(page.getByTestId('epochs.outside')).toContainText(`${WEEK_NAME} (09.11.2026–12.11.2026)`);
    await expect(page.getByTestId('epochs.save')).toHaveText('Trotzdem speichern');
    await shot('UJ-17.S235', 'Epochs');
    await page.goto(`/modules/special/${world.id}`);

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

  test('a dropped lesson stays dropped when the special week is gone, until the school admin takes it back @UJ-17.S253 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const world = await releasedWeek(server, page);
    await page.goto(`/modules/special/${world.id}`);
    const clash = page.getByTestId('special.clash').filter({ hasText: USUAL });
    await clash.getByTestId('special.clash.choice').selectOption({ label: 'Fällt aus' });
    await expect(clash.getByTestId('special.clash.choice')).toBeEnabled();
    // The day itself.
    await server.clock.set('2026-11-09T07:00:00+01:00');
    await page.goto(`/modules/special/${world.id}`);
    const [silvia, petra] = [await newPage(), await newPage()];
    await silviaIn(silvia, server, mail);
    await signIn(petra, server, mail, PETRA.email);
    await silvia.goto('/week');
    await expect(silvia.getByTestId('special.change.title')).toHaveText([USUAL]);

    // The special offering moves to the afternoon: Petra is there on Monday morning, and the children still read that the lesson is dropped.
    await withRpc(page, server, (admin) => hutLater(admin, world.id));
    await expect(clash.getByTestId('special.clash.gone')).toHaveText('Der Grund besteht nicht mehr');
    await expect(clash.getByTestId('special.clash.choice')).toHaveValue('dropped');
    await expect(clash.getByTestId('special.clash.choice').locator('option')).toHaveText([
      'Findet doch statt',
      'Fällt aus',
    ]);
    await shot('UJ-17.S253', 'SpecialDays');

    // The whole week is deleted, and the lesson stands on the view Team of the day.
    await page.getByTestId('special.remove').click();
    await page.getByTestId('special.remove.yes').click();
    await expect(page).toHaveURL(/\/modules\/special$/);
    await page.goto('/modules/daysheet/team');
    await expect(page.getByTestId('td.date')).toHaveValue('2026-11-09');
    await expect(page.getByTestId('td.dropped.what')).toHaveText(`${USUAL}, 08:30–09:30`);
    await expect(page.getByTestId('td.dropped.who')).toHaveText('Petra L.');
    await expect(silvia.getByTestId('special.change.title')).toHaveText([USUAL]);
    await expect(silvia.getByTestId('special.change.what')).toHaveText('Fällt aus');
    await server.quiesce();
    const about = async () => (await noticeList(petra)).filter((n) => n.includes(`«${USUAL}» am 09.11.2026`));
    expect(await about()).toHaveLength(1);
    await shot('UJ-17.S253', 'DaySheet');

    // Taken back: the week of Emma has it again, live, and Petra, her coach, reads it.
    await page.getByTestId('td.dropped.back').click();
    await expect(page.getByTestId('td.dropped')).toHaveCount(0);
    await expect(silvia.getByTestId('special.change')).toHaveCount(0);
    await server.quiesce();
    expect(await about()).toHaveLength(2);
    expect((await about()).filter((n) => n.includes('findet statt'))).toHaveLength(1);
  });
});
