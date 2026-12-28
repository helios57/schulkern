import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { DiagnosisServiceDefinition } from '../../../frontend/src/gen/schulkern/health/v1/diagnoses';
import { expect, test } from '../../fixtures';
import {
  ADHD,
  DYSLEXIA,
  REPORT,
  agreeToTeam,
  openDiagnoses,
  tryDiagnoses,
  writeDiagnosis,
} from '../../fixtures/diagnoses';
import { pdfPages, pdfText } from '../../fixtures/exports';
import { accessRows, filterChild, openHealth, studentId, withRpc } from '../../fixtures/health';
import { SANDRA_EMAIL, download, setUpPlaces } from '../../fixtures/lists';
import { asPageOf, signIn, useSession } from '../../fixtures/login';
import { createNextYear, importRoster } from '../../fixtures/next-school-year';
import { seed } from '../../fixtures/seed';
import { planned } from '../../fixtures/staff-plan';
import { KARIN, enter, onDay } from '../../fixtures/year-report';

// UJ-06.S85 to S88, E83: the diagnoses of the children and the sealed store for the documents about them (slice 9B.17, feature health;
// REQ-CUST-GOV-072, -073; boards Diagnosis, Diagnoses, DiagnosesPdf, HealthProfile, SettingsSchool, Notifications, HealthAccessLog). Restrictions, one's own
// child, values that do not open and the rotation of the keys: Go tests of domain/health and core/documents.

const { mirjam, claudia, thomas, elena, marc } = seed.people;
const PETRA = seed.roster.staff.find((s) => s.name === 'Petra Lang')!;

test('Mirjam sends a report, sees that it arrived, and the office checks it @UJ-06.S85 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await signIn(page, server, mail, mirjam.email);
  await openHealth(page, 'Leo');
  await expect(page.getByTestId('diagnosis.none')).toBeVisible();
  await page.getByTestId('diagnosis.upload').setInputFiles({ ...REPORT, name: 'Notiz.txt', buffer: Buffer.from('x') });
  await expect(page.getByTestId('diagnosis.documents.failed')).toContainText('nur mit einem PDF oder einem Foto');
  const sent = page.waitForRequest((r) => r.url().includes('/api/health/documents'));
  await page.getByTestId('diagnosis.upload').setInputFiles(REPORT);
  await expect(page.getByTestId('diagnosis.documents.done')).toHaveText(
    'Das Dokument ist angekommen. Die Schule prüft es.',
  );
  expect((await sent).url()).not.toContain('Legasthenie');
  await expect(page.getByTestId('diagnosis.document.name')).toHaveText(REPORT.name);
  await expect(page.getByTestId('diagnosis.document.state')).toHaveText('Angekommen, wird geprüft');
  await expect(page.getByTestId('diagnosis.document.open')).toHaveCount(0);
  await shot('UJ-06.S85', 'HealthProfile');

  // One sent by mistake she takes back herself.
  await page.getByTestId('diagnosis.upload').setInputFiles({ ...REPORT, name: 'Falsch.pdf' });
  const wrong = page.getByTestId('diagnosis.document').filter({ hasText: 'Falsch.pdf' });
  await wrong.getByTestId('diagnosis.document.delete').click();
  await wrong.getByTestId('diagnosis.document.gone').click();
  await expect(page.getByTestId('diagnosis.document')).toHaveCount(1);

  // The office hears of it, without a word about what it is.
  await server.quiesce();
  const [email] = await mail.to(seed.people.andrea.email);
  for (const word of ['Leo', 'Legasthenie', 'Dokument']) expect(email!.text).not.toContain(word);
  const office = await newPage();
  await useSession(office, 'andrea');
  await office.goto('/notifications');
  await expect(office.getByTestId('notifications.entry.what').first()).toHaveText(
    'Zu Leo Keller ist ein Dokument eingetroffen. Bitte prüfen',
  );
  await expect(office.getByRole('main')).not.toContainText('Legasthenie');
  await shot('UJ-06.S85', 'Notifications', office);
  await openDiagnoses(office);
  await expect(office.getByTestId('diagnoses.waiting.child')).toContainText('Leo Keller');
  await office.getByTestId('diagnoses.waiting.child').click();
  await expect(office.getByTestId('diagnosis.child')).toHaveText('Leo Keller');
  const file = await download(office, 'diagnosis.document.open');
  expect(file.name).toBe(REPORT.name);
  expect(file.data.equals(REPORT.buffer)).toBe(true);
  await shot('UJ-06.S85', 'Diagnosis', office);
  await office.getByTestId('diagnosis.document.check').click();
  await expect(office.getByTestId('diagnosis.document.state')).toHaveText('Geprüft am 11.01.2027');

  // From now on only the school deletes it.
  await expect(page.getByTestId('diagnosis.document.state')).toHaveText('Geprüft am 11.01.2027');
  await expect(page.getByTestId('diagnosis.document.delete')).toHaveCount(0);
});

