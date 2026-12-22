import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { enrolmentsOf } from '../../fixtures/places';
import { JOURNEY_DAY, enrolAll, noraAccepts, openOffering, searchWorld } from '../../fixtures/planner';
import { moduleId, offer, setRules } from '../../fixtures/warnings';

// UJ-02.S107 (#429, feature epochs, board OfferingInfo; REQ-CUST-ACAD-008): after Nora took her enrolment back, the page offers what else
// is at that time, and what she chooses there is what she is enrolled in.

const [WAITS, CONFIRMED] = [1, 3];

test.describe('UJ-02 the replacement of an offering that was given up', () => {
  test('Nora gives up Robotik-Labor and is enrolled in Töpfern, then gives that up for a module with a rule @UJ-02.S107 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const at = { weekday: 2, firstWindow: 4, lastWindow: 4 };
    const { robotik, toepfern, zeichnen } = await withRpc(office, server, async (rpc) => {
      const world = await searchWorld(rpc);
      const offered = async (title: string, teacher: string) =>
        offer(rpc, await moduleId(rpc, title), teacher, { epochId: world.epoch, ...at });
      const toepfern = await offered('Töpfern', 'Ruth Ammann');
      await setRules(rpc, await moduleId(rpc, 'Zeichnen'), [{ agreement: true }]);
      return { robotik: world.offerings['robotik']!, toepfern, zeichnen: await offered('Zeichnen', 'Petra Lang') };
    });
    await noraAccepts(office, page, server, mail);
    await enrolAll(page, server, [robotik]);
    const plan = async () => (await enrolmentsOf(page, server)).map((e) => [e.offeringId, e.status]);

    // While the place is asked for, the list names what the draw may give her instead; it is no way to change the module.
    await openOffering(page, robotik);
    await expect(page.getByTestId('info.alt').locator('legend')).toHaveText(
      'Ersatz, falls dir die Ziehung keinen Platz gibt (freiwillig)',
    );
    await expect(page.getByTestId('info.replace')).toHaveCount(0);
    await page.getByTestId('info.remove').click();
    await expect(page.getByTestId('plan.undo.text')).toHaveText('Robotik-Labor entfernt');

    // The offerings of the same time, each with its own button, and no second list beside them.
    const replace = page.getByTestId('info.replace');
    await expect(replace.getByRole('heading')).toHaveText('Ersatz für dieses Zeitfenster');
    await expect(replace.getByTestId('info.replace.label')).toHaveText([/^Holzwerkstatt II/, /^Töpfern/, /^Zeichnen/]);
    await expect(page.getByTestId('info.alt')).toHaveCount(0);
    await shot('UJ-02.S107', 'OfferingInfo');
    await replace.getByRole('button', { name: 'Einschreiben: Töpfern' }).click();
    await expect(page.getByTestId('info.replaced.text')).toHaveText('«Töpfern»: eingeschrieben.');
    await expect(replace).toHaveCount(0);
    await expect(page.getByTestId('info.state')).toHaveCount(0);
    expect(await plan()).toEqual([[toepfern, CONFIRMED]]);

    // The same from an offering without a maximum; the rule of the new one is named before it is saved.
    await openOffering(page, toepfern);
    await page.getByTestId('info.remove').click();
    await replace.getByRole('button', { name: 'Einschreiben: Zeichnen' }).click();
    const sheet = page.getByTestId('plan.sheet');
    await expect(sheet).toContainText('Zeichnen');
    await expect(sheet.getByTestId('plan.sheet.warning')).toHaveCount(1);
    expect(await plan()).toEqual([]);
    await shot('UJ-02.S107', 'OfferingInfo');
    await sheet.getByTestId('plan.sheet.confirm').click();
    await expect(page.getByTestId('info.replaced.text')).toHaveText('«Zeichnen»: wartet auf Entscheid.');
    expect(await plan()).toEqual([[zeichnen, WAITS]]);
    await page.getByTestId('info.replaced.toPlan').click();
    await expect(page).toHaveURL(/\/plan$/);
  });
});
