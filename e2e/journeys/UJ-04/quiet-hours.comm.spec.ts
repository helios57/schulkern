import { LEO, MAEL, RETO, SANDRA, at, auditOf, call, guardianOf, personId, refusal, rights } from '../../fixtures/comm';
import { expect, test } from '../../fixtures';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';
import { MasterDataServiceDefinition, PersonKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { MessageServiceDefinition, RecipientKind } from '../../../frontend/src/gen/schulkern/comm/v1/messages';

// UJ-04.S2, S40 and E60 (slice 8A.3): a message to a teacher waits for the end of her quiet hours, and only who takes part reads it. Boards
// Messages, SettingsSchool and Account.

const { mirjam, lukas } = seed.people;
const RUTH = seed.roster.staff.find((s) => s.name === 'Ruth Ammann')!;
const ANNA = seed.roster.students.find((s) => s.name === 'Anna Nussbaum')!;
const TEXT = 'Leo liest zu Hause kaum noch. Können wir kurz besprechen, was in der Schule hilft?';
/** A small file with the first bytes of a PDF, and `size` bytes behind them. */
const pdf = (name: string, size = 100) => ({
  name,
  mimeType: 'application/pdf',
  buffer: Buffer.concat([Buffer.from('%PDF-1.4\n'), Buffer.alloc(size)]),
});

test.describe('UJ-04 messages', () => {
  test('a message in the evening waits until the morning @UJ-04.S2 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-22T20:15:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/post/messages');
    await expect(teacher.getByTestId('messages.empty')).toBeVisible();

    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post');
    await page.getByTestId('comm.tab.messages').click();
    await page.getByTestId('messages.new').click();
    await page.getByTestId('messages.form.child').selectOption({ label: `${LEO.name} · 3./4. Klasse` });
    await page.getByTestId('messages.form.to').selectOption({ label: `${lukas.name} (Klassenlehrperson, Coach)` });
    await expect(page.getByTestId('messages.form.quiet')).toHaveText(
      `${lukas.name} hat Ruhezeit und erhält die Nachricht morgen um 07:30.`,
    );
    await page.getByTestId('messages.send').click();
    await expect(page.getByText('Bitte gib ein Thema ein')).toBeVisible();
    await page.getByTestId('messages.form.topic').fill('Lesen zu Hause');
    await page.getByTestId('messages.text').fill(TEXT);
    await shot('UJ-04.S2', 'Messages');
    await page.getByTestId('messages.send').click();
    const held = page.getByTestId('thread.message.held');
    await expect(held).toHaveText(`Gespeichert – wird ${lukas.name} morgen um 07:30 zugestellt (Ruhezeit)`);
    await expect(page.getByTestId('thread.with')).toHaveText(`Mit ${lukas.name}.`);
    await shot('UJ-04.S2', 'Messages');

    // Until half past seven he learns nothing: his list stands, and he has neither a notice nor an email.
    await at(server, '2026-09-23T07:29:00+02:00');
    await teacher.reload();
    await expect(teacher.getByTestId('messages.empty')).toBeVisible();
    expect(await mail.to(lukas.email)).toEqual([]);

    await at(server, '2026-09-23T07:30:00+02:00');
    const row = teacher.getByTestId('messages.row');
    await expect(row).toContainText(`${LEO.name}`);
    await expect(row).toContainText(mirjam.name);
    await expect(row.getByTestId('messages.row.new')).toHaveText('Neu');
    await expect(held).toHaveCount(0);
    const [message, ...more] = await mail.to(lukas.email);
    expect(more).toEqual([]);
    expect(message!.text).toContain('Neue Nachricht');
    for (const word of [LEO.firstName, mirjam.firstName, 'Lesen', 'hilft'])
      expect(message!.subject + message!.text).not.toContain(word);
    await row.click();
    await expect(teacher.getByTestId('thread.message')).toContainText(TEXT);
    await expect(teacher.getByTestId('thread.quiet')).toHaveCount(0);
    await shot('UJ-04.S2', 'Messages', teacher);
    await teacher.getByTestId('messages.text').fill('Gerne. Am Donnerstag nach der Schule?');
    await teacher.getByTestId('messages.send').click();
    await expect(page.getByTestId('thread.message')).toHaveCount(2);
    await expect(page.getByTestId('thread.message').last()).toContainText('Am Donnerstag nach der Schule?');
    await expect(teacher.getByRole('link', { name: 'Mitteilungen, alle gelesen' })).toBeVisible();
    await teacher.goto('/notifications');
    await expect(teacher.getByText(`Neue Nachricht zu ${LEO.firstName}.`)).toHaveCount(1);
  });

  test('the school sets quiet hours and files, a teacher his own time @UJ-04.S40 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-22T10:00:00+02:00');
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/account');
    const quiet = teacher.getByTestId('account.quiet');
    await expect(quiet.getByTestId('account.quiet.hours')).toHaveText('Mo–Fr 17:30–07:30 und das ganze Wochenende');
    await quiet.getByTestId('account.quiet.own').click();
    await quiet.getByTestId('account.quiet.from').fill('18:30');
    await quiet.getByTestId('account.quiet.until').fill('');
    await quiet.getByTestId('account.quiet.save').click();
    await expect(quiet.getByTestId('account.quiet.bad')).toBeVisible();
    await quiet.getByTestId('account.quiet.until').fill('07:00');
    await quiet.getByTestId('account.quiet.save').click();
    await expect(quiet.getByTestId('account.quiet.said')).toHaveText(
      'Gespeichert: Mo–Fr 18:30–07:00 und das ganze Wochenende.',
    );
    await shot('UJ-04.S40', 'Account', teacher);

    const admin = await newPage();
    await useSession(admin, 'karin');
    await admin.goto('/settings');
    const now = admin.getByTestId('settings.comm.quiet.value');
    await expect(now).toHaveText('Mo–Fr 17:30–07:30 und das ganze Wochenende');
    await admin.getByTestId('settings.comm.edit').click();
    await admin.getByTestId('settings.comm.quiet.from').fill('17:00');
    await admin.getByTestId('settings.comm.size').fill('10');
    const german = admin.getByTestId('settings.comm.reply').first();
    await expect(german).toHaveValue(
      'Ich bin bis {Datum} abwesend. {Vertretung} vertritt mich, liest mit und antwortet dir.',
    );
    await german.fill('Ich bin bis {Datum} abwesend. {Vertretung} antwortet dir.');
    await shot('UJ-04.S40', 'SettingsSchool', admin);
    await admin.getByTestId('settings.comm.save').click();
    await expect(now).toHaveText('Mo–Fr 17:00–07:30 und das ganze Wochenende');
    await expect(admin.getByTestId('settings.comm.files')).toHaveText('PDF, JPEG, PNG · höchstens 10 MB');
    await admin.getByTestId('settings.comm.edit').click();
    await expect(german).toHaveValue('Ich bin bis {Datum} abwesend. {Vertretung} antwortet dir.');
    await server.quiesce();
    // A teacher without own hours is told; he is not, and his hours stay.
    await expect(quiet.getByTestId('account.quiet.hours')).toHaveText('Mo–Fr 18:30–07:00 und das ganze Wochenende');
    expect((await mail.to(RUTH.email)).map((m) => m.text).join()).toContain('Ruhezeit');
    expect(await mail.to(lukas.email)).toEqual([]);
    const rows = await auditOf(admin, server, 'SETTINGS_CHANGED');
    expect(rows.map((r) => r.field)).toEqual(expect.arrayContaining(['quiet_hours', 'comm', 'auto_replies']));

    // At six in the evening his own hours have not begun: the message is there at once.
    await at(server, '2026-09-22T18:00:00+02:00');
    await teacher.goto('/post/messages');
    await expect(teacher.getByTestId('messages.empty')).toBeVisible();
    await signInByLink(page, server, mail, mirjam.email);
    await page.goto('/post/messages/new');
    await page.getByTestId('messages.form.child').selectOption({ label: `${LEO.name} · 3./4. Klasse` });
    await page.getByTestId('messages.form.to').selectOption({ label: `${lukas.name} (Klassenlehrperson, Coach)` });
    await page.getByTestId('messages.form.topic').fill('Lesetagebuch');
    await page.getByTestId('messages.text').fill('Hier ist das Lesetagebuch.');
    await expect(page.getByTestId('messages.form.quiet')).toHaveCount(0);
    await page.getByTestId('messages.upload').setInputFiles(pdf('Lesetagebuch.pdf', 12 << 20));
    await expect(page.getByTestId('messages.error')).toHaveText(
      'Lesetagebuch.pdf: Diese Datei ist zu gross. Erlaubt sind PDF, JPEG, PNG bis 10 MB.',
    );
    await expect(page.getByTestId('messages.text')).toHaveValue('Hier ist das Lesetagebuch.');
    await expect(page.getByTestId('messages.file')).toHaveCount(0);
    await shot('UJ-04.S40', 'Messages');
    await page.getByTestId('messages.upload').setInputFiles(pdf('Lesetagebuch kurz.pdf'));
    await expect(page.getByTestId('messages.file')).toContainText('Lesetagebuch kurz.pdf');
    await page.getByTestId('messages.send').click();
    await expect(page.getByTestId('thread.message.held')).toHaveCount(0);
    await teacher.getByTestId('messages.row').click();
    const download = teacher.waitForEvent('download');
    await teacher.getByTestId('thread.message.file').click();
    expect((await download).suggestedFilename()).toBe('Lesetagebuch kurz.pdf');
  });

  test('who may read is asked at every moment, and typed text stays in its thread @UJ-04.E60', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await at(server, '2026-09-22T10:00:00+02:00');
    const admin = await newPage();
    await useSession(admin, 'karin');
    const service = MessageServiceDefinition;
    await signInByLink(page, server, mail, SANDRA.email);
    const form = await call(page, server, service, 'getThreadForm', {});
    const teacher = form.recipients.find((r) => r.name === lukas.name)!;
    const start = async (recipient: object, topic: string) =>
      (
        await call(page, server, service, 'startThread', {
          idempotencyKey: crypto.randomUUID(),
          studentId: form.studentId,
          recipient,
          topic,
          text: `Frage zu ${topic}`,
        })
      ).threadId;
    const gym = await start({ kind: teacher.kind, userId: teacher.userId }, 'Turnzeug');
    const office = await start({ kind: RecipientKind.RECIPIENT_KIND_OFFICE }, 'Adresse');

    await page.goto(`/post/messages/${gym}`);
    await page.getByTestId('messages.text').fill('Es ist blau');
    await page.getByTestId('messages.row').filter({ hasText: 'Adresse' }).click();
    await expect(page.getByTestId('thread.topic')).toHaveText('Adresse');
    await expect(page.getByTestId('messages.text')).toHaveValue('');
    await page.getByTestId('messages.row').filter({ hasText: 'Turnzeug' }).click();
    await expect(page.getByTestId('thread.topic')).toHaveText('Turnzeug');
    await expect(page.getByTestId('messages.text')).toHaveValue('Es ist blau');

    const reto = await newPage();
    await guardianAccepts(admin, reto, server, mail, RETO);
    const ruth = await newPage();
    await signIn(ruth, server, mail, RUTH.email);
    for (const stranger of [reto, ruth]) {
      expect(await refusal(call(stranger, server, service, 'getThread', { threadId: gym }))).toBe('7:thread');
      const answer = { idempotencyKey: crypto.randomUUID(), threadId: office, text: 'x' };
      expect(await refusal(call(stranger, server, service, 'sendMessage', answer))).toBe('7:thread');
    }

    await rights(admin, server, SANDRA.name, MAEL.name, { infoOnly: true });
    await expect(page.getByTestId('thread.gone')).toContainText('Dieses Gespräch gibt es für dich nicht.');
    await expect(page.getByTestId('thread.message')).toHaveCount(0);
    await expect(page.getByTestId('messages.empty')).toBeVisible();
    await shot('UJ-04.E60', 'Messages');
    const lukasPage = await newPage();
    await useSession(lukasPage, 'lukas');
    await lukasPage.goto(`/post/messages/${gym}`);
    await expect(lukasPage.getByTestId('thread.message')).toContainText('Frage zu Turnzeug');
    await expect(lukasPage.getByTestId('thread.closed')).toContainText('Diese Person kann hier nicht mehr lesen.');
    await expect(lukasPage.getByTestId('messages.send')).toHaveCount(0);
    await shot('UJ-04.E60', 'Messages', lukasPage);

    // Anna's mother wrote to the coach, and the class teacher reads along. Anna gets another coach while the page is open.
    const mother = await newPage();
    await signInByLink(mother, server, mail, guardianOf(ANNA.name).email);
    const anna = await call(mother, server, service, 'getThreadForm', {});
    const who = (name: string) => anna.recipients.find((r) => r.name === name)!;
    const { threadId } = await call(mother, server, service, 'startThread', {
      idempotencyKey: crypto.randomUUID(),
      studentId: anna.studentId,
      recipient: { kind: RecipientKind.RECIPIENT_KIND_TEACHER, userId: who(RUTH.name).userId },
      coTeacherId: who(lukas.name).userId,
      topic: 'Pausen',
      text: 'Anna ist oft allein.',
    });
    await mother.goto(`/post/messages/${threadId}`);
    await expect(mother.getByTestId('thread.with')).toHaveText(`Mit ${RUTH.name}. Es lesen mit: ${lukas.name}.`);
    await call(admin, server, MasterDataServiceDefinition, 'moveCoachees', {
      idempotencyKey: crypto.randomUUID(),
      studentIds: [await personId(admin, server, PersonKind.PERSON_KIND_STUDENT, ANNA.name)],
      coachUserId: await personId(admin, server, PersonKind.PERSON_KIND_STAFF, 'Petra Lang'),
    });
    await expect(mother.getByTestId('thread.former')).toHaveText(
      `${RUTH.name} ist nicht mehr zuständig und liest hier nicht mehr. Es lesen jetzt: ${lukas.name}.`,
    );
    await expect(mother.getByTestId('messages.row')).toContainText(lukas.name);
    await shot('UJ-04.E60', 'Messages', mother);
    expect(await refusal(call(ruth, server, service, 'getThread', { threadId }))).toBe('7:thread');
  });
});
