import { LEO, at, call } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { PushService, deliver, holdsSubscription, tap } from '../../fixtures/push';
import { seed } from '../../fixtures/seed';
import { MessageServiceDefinition, RecipientKind } from '../../../frontend/src/gen/schulkern/comm/v1/messages';

// UJ-04.S11 (slice 8A.5; REQ-CUST-COMM-012, REQ-TECH-RPC-009): a push on the one device where it is switched on, without a name. Board Account.

const { mirjam } = seed.people;

test.describe('UJ-04 push', () => {
  const pushes = new PushService();
  test.beforeAll(() => pushes.start());
  test.afterAll(() => pushes.stop());

  test('a new message reaches the one device with push @UJ-04.S11 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-22T10:00:00+02:00');
    await pushes.serve(page, 'phone');
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/account');
    const push = page.getByTestId('account.push');
    const flip = () => page.locator('label', { has: push }).click();
    await expect(push).not.toBeChecked();
    await expect(page.getByTestId('account.push.apple')).toContainText('nur in der App auf dem Home-Bildschirm');
    await flip();
    await expect(page.getByTestId('account.push.status')).toContainText('Push auf diesem Gerät ein.');
    await shot('UJ-04.S11', 'Account');
    // Another device of hers has a switch of its own, and it is off.
    const desktop = await newPage();
    await pushes.serve(desktop, 'desktop');
    await signInByLink(desktop, server, mail, mirjam.email);
    await desktop.goto('/account');
    await expect(desktop.getByTestId('account.push')).not.toBeChecked();
    const before = (await mail.to(mirjam.email)).length;
    // On the phone she is writing to the office.
    await page.goto('/post/messages/new');
    await page.getByTestId('messages.form.topic').fill('Adresse');
    await page.getByTestId('messages.text').fill('Wir ziehen im');

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    const service = MessageServiceDefinition;
    const students = (await call(teacher, server, service, 'getThreadForm', {})).students;
    const studentId = students.find((s) => s.name === LEO.name)!.id;
    const form = await call(teacher, server, service, 'getThreadForm', { studentId });
    const recipient = form.recipients.find(
      (r) => r.kind === RecipientKind.RECIPIENT_KIND_FAMILY && r.name === mirjam.name,
    )!;
    const { threadId } = await call(teacher, server, service, 'startThread', {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      recipient: { kind: recipient.kind, userId: recipient.userId },
      topic: 'Lesen',
      text: 'Leo hat heute sehr schön vorgelesen.',
    });
    await server.quiesce();

    expect(pushes.pushes.map((p) => p.device)).toEqual(['phone']);
    const { text, claims } = pushes.pushes[0]!;
    const { title, url, tag } = JSON.parse(text) as { title: string; url: string; tag: string };
    expect(title).toBe('Neue Nachricht');
    expect(url).toMatch(/^\/notifications\/[\w-]{36}$/);
    for (const word of [LEO.firstName, LEO.lastName, mirjam.firstName, 'Lukas', 'Lesen', 'vorgelesen'])
      expect(text).not.toContain(word);
    expect(claims.aud).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
    expect(claims.sub).toBe(server.url);
    // The email comes as well.
    expect((await mail.to(mirjam.email)).length).toBe(before + 1);
    expect(url).toContain(tag);
    // The device shows it. She taps it: the page stays with what she has typed and offers the way to the conversation.
    const shown = await deliver(page, text);
    await expect.poll(shown).toEqual([{ title: 'Neue Nachricht', url, tag }]);
    expect(await tap(page)).toEqual([]);
    await expect(page.getByTestId('shell.push')).toContainText('Neue Nachricht');
    await expect(page.getByTestId('messages.text')).toHaveValue('Wir ziehen im');
    await shot('UJ-04.S11', 'Messages');
    await page.getByTestId('shell.push.open').click();
    await expect(page.getByTestId('notice.what')).toBeVisible();
    await page.getByTestId('notice.go').click();
    await expect(page).toHaveURL(`/post/messages/${threadId}`);
    await expect(page.getByTestId('shell.push')).toHaveCount(0);
    await expect(page.getByTestId('thread.message')).toContainText('sehr schön vorgelesen');

    // With no window of the portal open, a tap opens one there.
    expect(await tap(page, true)).toEqual([url]);

    // Her cookies have run out on this device. The push comes all the same, and a tap leads to the sign-in.
    await page.context().clearCookies();
    await page.goto('/');
    await expect(page).toHaveURL(/\/login/);
    await call(teacher, server, service, 'sendMessage', {
      idempotencyKey: crypto.randomUUID(),
      threadId,
      text: 'Bis bald.',
    });
    await server.quiesce();
    expect(pushes.pushes.map((p) => p.device)).toEqual(['phone', 'phone']);
    const next = pushes.pushes[1]!.text;
    const again = await deliver(page, next);
    await expect.poll(again).toHaveLength(1);
    await tap(page);
    await expect(page).toHaveURL(/\/login/);
    // After the sign-in she is where the push wanted to lead her.
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/');
    await expect(page).toHaveURL(/\/notifications\/[0-9a-f-]+$/);
    await page.getByTestId('notice.go').click();
    await expect(page).toHaveURL(`/post/messages/${threadId}`);

    // Off again: the next message comes by email alone.
    await page.goto('/account');
    await expect(push).toBeChecked();
    await flip();
    await expect(page.getByTestId('account.push.status')).toHaveText('Gespeichert: Push auf diesem Gerät aus.');
    const mails = (await mail.to(mirjam.email)).length;
    await call(teacher, server, service, 'sendMessage', {
      idempotencyKey: crypto.randomUUID(),
      threadId,
      text: 'Bis morgen.',
    });
    await server.quiesce();
    expect(pushes.pushes).toHaveLength(2);
    expect((await mail.to(mirjam.email)).length).toBe(mails + 1);

    // On once more, and she signs out on the phone: nothing arrives there any more, and the browser holds no subscription.
    await flip();
    await expect(page.getByTestId('account.push.status')).toContainText('Push auf diesem Gerät ein.');
    expect(await holdsSubscription(page)).toBe(true);
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId('shell.account.signout').click();
    await expect(page).toHaveURL(/\/login/);
    await expect.poll(() => holdsSubscription(page)).toBe(false);
    await call(teacher, server, service, 'sendMessage', {
      idempotencyKey: crypto.randomUUID(),
      threadId,
      text: 'Schönes Wochenende.',
    });
    await server.quiesce();
    expect(pushes.pushes).toHaveLength(2);
    expect((await mail.to(mirjam.email)).length).toBe(mails + 2);
  });
});
