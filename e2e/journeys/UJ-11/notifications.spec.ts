import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  SetGuardianFlagsRequest,
  LinkGuardianRequest,
  MasterDataServiceDefinition,
  PersonKind,
  PersonStatus,
} from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { moveCoach } from '../../fixtures/deputy';
import type { Server } from '../../fixtures/harness';
import { acceptInvitation, invite } from '../../fixtures/invitation';
import { signIn, useSession } from '../../fixtures/login';
import type { Mail } from '../../fixtures/mail';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-11: the notification list (slice 1A.9). The office changes something on its pages or by raw RPC
// (the change itself is the step of UJ-17); the people concerned sign in for real in contexts of
// their own and follow live: the bell counts the unread entries, the list (board Notifications)
// says what changed, who did it and when, and an entry is listed only while its reader may still
// see its subject.

const roster = seed.roster;
const karin = seed.people.karin;
const mirjam = seed.people.mirjam;
const lukas = seed.people.lukas;
const nora = roster.students.find((s) => s.persona === seed.people.nora.persona)!;
const elin = roster.students.find((s) => s.externalId === roster.cast.elin)!;
const leo = roster.students.find((s) => s.name === 'Leo Keller')!;
const petra = roster.staff.find((s) => s.name === 'Petra Lang')!;
const { lina, anna, daniel, milan, jana } = roster.additions;
const by = `${karin.name} (Schulleitung)`;
const people = MasterDataServiceDefinition;

/** The neutral email of a notice: the topic and a link, no child or coach named. */
const noticeSubject = `Neue Mitteilung von ${seed.school.name}`;
async function notices(mail: Mail, email: string) {
  return (await mail.to(email)).filter((m) => m.subject === noticeSubject);
}

/** "Heute, HH:mm" of the server's clock now (Europe/Zurich). */
async function today(server: Server): Promise<string> {
  const time = new Intl.DateTimeFormat('de-CH', {
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    timeZone: 'Europe/Zurich',
  }).format(await server.clock.now());
  return `Heute, ${time}`;
}

/** A student's ID by her name, as the office's list has it. */
async function studentId(rpc: RawRpc, firstName: string, lastName: string): Promise<string> {
  const list = await firstValueFrom(
    rpc.transport.request(people, people.methods.listPeople, {
      kind: PersonKind.PERSON_KIND_STUDENT,
      query: lastName,
      classId: '',
      status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
      limit: 100,
      siteId: '',
    }),
  );
  return list.rows.find((r) => r.firstName === firstName && r.lastName === lastName)!.id;
}

/** Opens the notification list with the bell. */
async function openList(page: Page): Promise<void> {
  await page.getByTestId('shell.bell').click();
  await expect(page).toHaveURL('/notifications');
  await expect(page.getByTestId('notifications.list').or(page.getByTestId('notifications.empty'))).toBeVisible();
}

