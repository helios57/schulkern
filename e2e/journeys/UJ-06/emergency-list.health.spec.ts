import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ContactListServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/lists';
import { MasterDataServiceDefinition as master, PhoneKind } from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import {
  DIABETES,
  EPILEPSY,
  agreeToList,
  onList,
  openEmergencyList,
  tryEmergencyList,
  writeImportant,
} from '../../fixtures/emergency-list';
import { pdfPages, pdfText } from '../../fixtures/exports';
import {
  MIRJAM_PHONE,
  confirmFactor,
  filterChild,
  accessRows,
  openHealth,
  studentId,
  withRpc,
} from '../../fixtures/health';
import { SANDRA_EMAIL, download, guardianId, setUpPlaces } from '../../fixtures/lists';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.S82 to S84, E80: the emergency list to hang up, with whom to call and what is important about each child (slice 9B.16, feature health;
// REQ-CUST-GOV-071; boards EmergencyList, EmergencyListPdf, HealthProfile, SettingsSchool, Dashboard, AuditTrail, HealthAccessLog). A person the child is not handed over to, and one's own child: Go tests of
// domain/health.

const { mirjam, claudia, thomas, elena, marc } = seed.people;
const ASK = 'im Sekretariat nachfragen';

test('without the consent of the parents the list says to ask, with it the text stands there @UJ-06.S82 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await setUpPlaces(admin, server);
  await withRpc(admin, server, async (rpc) => {
    await writeImportant(rpc, await studentId(rpc, 'Leo Keller'), DIABETES);
    await writeImportant(rpc, await studentId(rpc, 'Mael Wyss'), EPILEPSY);
  });

  // Claudia of the care staff finds every child, with the numbers of the telephone list.
  await signIn(page, server, mail, claudia.email);
  await openEmergencyList(page);
  await expect(page.getByTestId('emergencyList.day')).toHaveText('11.01.2027');
  await expect(onList(page, 'Keller Leo').getByTestId('emergencyList.ask')).toHaveText(ASK);
  await expect(onList(page, 'Keller Leo')).toContainText('Mirjam');
  await expect(onList(page, 'Keller Leo').getByRole('link', { name: MIRJAM_PHONE })).toHaveAttribute(
    'href',
    `tel:${seed.health.mirjamPhone}`,
  );

  // Mirjam agrees once; the open list follows live, and Mael's says to ask on.
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await openHealth(parent, 'Leo');
  await expect(parent.getByTestId('important.agree.meta')).toContainText('Ohne deine Zustimmung');
  await parent.getByTestId('important.agree').check();
  await expect(parent.getByTestId('important.agree.meta')).toContainText('Zugestimmt am 11.01.2027 von Mirjam Keller');
  await shot('UJ-06.S82', 'HealthProfile', parent);
  await expect(onList(page, 'Keller Leo').getByTestId('important.shown')).toHaveText(DIABETES);
  await expect(onList(page, 'Wyss Mael').getByTestId('emergencyList.ask')).toHaveText(ASK);

  // The filters: only what matters, the site, the class, and by first name.
  await page.getByTestId('emergencyList.only').check();
  await expect(page.getByTestId('emergencyList.count')).toHaveText('2 Kinder');
  await expect(page.getByTestId('emergencyList.name')).toHaveText(['Keller Leo', 'Wyss Mael']);
  await shot('UJ-06.S82', 'EmergencyList');
  await page.getByTestId('emergencyList.only').uncheck();
  await page.getByTestId('lists.filter.site').selectOption({ label: seed.grids.sites[1]!.name });
  await page.getByTestId('emergencyList.class').selectOption({ label: '3./4. Klasse' });
  const names = page.getByTestId('emergencyList.name');
  const last = await names.allTextContents();
  await page.getByTestId('emergencyList.sort').selectOption({ label: 'Vorname' });
  const first = (n: string) => n.slice(n.lastIndexOf(' ') + 1);
  await expect(names).toHaveText([...last].sort((a, b) => first(a).localeCompare(first(b), 'de-CH')));

  // What she takes back goes from the list at once.
  await parent.getByTestId('important.agree').uncheck();
  await expect(onList(page, 'Keller Leo').getByTestId('emergencyList.ask')).toHaveText(ASK);
});

