import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY } from '../../fixtures/planner';
import { saveOverview } from '../../fixtures/reports';
import { epochOf, moduleId, offer } from '../../fixtures/warnings';

// UJ-14.S44 (slice 9B.52, #552; feature epochs, board OfferingEdit; REQ-CUST-ACAD-103): a new offering begins with the percentage of the school, the teacher
// changes it, and what is there keeps its own.

test('UJ-14 a new offering proposes the 70 per cent of the school, Lukas makes 65 of them; the offering that was there stays as it is @UJ-14.S44 @phone', async ({
  page,
  server,
  newPage,
  shot,
}) => {
  await server.clock.set(JOURNEY_DAY);
  await server.quiesce();
  const karin = await newPage();
  await useSession(karin, 'karin');
  const old = await withRpc(karin, server, async (admin) => {
    const module = await moduleId(admin, 'Holzwerkstatt II');
    const id = await offer(admin, module, 'Lukas Meier', {
      epochId: (await epochOf(admin, 2)).id,
      weekday: 2,
      firstWindow: 4,
      lastWindow: 5,
      passPercent: 60,
    });
    await saveOverview(admin, { passPercent: 70 });
    return `/modules/${module}/offer?offering=${id}`;
  });
  await useSession(page, 'lukas');
  await page.goto('/modules');
  await page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt I', { exact: true }) })
    .getByTestId('modules.card.offer')
    .click();
  await page.getByTestId('offeringEdit.cell.4.4').click();
  await page.getByTestId('offeringEdit.more').click();
  const pass = page.getByTestId('offeringEdit.pass');
  await expect(pass).toHaveValue('70');
  await shot('UJ-14.S44', 'OfferingEdit');
  await pass.fill('65');
  await page.getByTestId('offeringEdit.saveDraft').click();
  await expect(page).toHaveURL(/\/offer\?offering=[0-9a-f-]{36}$/);
  await page.reload();
  await page.getByTestId('offeringEdit.more').click();
  await expect(pass).toHaveValue('65');
  await page.goto(old);
  await page.getByTestId('offeringEdit.more').click();
  await expect(pass).toHaveValue('60');
});