test('the office writes the text, the parents decide whether the team reads it @UJ-06.S86 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const admin = await newPage();
  await useSession(admin, 'karin');
  const leo = await withRpc(admin, server, (rpc) => studentId(rpc, 'Leo Keller'));
  await setUpPlaces(admin, server);
  // The staff plan has Claudia of the care staff at Leo's site, for the whole of it.
  await planned(admin, server, [{ name: 'Claudia Schmid', site: seed.grids.sites[1]!.name, level: '' }]);

  // She has the list open: nobody stands on it.
  const care = await newPage();
  await signIn(care, server, mail, claudia.email);
  await openDiagnoses(care);
  await expect(care.getByTestId('diagnoses.none')).toBeVisible();

  await useSession(page, 'andrea');
  await page.goto(`/people/${leo}`);
  await page.getByTestId('summary.diagnoses').click();
  await page.getByTestId('diagnosis.edit').click();
  await page.getByTestId('diagnosis.text').fill(DYSLEXIA);
  // What is typed and not saved is asked for before she leaves.
  await page.getByRole('link', { name: 'Leo Keller' }).first().click();
  await page.getByTestId('shell.leave.stay').click();
  await page.getByTestId('diagnosis.handedIn').check();
  await page.getByTestId('diagnosis.save').click();
  await expect(page.getByTestId('diagnosis.saved')).toHaveText(
    'Gespeichert. Die Eltern haben einen Hinweis erhalten, ohne den Text.',
  );
  await expect(page.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await expect(page.getByTestId('diagnosis.handedIn.value')).toHaveText('Dokumente abgegeben: Ja');
  await expect(page.getByTestId('diagnosis.team')).toContainText('Die Eltern haben nicht zugestimmt');
  await shot('UJ-06.S86', 'Diagnosis');

  // The email and the notice never say what it is.
  await server.quiesce();
  const [email] = await mail.to(mirjam.email);
  for (const word of ['Leo', 'Legasthenie', 'Diagnose']) expect(email!.text).not.toContain(word);
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await parent.goto('/notifications');
  await expect(parent.getByTestId('notifications.entry.what')).toHaveText(
    'Bei Leo wurde eine Angabe geändert. Bitte hier ansehen',
  );
  await parent.getByTestId('notifications.entry.open').click();
  await parent.getByTestId('notice.go').click();
  await expect(parent.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await expect(parent.getByTestId('diagnosis.edit')).toHaveCount(0);
  await expect(parent.getByTestId('diagnosis.agree.meta')).toContainText('Ohne deine Zustimmung');
  await expect(care.getByTestId('diagnoses.none')).toBeVisible();
  await parent.getByTestId('diagnosis.agree').check();
  await expect(parent.getByTestId('diagnosis.agree.meta')).toContainText('Zugestimmt am 11.01.2027 von Mirjam Keller');
  await shot('UJ-06.S86', 'HealthProfile', parent);

  // The team reads it at once, and what she takes back is gone at once, on an open page of the child too.
  await expect(care.getByTestId('diagnoses.text')).toHaveText(DYSLEXIA);
  await care.getByTestId('diagnoses.name').click();
  await expect(care.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await expect(care.getByTestId('diagnosis.edit')).toHaveCount(0);
  await expect(care.getByTestId('diagnosis.documents.count')).toHaveText('Kein Dokument abgelegt');
  await parent.getByTestId('diagnosis.agree').uncheck();
  await expect(care.getByTestId('diagnosis.denied')).toBeVisible();
  await expect(care.getByRole('main')).not.toContainText(DYSLEXIA);
  await expect(page.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
});

test('the list with its filters, the search in the texts and the paper @UJ-06.S87 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  await setUpPlaces(page, server);
  await withRpc(page, server, async (rpc) => {
    await writeDiagnosis(rpc, await studentId(rpc, 'Leo Keller'), DYSLEXIA, true);
    await writeDiagnosis(rpc, await studentId(rpc, 'Norah Keller'), ADHD);
  });
  await openDiagnoses(page);
  await expect(page.getByTestId('diagnoses.name')).toHaveText(['Leo Keller', 'Norah Keller']);
  await page.getByTestId('diagnoses.search').fill('pausen');
  await expect(page.getByTestId('diagnoses.name')).toHaveText(['Norah Keller']);
  await page.getByTestId('diagnoses.search').fill('');
  await page.getByTestId('diagnoses.missing').check();
  await expect(page.getByTestId('diagnoses.name')).toHaveText(['Norah Keller']);
  await page.getByTestId('diagnoses.name').click();
  await expect(page.getByTestId('diagnosis.shown')).toHaveText(ADHD);
  await page.goBack();
  await expect(page.getByTestId('diagnoses.missing')).toBeChecked();
  await page.getByTestId('diagnoses.missing').uncheck();
  await page.getByTestId('lists.filter.site').selectOption({ label: seed.grids.sites[1]!.name });
  await expect(page.getByTestId('diagnoses.count')).toBeVisible();
  await page.getByTestId('lists.filter.site').selectOption({ label: 'Alle Standorte' });
  await expect(page.getByTestId('diagnoses.name')).toHaveCount(2);
  await shot('UJ-06.S87', 'Diagnoses');

  const file = await download(page, 'diagnoses.pdf');
  expect(file.name).toBe('diagnosen-2027-01-11.pdf');
  const text = pdfText(file.data);
  for (const word of ['Keller Leo', DYSLEXIA, 'Keller Norah', 'Dokumente abgegeben']) expect(text).toContain(word);
  expect(text).toContain(
    'Vertraulich: Gesundheitsdaten. Nicht liegen lassen, nicht aufhängen. Gedruckt am 11.01.2027.',
  );
  expect(text).not.toContain('3./4. Klasse');
  expect(pdfPages(file.data)).toBe(1);

  // The secretary has the list, but no paper; the data protection officer reads who looked and who printed.
  const office = await newPage();
  await useSession(office, 'andrea');
  await openDiagnoses(office);
  await expect(office.getByTestId('diagnoses.name')).toHaveCount(2);
  await expect(office.getByTestId('diagnoses.pdf')).toHaveCount(0);
  const dpo = await newPage();
  await signIn(dpo, server, mail, marc.email);
  await dpo.goto('/health/access');
  await filterChild(dpo, 'Leo Keller');
  const rows = await accessRows(dpo);
  expect(rows).toContain('Karin Tobler | Exportiert | Leo Keller | Diagnosen | Liste der Diagnosen');
  expect(rows).toContain('Andrea Brunner | Gelesen | Leo Keller | Diagnosen | Liste der Diagnosen');
  await expect(dpo.getByRole('main')).not.toContainText('Legasthenie');
  await shot('UJ-06.S87', 'HealthAccessLog', dpo);
});

test('after a child has left only the school admin finds anything, and it goes after the time she set @UJ-06.S88 @phone', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  await useSession(page, 'karin');
  const leo = await withRpc(page, server, async (rpc) => {
    const id = await studentId(rpc, 'Leo Keller');
    await writeDiagnosis(rpc, id, DYSLEXIA, true);
    return id;
  });
  // In the summer he still belongs to the school year that has ended. On the first list of the new one he is missing, and a month later that is settled.
  await createNextYear(page, server);
  await onDay(server, '2027-08-05T09:00:00+02:00');
  const office = await enter(await newPage(), server, mail, seed.people.andrea.email);
  await office.goto(`/lists/diagnoses/${leo}`);
  await expect(office.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await onDay(server, '2027-08-17T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await importRoster(page, ['Leo Keller']);
  await enter(office, server, mail, seed.people.andrea.email);
  await office.goto(`/lists/diagnoses/${leo}`);
  await expect(office.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await onDay(server, '2027-09-17T09:00:00+02:00');
  await enter(page, server, mail, KARIN);
  await enter(office, server, mail, seed.people.andrea.email);
  await office.goto(`/lists/diagnoses/${leo}`);
  await expect(office.getByTestId('diagnosis.denied')).toBeVisible();

  await openDiagnoses(page);
  await expect(page.getByTestId('diagnoses.none')).toBeVisible();
  await page.getByTestId('diagnoses.left').check();
  await expect(page.getByTestId('diagnoses.name')).toHaveText(['Leo Keller']);
  await expect(page.getByTestId('diagnoses.place')).toHaveText('Letzter Schultag: 02.07.2027');
  await shot('UJ-06.S88', 'Diagnoses');
  await page.getByTestId('diagnoses.name').click();
  await expect(page.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);

  await page.goto('/settings');
  const card = page.getByTestId('settings.diagnoses');
  await expect(card.getByTestId('settings.diagnoses.years.value')).toHaveText('1');
  await card.getByTestId('settings.diagnoses.edit').click();
  await card.getByTestId('settings.diagnoses.years').fill('');
  await card.getByTestId('settings.diagnoses.save').click();
  await expect(card.getByTestId('settings.diagnoses.years.value')).toHaveText('Es wird nichts gelöscht');
  await card.getByTestId('settings.diagnoses.edit').click();
  await card.getByTestId('settings.diagnoses.years').fill('99');
  await card.getByTestId('settings.diagnoses.save').click();
  await expect(card.getByTestId('settings.diagnoses.failed')).toContainText('von 1 bis 50');
  await card.getByTestId('settings.diagnoses.years').fill('10');
  await shot('UJ-06.S88', 'SettingsSchool');
  await card.getByTestId('settings.diagnoses.save').click();
  await expect(card.getByTestId('settings.diagnoses.years.value')).toHaveText('10');
});

test('nobody else reads, sends or prints anything, not even by a call of her own @UJ-06.E83', async ({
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
    await writeDiagnosis(rpc, id, DYSLEXIA);
    return id;
  });
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  await openHealth(parent, 'Leo');
  await parent.getByTestId('diagnosis.upload').setInputFiles(REPORT);
  await expect(parent.getByTestId('diagnosis.document')).toHaveCount(1);
  const document = await withRpc(parent, server, async (rpc) => {
    const service = DiagnosisServiceDefinition;
    const seen = await firstValueFrom(rpc.transport.request(service, service.methods.getDiagnosis, { studentId: leo }));
    return seen.documents[0]!.id;
  });

  const NO = GrpcStatus.PERMISSION_DENIED;
  const YES = 'answered';
  const all = (n: number) => Array.from({ length: n }, () => NO);
  // Reading, writing, agreeing, checking, deleting, opening, the list, a print, the settings.
  const expected: [string, (number | string)[]][] = [
    [SANDRA_EMAIL, all(9)],
    [elena.email, all(9)],
    [thomas.email, all(9)],
    [marc.email, all(9)],
    [claudia.email, [...all(6), YES, NO, NO]],
    [PETRA.email, [...all(6), YES, NO, NO]],
  ];
  for (const [email, answers] of expected) {
    const person = await newPage();
    await signIn(person, server, mail, email);
    expect(await withRpc(person, server, (rpc) => tryDiagnoses(rpc, leo, document)), email).toEqual(answers);
    const sent = await person.evaluate(
      async ([id, headers]) => {
        const answer = await fetch(`/api/health/documents?student=${id}`, {
          method: 'POST',
          headers,
          body: '%PDF-1.4',
        });
        return `${answer.status} ${await answer.text()}`;
      },
      [leo, await asPageOf(person)] as const,
    );
    expect(sent.trim(), email).toBe('403 {"error":"student"}');
  }
  // The coach reads and opens; he writes, checks and deletes nothing.
  await useSession(page, 'lukas');
  expect(await withRpc(page, server, (rpc) => tryDiagnoses(rpc, leo, document))).toEqual([
    YES,
    ...all(4),
    YES,
    YES,
    NO,
    NO,
  ]);
  await page.goto(`/lists/diagnoses/${leo}`);
  await expect(page.getByTestId('diagnosis.shown')).toHaveText(DYSLEXIA);
  await expect(page.getByTestId('diagnosis.document.open')).toBeVisible();
  for (const id of ['diagnosis.edit', 'diagnosis.upload', 'diagnosis.document.check', 'diagnosis.document.delete'])
    await expect(page.getByTestId(id)).toHaveCount(0);
  // The team reads the text once Mirjam agrees; whoever the page refuses reads that there is nothing for her.
  await withRpc(parent, server, (rpc) => agreeToTeam(rpc, leo, true));
  const other = await newPage();
  await signIn(other, server, mail, claudia.email);
  await other.goto(`/lists/diagnoses/${leo}`);
  await expect(other.getByTestId('diagnosis.denied')).toBeVisible();
  await shot('UJ-06.E83', 'Diagnosis', other);
});