test('the PDF to hang up has the day, the foot of the school, and leaves a trace @UJ-06.S83 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  const leo = await withRpc(page, server, async (rpc) => {
    const id = await studentId(rpc, 'Leo Keller');
    await writeImportant(rpc, id, DIABETES);
    await writeImportant(rpc, await studentId(rpc, 'Mael Wyss'), EPILEPSY);
    return id;
  });
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await withRpc(parent, server, (rpc) => agreeToList(rpc, leo, true));

  await page.goto('/settings');
  const card = page.getByTestId('settings.emergencyList');
  await expect(card.getByTestId('settings.emergencyList.phone.value')).toHaveText('noch nicht erfasst');
  await expect(card.getByTestId('settings.emergencyList.numbers.value')).toHaveText(
    '144 Sanität · 117 Polizei · 118 Feuerwehr · 145 Tox Info Suisse',
  );
  await expect(card.getByTestId('settings.emergencyList.sentence.value')).toHaveText(
    'Vertraulich: nur für das Team. Nicht dort aufhängen, wo Eltern, Kinder oder Besuch sie lesen können.',
  );
  await card.getByTestId('settings.emergencyList.edit').click();
  await card.getByTestId('settings.emergencyList.phone').fill('044 000');
  await card.getByTestId('settings.emergencyList.save').click();
  await expect(card.getByTestId('settings.emergencyList.failed')).toContainText(
    'Telefonnummer der Schule stimmt nicht',
  );
  await card.getByTestId('settings.emergencyList.phone').fill('044 000 33 00');
  await shot('UJ-06.S83', 'SettingsSchool');
  await card.getByTestId('settings.emergencyList.save').click();
  await expect(card.getByTestId('settings.emergencyList.phone.value')).toHaveText('+41 44 000 33 00');

  // The second factor of the morning is too old by now.
  await server.clock.advance('11m');
  await page.goto('/lists/emergency');
  await page.getByTestId('shell.stepUp.cancel').click();
  await expect(page.getByTestId('emergencyList.shut')).toBeVisible();
  await page.getByTestId('emergencyList.open').click();
  await confirmFactor(page, server, seed.people.karin.email, 'karin');
  await page.getByTestId('emergencyList.only').check();
  await expect(page.getByTestId('emergencyList.name')).toHaveText(['Keller Leo', 'Wyss Mael']);
  // A part of the list, printed from a search, is none to hang up, and the page says so.
  await page.getByTestId('search').fill('leo');
  await expect(page.getByTestId('emergencyList.name')).toHaveText(['Keller Leo']);
  await download(page, 'emergencyList.pdf');
  await expect(page.getByTestId('emergencyList.printed')).toContainText('Er zählt nicht als Aushang.');
  await page.getByTestId('search').fill('');
  const file = await download(page, 'emergencyList.pdf');
  expect(file.name).toBe('notfallliste-2027-01-11.pdf');
  const text = pdfText(file.data);
  for (const word of [
    'Notfallliste vom 11.01.2027',
    'Keller Leo',
    'Traubenzucker im Schulsack',
    'Wyss Mael',
    ASK,
    MIRJAM_PHONE,
    'Schule +41 44 000 33 00',
    '145 Tox Info Suisse',
  ])
    expect(text).toContain(word);
  expect(text).not.toContain('Epilepsie');
  expect(pdfPages(file.data)).toBe(1);
  await expect(page.getByTestId('emergencyList.printed')).toContainText('nur das Team');

  await page.goto('/audit');
  await expect(page.getByTestId('audit.row').first()).toContainText(
    'Notfallliste gedruckt · nur Kinder mit wichtigen Infos · 2 Kinder',
  );
  await shot('UJ-06.S83', 'AuditTrail');
  // The data protection officer finds whose text was read for it, never the text.
  const dpo = await newPage();
  await signIn(dpo, server, mail, marc.email);
  await dpo.goto('/health/access');
  await filterChild(dpo, 'Leo Keller');
  expect((await accessRows(dpo))[0]).toBe('Karin Tobler | Exportiert | Leo Keller | Wichtige Infos | Notfallliste');
  await shot('UJ-06.S83', 'HealthAccessLog', dpo);
});

