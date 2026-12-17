import type { APIRequestContext } from '@playwright/test';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { epochOf } from '../../fixtures/warnings';

// UJ-13.S10: feedback from an epochs page keeps its route (slice 2E.3, feature epochs, boards Enrolments and Feedback). The
// school admin (UP-09, Karin Tobler) taps *Feedback* on the enrolment overview of Epoch 2; the address of that page carries the
// epoch's ID, the stored route names its number.

const NOTE = 'Bitte die Wochenstunden neben jedem Namen anzeigen.';

async function exported(request: APIRequestContext, server: Server): Promise<string> {
  const response = await request.get('/feedback/export', {
    headers: { Authorization: `Bearer ${server.feedbackToken}` },
  });
  expect(response.status()).toBe(200);
  return response.text();
}

test.describe('UJ-13 feedback from an epochs page', () => {
  test('the stored item and the export carry /epochs/2/enrolments @UJ-13.S10', async ({
    page,
    server,
    shot,
    request,
  }) => {
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    let epoch: string;
    try {
      epoch = (await epochOf(rpc, 2)).id;
    } finally {
      rpc.close();
    }
    await page.goto(`/modules/enrolments?epoch=${epoch}`);
    await expect(page.getByTestId('enrolments.title')).toHaveText('Einschreibungen Epoche 2');
    await shot('UJ-13.S10', 'Enrolments');

    // The sheet names the page by its epoch's number, not by the ID in the address.
    await page.getByTestId('shell.feedback.open').click();
    await expect(page.getByTestId('feedback.context.page')).toHaveText('/epochs/2/enrolments');
    await page.getByTestId('feedback.note').fill(NOTE);
    await shot('UJ-13.S10', 'Feedback');
    await page.getByTestId('feedback.send').click();
    await expect(page.getByTestId('feedback.sent.title')).toHaveText('Danke für dein Feedback');
    const number = /Nr\. (\d+)/.exec((await page.getByTestId('feedback.sent.meta').textContent()) ?? '')![1]!;

    // The export lists this item, with the route and without the epoch's ID.
    const items = await exported(request, server);
    const item = items.slice(items.indexOf(`## Feedback ${number}\n`));
    expect(item).toContain(`> ${NOTE}`);
    expect(item).toContain('- Page: `/epochs/2/enrolments`');
    expect(item).not.toContain(epoch);

    // Another page of the app is still named by its own address.
    await page.getByTestId('feedback.back').click();
    await page.goto('/overview');
    await page.getByTestId('shell.feedback.open').click();
    await expect(page.getByTestId('feedback.context.page')).toHaveText('/overview');
  });
});
