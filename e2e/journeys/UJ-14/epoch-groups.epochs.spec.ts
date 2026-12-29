import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { allowCopy, copyWorld, modulesInPlan, draftsOf } from '../../fixtures/copy-enrolments';
import { openEpochs } from '../../fixtures/epoch-groups';
import { signIn, useSession } from '../../fixtures/login';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';
import { seed } from '../../fixtures/seed';
import { noticeList } from '../../fixtures/unlock';

// UJ-14.S45, S46 (slice 2F.34, #540 and #541, feature epochs, boards Modules and TakenAlong; REQ-CUST-ACAD-104, REQ-CUST-ACAD-106): the
// offerings of a module by epoch on *Meine Module*, and one of them taken over with its enrolments.

const HOLZ = 'Holzwerkstatt I';
const card = (page: Page) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(HOLZ, { exact: true }) });

test.describe('UJ-14 the offerings of a module by epoch', () => {
  test('only the running epoch is open, what is over says so, and Ruth stands at the offering she gives @UJ-14.S45 @phone', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await server.clock.set('2026-11-02T09:00:00+01:00');
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    await withRpc(office, server, async (admin) => {
      const module = await moduleId(admin, HOLZ);
      for (const [epoch, teacher, weekday] of [
        [1, 'Lukas Meier', 2],
        [2, 'Lukas Meier', 2],
        [2, 'Ruth Ammann', 4],
        [4, 'Lukas Meier', 2],
      ] as const)
        await offer(admin, module, teacher, {
          epochId: (await epochOf(admin, epoch)).id,
          weekday,
          firstWindow: 1,
          lastWindow: 1,
        });
    });
    await useSession(page, 'lukas');
    await page.goto('/modules');
    const holz = card(page);
    await expect(holz.getByTestId('modules.card.offered')).toHaveText('Modul angeboten in:');
    await expect(holz.getByTestId('modules.card.epoch.name')).toHaveText([
      'Epoche 1: 1 Angebot, vorbei',
      'Epoche 2: 2 Angebote, läuft',
      'Epoche 4: 1 Angebot',
    ]);
    const epoch = holz.getByTestId('modules.card.epoch');
    await expect(epoch.nth(1)).toHaveAttribute('open', '');
    for (const folded of [0, 2]) await expect(epoch.nth(folded)).not.toHaveAttribute('open');
    const ruth = epoch.nth(1).getByTestId('modules.card.others');
    await expect(ruth.getByTestId('modules.card.others.open')).toHaveText('Teilnehmende · Do 08:30');
    await expect(ruth.getByTestId('modules.card.given')).toContainText('Ruth Ammann');
    await shot('UJ-14.S45', 'Modules');

    // What is over opens too, and its participants with it.
    await holz.getByTestId('modules.card.epoch.name').first().click();
    await epoch.first().getByTestId('modules.card.other.open').click();
    await expect(page.getByTestId('tm.title')).toHaveText(HOLZ);
    // Back on the card it is as she left it.
    await page.goBack();
    await expect(epoch.first()).toHaveAttribute('open', '');
  });

  test('Lukas takes his offering over with its enrolments; the family sees it after the release and hears nothing @UJ-14.S46 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const office = await newPage();
    const world = await copyWorld(server, office);
    await server.clock.set('2026-10-12T09:00:00+02:00');
    await server.quiesce();
    await useSession(page, 'lukas');
    await page.goto('/modules');
    const holz = card(page);
    await expect(holz.getByTestId('modules.card.copy')).toHaveText('Aus Epoche 2 übernehmen');
    await expect(holz.getByTestId('modules.card.copy.with')).toHaveCount(0);

    // The level allows it now.
    await withRpc(office, server, (admin) => allowCopy(admin));
    await page.reload();
    await holz.getByTestId('modules.card.copy.with').check();
    await shot('UJ-14.S46', 'Modules');
    await holz.getByTestId('modules.card.copy').click();
    await expect(holz.getByTestId('modules.card.taken')).toHaveText('1 Kind kommt mit');
    // A draft has no control sheet.
    const draft = await withRpc(office, server, async (admin) => (await draftsOf(admin, world.epoch3, HOLZ))[0]!);
    const lists = office.getByTestId('list.control');
    await office.goto(`/modules/offerings/${draft}`);
    await expect(office.getByTestId('offeringDetail.state')).toHaveText('Entwurf');
    await expect(lists).toHaveCount(0);
    const mirjam = await newPage();
    await signIn(mirjam, server, mail, seed.people.mirjam.email);
    const before = await noticeList(mirjam);
    expect(await modulesInPlan(mirjam, server, world.leo, world.epoch3)).toBe(0);
    await (await openEpochs(holz)).getByTestId('modules.card.release').click();
    await expect(holz.getByTestId('modules.card.state').first()).toHaveText('Freigegeben');
    await shot('UJ-14.S46', 'Modules');

    await office.reload();
    await expect(lists).toHaveCount(1);
    await server.quiesce();
    expect(await modulesInPlan(mirjam, server, world.leo, world.epoch3)).toBe(1);
    expect(await noticeList(mirjam)).toEqual(before);
  });
});
