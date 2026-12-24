import { GrpcStatus } from 'nggorpc';
import { PickupServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/pickup';
import { GuardianFlags, MasterDataServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { ScheduleServiceDefinition } from '../../../frontend/src/gen/schulkern/schedules/v1/schedules';
import { expect, test } from '../../fixtures';
import { FULL, MAEL, RETO, SANDRA, call, day, key, refusal, rights } from '../../fixtures/comm';
import { SECRET, openChild, textOf } from '../../fixtures/family';
import { HALF, childId, flip, openSchedule } from '../../fixtures/half-days';
import { signIn, signInByLink, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { guardianAccepts } from '../../fixtures/week';

// UJ-10.S3 (slice 9B.2, boards PersonEdit, PickupRestrictions, PersonDetail, Guardians, Schedule and Notifications; REQ-CUST-GOV-010,
// REQ-CUST-SAFE-012, REQ-TECH-SEC-009): a court restricts Reto's custody while he has two tabs open. The day is the fixture's, Monday 2027-01-11.

test.describe('UJ-10 custody', () => {
  test('a change of custody takes effect at once, in both open tabs @UJ-10.S3 @phone', async ({
    page,
    server,
    mail,
    newPage,
    newTab,
    shot,
  }) => {
    // Reto is the person of the test's own context, so his second tab shares his session.
    const karin = await newPage();
    await useSession(karin, 'karin');
    await rights(karin, server, RETO.name, MAEL.name, FULL);
    await guardianAccepts(karin, page, server, mail, RETO);
    const sandra = await newPage();
    await signInByLink(sandra, server, mail, SANDRA.email);
    await sandra.goto('/');
    await expect(sandra.getByTestId('shell.child.name')).toHaveText([MAEL.name]);
    const claudia = await newPage();
    await signIn(claudia, server, mail, seed.people.claudia.email);
    await claudia.getByTestId('pickup.search').fill(MAEL.name);
    await expect(claudia.getByTestId('pickup.person.name')).toHaveText([RETO.name, SANDRA.name]);
    const tab = await newTab();
    await openSchedule(tab, MAEL.firstName);
    await tab.getByTestId('schedule.ask').click();
    await flip(tab, HALF.wedAfternoon);
    await tab.getByTestId('schedule.form.reason').fill('Mael bleibt am Mittwoch');
    const mail0 = (await mail.to(SANDRA.email)).length;

    // Nur Information, he keeps Rechnungen, with the reason.
    await openChild(karin, server, MAEL.name);
    const box = karin.getByTestId('people.person.guardian').filter({ hasText: RETO.name });
    await box.getByTestId('people.person.guardian.edit').click();
    for (const right of ['Sorgerecht', 'Schulisches', 'Abholen', 'Einwilligungen'])
      await karin.getByRole('checkbox', { name: right }).uncheck();
    await karin.getByTestId('people.rights.flag.infoOnly').check();
    await expect(karin.getByTestId('people.rights.informed')).not.toBeChecked();
    await karin.getByTestId('people.rights.reason').fill('Gerichtsentscheid vom 08.01.2027');
    await shot('UJ-10.S3', 'PersonEdit', karin);
    await karin.getByTestId('people.rights.save').click();
    await expect(box.getByTestId('people.person.guardian.right')).toHaveText(['Rechnungen', 'Nur Information']);
    await expect(box).toContainText('von Karin Tobler: Gerichtsentscheid vom 08.01.2027');

    // Live in both tabs, and he stays signed in.
    await expect(page.getByTestId('family.justChanged')).toContainText(
      'Deine Rechte für Mael haben sich soeben geändert.',
    );
    await expect(page.getByTestId('family.rights.before')).toHaveText(
      'Sorgerecht, Schulisches, Rechnungen, Abholen, Einwilligungen',
    );
    await expect(page.getByTestId('family.rights.now')).toHaveText('Rechnungen, Nur Information');
    await expect(page.getByTestId('shell.child.infoOnly')).toBeVisible();
    await shot('UJ-10.S3', 'Guardians');
    await expect(tab.getByTestId('schedule.gone')).toContainText('Es wurde nichts gespeichert.');
    await expect(tab.getByTestId('schedule.form')).toHaveCount(0);
    await shot('UJ-10.S3', 'Schedule', tab);
    await expect(claudia.getByTestId('pickup.person.name')).toHaveText([SANDRA.name]);

    // The restriction, from his rights: the child, the person and today stand there already.
    await box.getByTestId('people.person.guardian.edit').click();
    await karin.getByTestId('people.rights.restriction.record').click();
    await expect(karin.getByTestId('restrictions.form.child').locator('option:checked')).toHaveText(MAEL.name);
    await expect(karin.getByTestId('restrictions.form.person').locator('option:checked')).toHaveText(RETO.name);
    await expect(karin.getByTestId('restrictions.form.from')).toHaveValue('11.01.2027');
    await karin.getByTestId('restrictions.form.reference').fill('KESB 2027-014');
    await expect(karin.getByTestId('restrictions.form.effect')).toContainText('Reto Wyss wird nicht informiert');
    await shot('UJ-10.S3', 'PickupRestrictions', karin);
    await karin.getByTestId('restrictions.form.save').click();
    await expect(karin.getByTestId('restrictions.row.title')).toHaveText('Mael Wyss: nicht durch Reto Wyss');
    await expect(claudia.getByTestId('pickup.banner.title')).toHaveText(
      'Abholverbot: Reto Wyss darf Mael nicht abholen.',
    );
    await expect(claudia.getByTestId('pickup.banner.meta')).toHaveText(
      'Gültig ab 11.01.2027, ohne Ende · Dokument KESB 2027-014',
    );
    await shot('UJ-10.S3', 'Guardians', claudia);
    await openChild(karin, server, MAEL.name);
    await expect(karin.getByTestId('pickup.banner.title')).toBeVisible();
    await expect(box.getByTestId('people.person.guardian.restricted')).toHaveText('Abholverbot');
    await shot('UJ-10.S3', 'PersonDetail', karin);

    // Where Mael is, the school tells him by phone; nothing says why.
    await expect(page.getByTestId('family.askSchool')).toContainText('sagt dir die Schule am Telefon');
    await expect(page.getByTestId('shell.child.halfDays')).toHaveCount(0);
    await expect(tab.getByTestId('schedule.askSchool')).toBeVisible();
    await expect(tab.getByTestId('schedule.current')).toHaveCount(0);
    await shot('UJ-10.S3', 'Guardians');
    await page.getByTestId('shell.bell').click();
    const entries = page.getByTestId('notifications.entry.what');
    // The older one is the rights this test gave him at first.
    await expect(entries).toHaveCount(2);
    await expect(entries.first()).toHaveText(
      'Deine Rechte für Mael Wyss: Sorgerecht, Schulisches, Rechnungen, Abholen, Einwilligungen → Rechnungen, Nur Information',
    );
    expect(await textOf(page)).not.toContain('Gerichtsentscheid');
    await shot('UJ-10.S3', 'Notifications');
    for (const who of [page, tab]) expect(await textOf(who)).not.toMatch(SECRET);

    // What he sends all the same is refused, and he reads no restriction by raw RPC.
    const admin = await rawRpc(karin.request, server.url);
    const mael = await childId(admin, MAEL.name).finally(() => admin.close());
    const schedule = { studentId: mael, halfDays: '1111111111', effectiveFrom: day(2027, 1, 18), reason: 'x' };
    expect(
      await refusal(
        call(page, server, ScheduleServiceDefinition, 'requestScheduleChange', { idempotencyKey: key(), ...schedule }),
      ),
    ).toBe(`${GrpcStatus.PERMISSION_DENIED}:student`);
    expect(await refusal(call(page, server, ScheduleServiceDefinition, 'getSchedule', { studentId: mael }))).toBe(
      `${GrpcStatus.PERMISSION_DENIED}:student`,
    );
    for (const method of ['listPickupRestrictions', 'getPickupList'] as const)
      expect(await refusal(call(page, server, PickupServiceDefinition, method, {}))).toContain(
        `${GrpcStatus.PERMISSION_DENIED}:`,
      );

    // Sandra is not told; her timetable is as it was. A notice about Mael reaches her and not him.
    await expect(sandra.getByTestId('shell.bell.count')).toHaveCount(0);
    const { person } = await call(karin, server, MasterDataServiceDefinition, 'getPerson', { id: mael });
    await call(karin, server, MasterDataServiceDefinition, 'setGuardianFlags', {
      idempotencyKey: key(),
      reason: 'Entscheid vom Januar',
      studentId: mael,
      guardianId: person!.guardians.find((g) => g.name === RETO.name)!.guardianId,
      rowVersion: person!.guardians.find((g) => g.name === RETO.name)!.rowVersion,
      flags: GuardianFlags.fromPartial({ infoOnly: true, billing: true }),
      informed: true,
    });
    const { teachers } = await call(karin, server, MasterDataServiceDefinition, 'listClasses', {});
    await call(karin, server, MasterDataServiceDefinition, 'moveCoachees', {
      idempotencyKey: key(),
      studentIds: [mael],
      coachUserId: teachers.find((t) => t.name === 'Petra Lang')!.id,
    });
    await expect(sandra.getByTestId('shell.bell.count')).toHaveText('1');
    await server.quiesce();
    expect(await mail.to(SANDRA.email)).toHaveLength(mail0 + 1);
    await page.reload();
    await expect(entries).toHaveCount(2);
  });
});
