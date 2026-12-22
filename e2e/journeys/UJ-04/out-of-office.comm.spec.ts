import type { Page } from '@playwright/test';
import { LEO, at, call, refusal } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { AccountServiceDefinition } from '../../../frontend/src/gen/schulkern/account/v1/account';
import { MessageServiceDefinition, RecipientKind } from '../../../frontend/src/gen/schulkern/comm/v1/messages';

// UJ-04.S8 (slice 8A.4; REQ-CUST-COMM-014): a teacher is away, and a colleague reads and answers for him until his last day. Boards Account and
// Messages.

const { mirjam, lukas } = seed.people;
const RUTH = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
const QUESTION = 'Leo muss am Donnerstag um 10 Uhr zum Zahnarzt. Darf er danach direkt nach Hause?';
const PRIVATE = 'Leo schläft schlecht, seit sein Grossvater krank ist.';
const AUTOMATIC = `Ich bin bis 12.11.2026 abwesend. ${RUTH.name} vertritt mich, liest mit und antwortet dir.`;

test.describe('UJ-04 out of office', () => {
  test('a colleague reads and answers until the last day @UJ-04.S8 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    // What the mother wrote to him alone before.
    await at(server, '2026-11-05T10:00:00+01:00');
    await signInByLink(page, server, mail, mirjam.email);
    const service = MessageServiceDefinition;
    const form = await call(page, server, service, 'getThreadForm', {});
    const { threadId: running } = await call(page, server, service, 'startThread', {
      idempotencyKey: crypto.randomUUID(),
      studentId: form.students.find((x) => x.name === LEO.name)!.id,
      recipient: {
        kind: RecipientKind.RECIPIENT_KIND_TEACHER,
        userId: form.recipients.find((r) => r.name === lukas.name)!.userId,
      },
      topic: 'Schlaf',
      text: PRIVATE,
    });
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/account');
    const away = teacher.getByTestId('account.away');
    await away.getByTestId('account.away.new').click();
    await away.getByTestId('account.away.first').fill('09.11.2026');
    await away.getByTestId('account.away.last').fill('12.11.2026');
    await away.getByTestId('account.away.save').click();
    await expect(away.getByText('Bitte wähle, wer dich vertritt.')).toBeVisible();
    await away.getByTestId('account.away.delegate').selectOption({ label: RUTH.name });
    await expect(away.getByText('Bitte wähle, wer dich vertritt.')).toHaveCount(0);
    await expect(away.getByTestId('account.away.preview')).toHaveText(AUTOMATIC);
    await expect(away.getByTestId('account.away.told')).toHaveText(
      `${RUTH.name} wird informiert, jetzt und wenn die Vertretung endet.`,
    );
    await shot('UJ-04.S8', 'Account', teacher);
    await away.getByTestId('account.away.save').click();
    await expect(away.getByTestId('account.away.now')).toContainText('09.11.2026 bis 12.11.2026');
    await expect(away.getByTestId('account.away.now')).toContainText(RUTH.name);
    await server.quiesce();

    const mailed = (await mail.to(lukas.email)).length;

    await at(server, '2026-11-10T09:20:00+01:00');
    const ruth = await newPage();
    await signIn(ruth, server, mail, RUTH.email);
    await ruth.goto('/post/messages');
    await expect(ruth.getByTestId('messages.deputy')).toContainText(`Du vertrittst ${lukas.name} bis 12.11.2026.`);
    await expect(ruth.getByTestId('messages.empty')).toBeVisible();

    await page.goto('/post/messages/new');
    await page.getByTestId('messages.form.child').selectOption({ label: `${LEO.name} · 3./4. Klasse` });
    await page.getByTestId('messages.form.to').selectOption({ label: `${lukas.name} (Klassenlehrperson, Coach)` });
    await expect(page.getByTestId('messages.form.quiet')).toHaveText(
      `${lukas.name} ist bis 12.11.2026 abwesend. ${RUTH.name} liest und antwortet.`,
    );
    await page.getByTestId('messages.form.topic').fill('Zahnarzttermin');
    await page.getByTestId('messages.text').fill(QUESTION);
    await page.getByTestId('messages.send').click();
    const messages = page.getByTestId('thread.message');
    await expect(messages).toHaveCount(2);
    await expect(messages.last()).toContainText(AUTOMATIC);
    await expect(messages.last().getByTestId('thread.message.automatic')).toHaveText('Automatische Antwort');
    await expect(page.getByTestId('thread.with')).toHaveText(`Mit ${lukas.name}, vertreten durch ${RUTH.name}.`);

    // The colleague has it live, and answers under her own name.
    const row = ruth.getByTestId('messages.row');
    await expect(row).toContainText(mirjam.name);
    await expect(row.getByTestId('messages.row.new')).toHaveText('Neu');
    await expect(row.getByTestId('messages.row.deputy')).toHaveText(`In Vertretung von ${lukas.name}`);
    await row.click();
    await expect(ruth.getByTestId('thread.message').first()).toContainText(QUESTION);
    await ruth.getByTestId('messages.text').fill('Das geht in Ordnung. Ich trage es in der Klasse ein.');
    await ruth.getByTestId('messages.send').click();
    await expect(messages).toHaveCount(3);
    await expect(messages.last()).toContainText(RUTH.name);
    await expect(messages.last().getByTestId('thread.message.deputy')).toHaveText(`In Vertretung von ${lukas.name}`);
    await shot('UJ-04.S8', 'Messages');
    const thread = /messages\/([\w-]+)$/.exec(ruth.url())![1]!;
    // In the conversation from before she reads the new message and nothing older.
    await call(page, server, service, 'sendMessage', {
      idempotencyKey: crypto.randomUUID(),
      threadId: running,
      text: 'Es geht ihm besser.',
    });
    await ruth.goto(`/post/messages/${running}`);
    await expect(ruth.getByTestId('thread.earlierOnly')).toHaveText(`Frühere Nachrichten sieht nur ${lukas.name}.`);
    await expect(ruth.getByTestId('thread.message').first()).toContainText('Es geht ihm besser.');
    await expect(ruth.locator('main')).not.toContainText('Grossvater');
    await shot('UJ-04.S8', 'Messages', ruth);
    await server.quiesce();
    expect(await mail.to(lukas.email)).toHaveLength(mailed);

    // On the day after his last one the open page of the colleague empties, and he has the whole conversation.
    await at(server, '2026-11-13T08:00:00+01:00');
    await expect(ruth.getByTestId('thread.gone')).toBeVisible();
    await expect(ruth.getByTestId('thread.message')).toHaveCount(0);
    await ruth.goto('/post/messages');
    await expect(ruth.getByTestId('messages.empty')).toBeVisible();
    await expect(ruth.getByTestId('messages.deputy')).toHaveCount(0);
    expect(await refusal(call(ruth, server, service, 'getThread', { threadId: thread }))).toBe('7:thread');
    const notices = async (who: Page) =>
      (await call(who, server, AccountServiceDefinition, 'listNotifications', { locale: 'de-CH' })).notifications
        .map((n) => n.what)
        .join();
    expect(await notices(ruth)).toContain(`Deine Vertretung von ${lukas.name} ist seit dem 12.11.2026 zu Ende.`);
    expect(await notices(teacher)).toContain(`Die Vertretung durch ${RUTH.name} ist seit dem 12.11.2026 zu Ende.`);
    await teacher.goto(`/post/messages/${thread}`);
    await expect(teacher.getByTestId('thread.message')).toHaveCount(3);
    await expect(teacher.getByTestId('thread.message').last()).toContainText('Das geht in Ordnung.');
  });
});