test('a number changes after the print: the office hears it until the list is printed anew @UJ-06.S84 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  await setUpPlaces(admin, server);
  await useSession(page, 'andrea');
  await openEmergencyList(page);
  await page.getByTestId('lists.filter.site').selectOption({ label: 'Spielhausen' });
  await page.getByTestId('lists.filter.level').selectOption({ label: 'Mittelstufe' });
  await download(page, 'emergencyList.pdf');
  await expect(page.getByTestId('emergencyList.printed')).toBeVisible();
  await expect(page.getByTestId('emergencyList.outdated')).toHaveCount(0);

  const mirjamGetsWork = (number: string) =>
    withRpc(admin, server, async (rpc) => {
      await firstValueFrom(
        rpc.transport.request(master, master.methods.updateGuardianContact, {
          idempotencyKey: crypto.randomUUID(),
          id: await guardianId(rpc, 'Mirjam Keller'),
          address: undefined,
          phones: [{ kind: PhoneKind.PHONE_KIND_WORK, number }],
        }),
      );
    });
  const OLD = 'Notfallliste Spielhausen, Mittelstufe ist nicht mehr aktuell: neu drucken';
  await mirjamGetsWork('044 000 55 66');
  await expect(page.getByTestId('emergencyList.outdated.text')).toHaveText(OLD);
  await shot('UJ-06.S84', 'EmergencyList');
  await admin.goto('/overview');
  await expect(admin.getByTestId('people.dashboard.emergencyList')).toContainText(OLD);
  await expect(admin.getByTestId('people.dashboard.emergencyList')).toContainText(
    'Gedruckt am 11.01.2027 von Andrea Brunner',
  );
  await shot('UJ-06.S84', 'Dashboard', admin);

  // Printed anew, narrowed as it hangs, whatever the page shows now.
  await page.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
  const file = await download(page, 'emergencyList.outdated.print');
  expect(pdfText(file.data)).toContain('+41 44 000 55 66');
  expect(pdfText(file.data)).toContain('Mittelstufe');
  await expect(page.getByTestId('emergencyList.outdated')).toHaveCount(0);
  await expect(admin.getByTestId('people.dashboard.emergencyList')).toHaveCount(0);

  // A new text makes it old too; a list that does not hang any more is forgotten.
  await withRpc(admin, server, async (rpc) => writeImportant(rpc, await studentId(rpc, 'Leo Keller'), DIABETES));
  await expect(page.getByTestId('emergencyList.outdated.text')).toHaveText(OLD);
  await page.getByTestId('emergencyList.outdated.gone').click();
  await expect(page.getByTestId('emergencyList.outdated')).toHaveCount(0);
  await expect(admin.getByTestId('people.dashboard.emergencyList')).toHaveCount(0);

  // Petra is a guardian of Leo too: she reads before the print that hers is no list to hang up, and why; the paper keeps to his name.
  const petra = seed.roster.staff.find((x) => x.name === 'Petra Lang')!;
  await withRpc(admin, server, async (rpc) => {
    const { linkGuardian } = master.methods;
    const [firstName, lastName] = petra.name.split(' ') as [string, string];
    const request = { studentId: await studentId(rpc, 'Leo Keller'), firstName, lastName, email: petra.email };
    await firstValueFrom(
      rpc.transport.request(
        master,
        linkGuardian,
        linkGuardian.requestType.fromPartial({
          idempotencyKey: crypto.randomUUID(),
          ...request,
          flags: { custody: true, academicView: true },
        }),
      ),
    );
  });
  const teacher = await newPage();
  await signIn(teacher, server, mail, petra.email);
  await teacher.goto('/lists/emergency');
  // The list opens on her own site; Leo is at the other one.
  await teacher.getByTestId('lists.filter.site').selectOption({ label: 'Spielhausen' });
  await teacher.getByTestId('lists.filter.level').selectOption({ label: 'Alle Stufen' });
  await teacher.getByTestId('emergencyList.class').selectOption({ label: '3./4. Klasse' });
  await expect(teacher.getByTestId('emergencyList.partly')).toContainText(
    'Bitte eine Person aus dem Team, die Liste zum Aufhängen zu drucken.',
  );
  await shot('UJ-06.S84', 'EmergencyList', teacher);
  const own = pdfText((await download(teacher, 'emergencyList.pdf')).data);
  expect(own).toContain('Keller Leo');
  expect(own).toContain(ASK);
  expect(own).not.toContain('+41 44 000 55 66');
  await expect(teacher.getByTestId('emergencyList.printed')).toContainText('zählt nicht als Aushang');

  // The school shows its teachers only their own sites: the page and the title of the paper say which ones they hold.
  await withRpc(admin, server, async (rpc) => {
    const lists = ContactListServiceDefinition;
    const { version } = await firstValueFrom(rpc.transport.request(lists, lists.methods.getContactRoles, {}));
    await firstValueFrom(
      rpc.transport.request(lists, lists.methods.saveContactListSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: version,
        teachersOwnSite: true,
      }),
    );
  });
  await teacher.reload();
  await expect(teacher.getByTestId('emergencyList.sites')).toContainText('auf dem Ausdruck stehen: Lernwil.');
  expect(pdfText((await download(teacher, 'emergencyList.pdf')).data)).toContain('· Lernwil ·');
});