test.describe('UJ-11 the notification list', () => {
  test('what changed and who did it: the bells count live, opening marks read @UJ-11.S17 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const message = 'Lukas Meier übernimmt die Basisstufe.';
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    try {
      // Nora accepts her invitation; Mirjam signs in. Both have no notices yet.
      await invite(rpc, [await studentId(rpc, nora.firstName, nora.lastName)]);
      const noraPage = await newPage();
      await acceptInvitation(noraPage, server, mail, nora.email);
      const mirjamPage = await newPage();
      await signIn(mirjamPage, server, mail, mirjam.email);
      for (const p of [noraPage, mirjamPage]) {
        await expect(p.getByTestId('shell.bell')).toHaveAttribute('aria-label', 'Mitteilungen, alle gelesen');
        await expect(p.getByTestId('shell.bell.count')).toHaveCount(0);
      }

      // The school admin moves Nora from Lukas Meier to Petra Lang with a message.
      await page.getByTestId('shell.nav.people').click();
      await page.getByTestId('people.tab.classes').click();
      await page.getByTestId('people.classes.coach').filter({ hasText: lukas.name }).first().click();
      await page
        .getByTestId('people.classes.coachee')
        .filter({ hasText: nora.name })
        .getByTestId('people.classes.coachee.select')
        .check();
      await page.getByTestId('people.classes.target').selectOption({ label: petra.name });
      await page.getByTestId('people.classes.message').fill(message);
      // Before saving, the form names who will be told.
      await expect(page.getByTestId('people.classes.effect')).toHaveText(
        `${nora.firstName}, ihre Eltern und beide Coaches werden informiert.`,
      );
      await shot('UJ-11.S17', 'Classes');
      await page.getByTestId('people.classes.move').click();
      await expect(page.getByTestId('people.classes.outcome')).toHaveText(
        `1 Coachee zu ${petra.name} verschoben. Die Änderung steht im Protokoll.`,
      );
      const when = await today(server);

      // Live, the bells of Mirjam and Nora count 1 unread.
      for (const p of [mirjamPage, noraPage]) {
        await expect(p.getByTestId('shell.bell.count')).toHaveText('1');
        await expect(p.getByTestId('shell.bell')).toHaveAttribute('aria-label', 'Mitteilungen, 1 ungelesen');
      }

      // Mirjam opens the bell: what changed, who, when and the message.
      await openList(mirjamPage);
      const entry = mirjamPage.getByTestId('notifications.entry');
      await expect(entry).toHaveCount(1);
      await expect(entry.getByTestId('notifications.entry.what')).toHaveText(
        `Coach von ${nora.firstName}: ${lukas.name} → ${petra.name}`,
      );
      await expect(entry.getByTestId('notifications.entry.topic')).toHaveText('Coach-Wechsel');
      await expect(entry.getByTestId('notifications.entry.by')).toHaveText(by);
      await expect(entry.getByTestId('notifications.entry.when')).toHaveText(when);
      await expect(entry.getByTestId('notifications.entry.message')).toHaveText(`«${message}»`);
      await expect(entry.getByTestId('notifications.entry.state')).toHaveText('Neu');
      await expect(entry).toHaveAttribute('data-unread', 'true');
      await expect(mirjamPage.getByTestId('notifications.unread')).toHaveText('1 ungelesen');
      await shot('UJ-11.S17', 'Notifications', mirjamPage);

      // Opening it leads to the child's overview and marks it read: the count drops.
      await entry.getByTestId('notifications.entry.open').click();
      await expect(mirjamPage.getByTestId('notice.what')).toHaveText(
        `Coach von ${nora.firstName}: ${lukas.name} → ${petra.name}`,
      );
      await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveCount(0);
      await mirjamPage.getByTestId('notice.go').click();
      await expect(mirjamPage).toHaveURL('/');
      await expect(mirjamPage.getByTestId('shell.child.name')).toContainText([nora.name]);
      await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveCount(0);
      await expect(noraPage.getByTestId('shell.bell.count')).toHaveText('1');

      // Nora's own entry names her coach.
      await openList(noraPage);
      await expect(noraPage.getByTestId('notifications.entry.what')).toHaveText(
        `Dein Coach: ${lukas.name} → ${petra.name}`,
      );
      await shot('UJ-11.S17', 'Notifications', noraPage);

      // A later change comes first; the read entry stays, marked read.
      await moveCoach(rpc, [await studentId(rpc, leo.firstName, leo.lastName)], petra.name);
      await openList(mirjamPage);
      await expect(mirjamPage.getByTestId('notifications.entry.what')).toHaveText([
        `Coach von ${leo.firstName}: ${leo.coach} → ${petra.name}`,
        `Coach von ${nora.firstName}: ${lukas.name} → ${petra.name}`,
      ]);
      await expect(mirjamPage.getByTestId('notifications.entry.state')).toHaveText(['Neu', 'Gelesen']);
      await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveText('1');
      await shot('UJ-11.S17', 'Notifications', mirjamPage);
      // All read at once.
      await mirjamPage.getByTestId('notifications.readAll').click();
      await expect(mirjamPage.getByTestId('notifications.entry.state')).toHaveText(['Gelesen', 'Gelesen']);
      await expect(mirjamPage.getByTestId('notifications.unread')).toHaveText('Alles gelesen');
      await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveCount(0);
    } finally {
      rpc.close();
    }

    // Lukas Meier has his own entry; the school admin, who made the change, has none.
    const lukasPage = await newPage();
    await useSession(lukasPage, 'lukas');
    await expect(lukasPage.getByTestId('shell.bell.count')).toHaveText('2');
    await openList(lukasPage);
    await expect(lukasPage.getByTestId('notifications.entry.what')).toHaveText([
      `Coach von ${leo.name}: ${leo.coach} → ${petra.name}`,
      `Coach von ${nora.name}: ${lukas.name} → ${petra.name}`,
    ]);
    await expect(page.getByTestId('shell.bell.count')).toHaveCount(0);
    await openList(page);
    await expect(page.getByTestId('notifications.empty')).toContainText('Noch keine Mitteilungen.');

    // One neutral email per recipient (Sofort): topic and link, no child and no coach named.
    await server.quiesce();
    for (const address of [mirjam.email, nora.email, lukas.email, petra.email]) {
      const got = await notices(mail, address);
      expect(got.length, address).toBeGreaterThanOrEqual(1);
      expect(got[got.length - 1]!.text).toContain('Mitteilung für dich: Coach-Wechsel.');
      for (const name of [nora.lastName, lukas.lastName, 'Lang', message])
        expect(got[got.length - 1]!.text).not.toContain(name);
    }
    // Petra Lang has her own entry: one email for the move of Nora (and one for Leo's).
    expect(await notices(mail, petra.email)).toHaveLength(2);
    expect(await notices(mail, karin.email)).toEqual([]);
  });

  test('an info-only father gets nothing about his child @UJ-11.E13', async ({ page, newPage, server, mail, shot }) => {
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    const annaPage = await newPage();
    const danielPage = await newPage();
    try {
      // The office adds Lina Graf with her mother Anna and her father Daniel, whose link is info-only.
      const classes = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
      const created = await firstValueFrom(
        rpc.transport.request(people, people.methods.createStudent, {
          idempotencyKey: crypto.randomUUID(),
          firstName: lina.firstName,
          lastName: lina.lastName,
          birthDate: undefined,
          enteredOn: undefined,
          locale: 'de-CH',
          email: '',
          grade: lina.grade!,
          classId: classes.classes.find((c) => c.name === lina.class)!.id,
          coachUserId: '',
          guardians: [anna, daniel].map((g) => ({
            firstName: g.firstName,
            lastName: g.lastName,
            email: g.email!,
            trialAddress: false,
          })),
        }),
      );
      const person = await firstValueFrom(rpc.transport.request(people, people.methods.getPerson, { id: created.id }));
      const guardian = (name: string) => person.person!.guardians.find((g) => g.name === name)!.guardianId;
      await firstValueFrom(
        rpc.transport.request(
          people,
          people.methods.setGuardianFlags,
          SetGuardianFlagsRequest.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            reason: 'Entscheid vom Januar',
            studentId: created.id,
            guardianId: guardian(daniel.name),
            flags: {
              custody: false,
              academicView: false,
              billing: false,
              pickup: false,
              consentAuthority: false,
              infoOnly: true,
            },
          }),
        ),
      );
      await invite(rpc, [guardian(anna.name), guardian(daniel.name)]);
      await acceptInvitation(annaPage, server, mail, anna.email!);
      await acceptInvitation(danielPage, server, mail, daniel.email!);
      await expect(danielPage.getByTestId('shell.child.infoOnly')).toHaveCount(1);

      // The school admin changes Lina's coach while Daniel is signed in.
      const before = roster.classes.find((c) => c.name === lina.class)!.classTeacher;
      await moveCoach(rpc, [created.id], petra.name);

      // Anna: an entry and an email. Daniel: none of either.
      await expect(annaPage.getByTestId('shell.bell.count')).toHaveText('1');
      await openList(annaPage);
      await expect(annaPage.getByTestId('notifications.entry.what')).toHaveText([
        `Coach von ${lina.firstName}: ${before} → ${petra.name}`,
      ]);
      await expect(annaPage.getByTestId('notifications.entry.by')).toHaveText([by]);
      await expect(annaPage.getByTestId('notifications.entry.message')).toHaveCount(0);
      await shot('UJ-11.E13', 'Notifications', annaPage);
      await openList(danielPage);
      await expect(danielPage.getByTestId('notifications.empty')).toContainText('Noch keine Mitteilungen.');
      await expect(danielPage.getByTestId('notifications.entry')).toHaveCount(0);
      await expect(danielPage.getByTestId('shell.bell.count')).toHaveCount(0);
      await shot('UJ-11.E13', 'Notifications', danielPage);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    expect(await notices(mail, daniel.email!)).toEqual([]);
    const [neutral, ...more] = await notices(mail, anna.email!);
    expect(more).toEqual([]);
    // The email names the topic only: no child, no coach, no detail.
    expect(neutral!.text).toContain('Mitteilung für dich: Coach-Wechsel.');
    for (const word of [lina.firstName, lina.lastName, petra.name, 'Lang']) expect(neutral!.text).not.toContain(word);
  });

  test('an unlinked guardian’s earlier notices about the child disappear @UJ-11.E14', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjamPage = await newPage();
    await signIn(mirjamPage, server, mail, mirjam.email);
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    const elinId = await studentId(rpc, elin.firstName, elin.lastName);
    try {
      // By mistake the school admin links Mirjam to Elin; then Elin gets another coach.
      await firstValueFrom(
        rpc.transport.request(
          people,
          people.methods.linkGuardian,
          LinkGuardianRequest.fromPartial({
            idempotencyKey: crypto.randomUUID(),
            studentId: elinId,
            firstName: mirjam.firstName,
            lastName: mirjam.lastName,
            email: mirjam.email,
            flags: {
              custody: true,
              academicView: true,
              billing: false,
              pickup: false,
              consentAuthority: false,
              infoOnly: false,
            },
          }),
        ),
      );
      await moveCoach(rpc, [elinId], petra.name);
    } finally {
      rpc.close();
    }

    // Two entries about Elin in her list.
    await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveText('2');
    await openList(mirjamPage);
    const what = mirjamPage.getByTestId('notifications.entry.what');
    await expect(what).toHaveText([
      `Coach von ${elin.firstName}: ${elin.coach} → ${petra.name}`,
      `${elin.name} ist jetzt mit deinem Konto verknüpft. Deine Rechte: Sorgerecht, Schulisches`,
    ]);
    const addresses = await mirjamPage
      .getByTestId('notifications.entry.open')
      .evaluateAll((links) => links.map((a) => a.getAttribute('href')!));
    expect(addresses).toHaveLength(2);
    await shot('UJ-11.E14', 'Notifications', mirjamPage);
    // She has the page of one of them open.
    await mirjamPage.goto(addresses[0]!);
    await expect(mirjamPage.getByTestId('notice.what')).toContainText(elin.firstName);

    // The school admin removes the link on Elin's page.
    await page.goto(`/people/${elinId}`);
    const box = page.getByTestId('people.person.guardian').filter({ hasText: mirjam.name });
    await box.getByTestId('people.person.guardian.unlink').click();
    await expect(box).toHaveCount(0);

    // Live: the page empties itself, and only the entry about the removed link is left.
    await expect(mirjamPage.getByTestId('notifications.notFound.title')).toBeVisible();
    await expect(mirjamPage.getByRole('main')).not.toContainText(elin.firstName);
    await openList(mirjamPage);
    await expect(what).toHaveText([`${elin.name} ist nicht mehr mit deinem Konto verknüpft.`]);
    await expect(mirjamPage.getByTestId('notifications.entry.by')).toHaveText([by]);
    await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveText('1');
    await shot('UJ-11.E14', 'Notifications', mirjamPage);
    // The two addresses answer as not found.
    for (const address of addresses) {
      await mirjamPage.goto(address);
      await expect(mirjamPage.getByTestId('notifications.notFound.title')).toHaveText(
        'Diese Mitteilung gibt es nicht.',
      );
    }
    await shot('UJ-11.E14', 'Notifications', mirjamPage);
    await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveText('1');
  });

  test('a child added by hand with her email: Mirjam is told, the new guardian is not @UJ-11.E18', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const mirjamPage = await newPage();
    await signIn(mirjamPage, server, mail, mirjam.email);
    await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveCount(0);
    await useSession(page, 'karin');
    const rpc = await rawRpc(page.request, server.url);
    try {
      // UJ-17.S7: Milan Kovac with Jana Kovac (new) and Mirjam's email as his second guardian.
      const classes = await firstValueFrom(rpc.transport.request(people, people.methods.listClasses, {}));
      await firstValueFrom(
        rpc.transport.request(people, people.methods.createStudent, {
          idempotencyKey: crypto.randomUUID(),
          firstName: milan.firstName,
          lastName: milan.lastName,
          birthDate: undefined,
          enteredOn: undefined,
          locale: 'de-CH',
          email: '',
          grade: milan.grade!,
          classId: classes.classes.find((c) => c.name === milan.class)!.id,
          coachUserId: '',
          guardians: [
            { firstName: jana.firstName, lastName: jana.lastName, email: jana.email!, trialAddress: false },
            { firstName: mirjam.firstName, lastName: mirjam.lastName, email: mirjam.email, trialAddress: false },
          ],
        }),
      );
    } finally {
      rpc.close();
    }

    // Live: one unread; the entry names the child, her rights and who linked him.
    await expect(mirjamPage.getByTestId('shell.bell.count')).toHaveText('1');
    await openList(mirjamPage);
    await expect(mirjamPage.getByTestId('notifications.entry.what')).toHaveText([
      `${milan.name} ist jetzt mit deinem Konto verknüpft. Deine Rechte: Sorgerecht, Schulisches`,
    ]);
    await expect(mirjamPage.getByTestId('notifications.entry.topic')).toHaveText([
      'Verknüpfung und Rechte als Elternteil',
    ]);
    await expect(mirjamPage.getByTestId('notifications.entry.by')).toHaveText([by]);
    await shot('UJ-11.E18', 'Notifications', mirjamPage);
    // Her start page lists Milan too.
    await mirjamPage.getByTestId('notifications.entry.open').click();
    await mirjamPage.getByTestId('notice.go').click();
    await expect(mirjamPage).toHaveURL('/');
    await expect(mirjamPage.getByTestId('shell.child.name')).toContainText([milan.name]);

    // Jana, new and not invited, gets no entry and no email; the school admin gets none.
    await server.quiesce();
    expect(await mail.to(jana.email!)).toEqual([]);
    expect(await notices(mail, mirjam.email)).toHaveLength(1);
    await expect(page.getByTestId('shell.bell.count')).toHaveCount(0);
    await openList(page);
    await expect(page.getByTestId('notifications.entry')).toHaveCount(0);
  });
});
