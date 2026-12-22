import { LEO, at, call, publishLetters } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { MessageServiceDefinition, RecipientKind } from '../../../frontend/src/gen/schulkern/comm/v1/messages';

// UJ-04.S7 (slice 8A.3): the announcements and the messages are two topics, each with a way of its own. Board Account.

const { mirjam } = seed.people;

test.describe('UJ-04 topics of the communication', () => {
  test('announcements as a digest, messages at once @UJ-04.S7 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-22T10:00:00+02:00');
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/account');
    const topic = (label: string) => page.getByTestId('account.notify.topic').filter({ hasText: label });
    const news = topic('Mitteilungen der Schule');
    const messages = topic('Nachrichten');
    await news.getByTestId('account.notify.choice.DAILY').click();
    await expect(news.getByTestId('account.notify.choice.DAILY')).toHaveAttribute('aria-pressed', 'true');
    await expect(messages.getByTestId('account.notify.choice.IMMEDIATE')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('account.notify')).toContainText(
      'Notfall-Rundmails und Vermisstmeldungen kommen immer',
    );
    await shot('UJ-04.S7', 'Account');
    const before = (await mail.to(mirjam.email)).length;

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await publishLetters(teacher, server, LEO.name, 3);
    const service = MessageServiceDefinition;
    const students = (await call(teacher, server, service, 'getThreadForm', {})).students;
    const studentId = students.find((s) => s.name === LEO.name)!.id;
    const form = await call(teacher, server, service, 'getThreadForm', { studentId });
    await call(teacher, server, service, 'startThread', {
      idempotencyKey: crypto.randomUUID(),
      studentId,
      recipient: form.recipients.find((r) => r.kind === RecipientKind.RECIPIENT_KIND_FAMILY)!,
      topic: 'Turnzeug',
      text: 'Es liegt im Fundbüro.',
    });
    await server.quiesce();
    const now = await mail.to(mirjam.email);
    expect(now.length).toBe(before + 1);
    expect(now[0]!.text).toContain('Neue Nachricht');
    expect(now[0]!.text).not.toContain('Turnzeug');

    await at(server, '2026-09-22T18:00:00+02:00');
    const evening = await mail.to(mirjam.email);
    expect(evening.length).toBe(before + 2);
    expect(evening[0]!.text.match(/- Mitteilungen der Schule/g)).toHaveLength(3);
    expect(evening[0]!.text).not.toContain('Nachricht');
  });
});