test('nobody else reads or changes anything, not even by a call of her own @UJ-06.E80', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  const leo = await withRpc(admin, server, async (rpc) => {
    const id = await studentId(rpc, 'Leo Keller');
    await writeImportant(rpc, id, DIABETES);
    return id;
  });
  const NO = GrpcStatus.PERMISSION_DENIED;
  const YES = 'answered';
  const all = (n: number) => Array.from({ length: n }, () => NO);
  // Reading, writing, reporting, agreeing, deciding, the tasks, the list, a print, the foot.
  const expected: [string, (number | string)[]][] = [
    [SANDRA_EMAIL, all(9)],
    [elena.email, all(9)],
    [thomas.email, all(9)],
    [marc.email, all(9)],
    [claudia.email, [...all(6), YES, YES, NO]],
    // Leo's own mother reads, reports over what she sees, and agrees; the text is the school's to write.
    [mirjam.email, [YES, NO, GrpcStatus.ABORTED, YES, ...all(5)]],
  ];
  for (const [email, answers] of expected) {
    const person = await newPage();
    await signIn(person, server, mail, email);
    expect(await withRpc(person, server, (rpc) => tryEmergencyList(rpc, leo)), email).toEqual(answers);
  }
  // A teacher who is not his coach has the list, and on Leo's page nothing to write.
  await signIn(page, server, mail, seed.roster.staff.find((s) => s.name === 'Petra Lang')!.email);
  expect(await withRpc(page, server, (rpc) => tryEmergencyList(rpc, leo))).toEqual([...all(6), YES, YES, NO]);
  await page.goto(`/student/${leo}`);
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Leo Keller');
  await expect(page.getByTestId('important')).toHaveCount(0);
  await shot('UJ-06.E80', 'PersonDetail');
});
