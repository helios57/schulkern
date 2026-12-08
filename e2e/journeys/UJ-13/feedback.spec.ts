import type { APIRequestContext, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { FeedbackServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/feedback';
import { expect, test } from '../../fixtures';
import type { Server } from '../../fixtures/harness';
import { signIn } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-13: feedback on a test build (slice K4). The tester signs in for real; the AI session's routes
// are called the way a script calls them, with the server's bearer token.

/** A 1 × 1 PNG: a screenshot as small as it gets. */
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

/**
 * What a script does: a feedback route with the token, without a browser (the test's own request
 * context, which keeps no connection open after the test).
 */
async function feedbackRoute(request: APIRequestContext, server: Server, method: 'GET' | 'POST', path: string) {
  return request.fetch(path, { method, headers: { Authorization: `Bearer ${server.feedbackToken}` } });
}

/** The number of the item the thanks names ("Feedback Nr. 27 · gesendet um 08:00"). */
async function sentNumber(page: Page): Promise<string> {
  const meta = page.getByTestId('feedback.sent.meta');
  await expect(meta).toHaveText(/^Feedback Nr\. \d+ · gesendet um 08:00$/);
  return /Nr\. (\d+)/.exec((await meta.textContent()) ?? '')![1]!;
}

test.describe('UJ-13 feedback on a test build', () => {
  test("a tester's own feedback list updates live @UJ-13.S9", async ({
    page,
    newPage,
    server,
    mail,
    shot,
    request,
  }) => {
    const karin = seed.people.karin;
    await signIn(page, server, mail, karin.email);
    // Someone else's item, which must never show in her list.
    const other = await newPage();
    await signIn(other, server, mail, seed.people.mirjam.email);
    const rpc = await rawRpc(other.request, server.url);
    try {
      await firstValueFrom(
        rpc.transport.request(FeedbackServiceDefinition, FeedbackServiceDefinition.methods.send, {
          note: 'Von jemand anderem',
          route: '/',
          locale: 'de-CH',
          viewport: '390 × 844',
          image: undefined,
        }),
      );
    } finally {
      rpc.close();
    }

    // The second browser: Karin has Mein Feedback open.
    const second = await newPage();
    await signIn(second, server, mail, karin.email);
    await second.getByTestId('shell.feedback.open').click();
    const mine = second.getByTestId('feedback.mine');
    await expect(mine.getByRole('heading', { name: 'Mein Feedback' })).toBeVisible();
    await expect(second.getByTestId('feedback.mine.empty')).toHaveText('Du hast noch kein Feedback gesendet.');
    await shot('UJ-13.S9', 'Feedback', second);

    // The first browser sends a new item.
    await page.getByTestId('shell.feedback.open').click();
    await page.getByTestId('feedback.note').fill('Bitte den Schulnamen grösser anzeigen.');
    await page.getByTestId('feedback.send').click();
    await expect(page.getByTestId('feedback.sent.title')).toHaveText('Danke für dein Feedback');
    const number = await sentNumber(page);

    // Live in the second browser: Offen, with its number and time; only her own item.
    const item = second.getByTestId('feedback.mine.item');
    await expect(item).toHaveCount(1);
    await expect(item.getByTestId('feedback.mine.note')).toHaveText('Bitte den Schulnamen grösser anzeigen.');
    await expect(item.getByTestId('feedback.mine.status')).toHaveText('Offen');
    await expect(item.getByTestId('feedback.mine.meta')).toHaveText(`Nr. ${number} · Heute, 08:00 · Seite «/»`);
    await shot('UJ-13.S9', 'Feedback', second);

    // A script closes it with the commit; the second browser shows it live as Erledigt.
    const closed = await feedbackRoute(request, server, 'POST', `/feedback/${number}/close?ref=3f2a91c`);
    expect(closed.status()).toBe(200);
    await expect(item.getByTestId('feedback.mine.status')).toHaveText('Erledigt');
    await expect(item.getByTestId('feedback.mine.meta')).toHaveText(
      `Nr. ${number} · Heute, 08:00 · erledigt in Build 3f2a91c`,
    );
    await expect(item).toHaveCount(1);
    await shot('UJ-13.S9', 'Feedback', second);
  });

  test('cancelling stores nothing, and a note without an image is confirmed without one @UJ-13.E6', async ({
    page,
    request,
    server,
    mail,
    shot,
  }) => {
    await signIn(page, server, mail, seed.people.karin.email);
    await page.getByTestId('shell.feedback.open').click();
    const sheet = page.getByTestId('feedback.sheet');
    await expect(sheet.getByRole('heading', { name: 'Feedback zur Testversion' })).toBeVisible();
    // What is sent along.
    await expect(page.getByTestId('feedback.context.page')).toHaveText('/');
    await expect(page.getByTestId('feedback.context.locale')).toHaveText('de-CH');
    await expect(page.getByTestId('feedback.context.viewport')).toHaveText('1280 × 800');
    await expect(page.getByTestId('feedback.context.build')).not.toBeEmpty();

    // An image is attached, then removed, then the form is cancelled.
    await page.getByTestId('feedback.note').fill('Wird nicht gesendet.');
    await page.getByTestId('feedback.image.input').setInputFiles({
      name: 'bildschirm-start.png',
      mimeType: 'image/png',
      buffer: PNG,
    });
    await expect(page.getByTestId('feedback.image.name')).toHaveText('bildschirm-start.png');
    await expect(page.getByTestId('feedback.image.size')).toHaveText('1 KB');
    await shot('UJ-13.E6', 'Feedback');
    await page.getByTestId('feedback.image.remove').click();
    await expect(page.getByTestId('feedback.image.add')).toBeVisible();
    await page.getByTestId('feedback.cancel').click();
    await expect(sheet).toHaveCount(0);
    await expect(page.getByTestId('shell.feedback.open')).toBeVisible();

    // Abbrechen stored nothing.
    await server.quiesce();
    const before = await feedbackRoute(request, server, 'GET', '/feedback/export');
    expect(await before.text()).toContain('No open items.');

    // Later: a note without an image.
    await page.getByTestId('shell.feedback.open').click();
    await expect(page.getByTestId('feedback.note')).toHaveValue('');
    await page.getByTestId('feedback.note').fill('Der Knopf ist schwer zu finden.');
    await page.getByTestId('feedback.send').click();
    await expect(page.getByTestId('feedback.sent.title')).toHaveText('Danke für dein Feedback');
    await expect(page.getByTestId('feedback.sent.text')).toHaveText(
      'Deine Notiz ist gespeichert, zusammen mit Seite, Build, Sprache und Bildschirmgrösse.',
    );
    await expect(page.getByTestId('feedback.sent.text')).not.toContainText('deinem Bild');
    const number = await sentNumber(page);
    await shot('UJ-13.E6', 'Feedback');

    // Stored without an image.
    const export_ = await (await feedbackRoute(request, server, 'GET', '/feedback/export')).text();
    expect(export_).toContain(`## Feedback ${number}\n`);
    expect(export_).toContain('> Der Knopf ist schwer zu finden.');
    expect(export_).toContain('- Image: none');
    expect(export_).not.toContain('Wird nicht gesendet.');

    // Zurück zur Seite closes the sheet.
    await page.getByTestId('feedback.back').click();
    await expect(sheet).toHaveCount(0);
  });
});
