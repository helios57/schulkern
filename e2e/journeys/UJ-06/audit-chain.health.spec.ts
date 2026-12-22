import { expect, test } from '../../fixtures';
import { HEALTH, fillLeo, studentId, withRpc } from '../../fixtures/health';
import { signIn, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-06.E2: somebody changes an entry of the access log in the database; the daily check finds it (slice 6A.2, feature health,
// board HealthAccessLog). The rights of the app's role are UJ-12.E4, the original in the backup is UJ-12.S4 (Go).

const { mirjam, marc } = seed.people;

test('the daily check names the changed entry, Marc sees it marked, and he and the operator get one email @UJ-06.E2', async ({
  page,
  server,
  mail,
  newPage,
  shot,
}) => {
  const parent = await newPage();
  await signIn(parent, server, mail, mirjam.email);
  const office = await newPage();
  await useSession(office, 'karin');
  await fillLeo(parent, server, await withRpc(office, server, (rpc) => studentId(rpc, 'Leo Keller')));

  // The check of the night before: the chain is whole.
  await server.clock.set('2027-01-12T03:30:00+01:00');
  await server.quiesce();
  await server.clock.set('2027-01-12T08:00:00+01:00');
  await signIn(page, server, mail, marc.email);
  await page.goto('/health/access');
  await expect(page.getByTestId('access.chain')).toHaveText('Unverändert');
  await expect(page.getByTestId('access.checked')).toHaveText('2 Einträge geprüft · 12.01.2027, 03:30');

  await server.changeLogEntry(2);
  await server.clock.set('2027-01-13T03:30:00+01:00');
  await server.quiesce();
  await server.clock.set('2027-01-13T08:00:00+01:00');
  await page.goto('/health/access');
  const broken = page.getByTestId('access.broken');
  await expect(broken.getByTestId('access.chain')).toHaveText('Gebrochen bei Eintrag 2');
  await expect(broken.getByTestId('access.broken.text')).toHaveText('Eintrag 2 passt nicht zu seiner Prüfsumme.');
  await expect(broken.getByTestId('access.broken.alert')).toContainText(
    'Betrieb und Datenschutz haben am 13.01.2027, 03:30 eine E-Mail erhalten.',
  );
  const marked = page.getByTestId('access.row').filter({ hasText: 'Nr. 2' });
  await expect(marked.getByTestId('access.row.action')).toHaveText('Verändert');
  await expect(page.getByTestId('access.row.action').filter({ hasText: 'Verändert' })).toHaveCount(1);
  await shot('UJ-06.E2', 'HealthAccessLog');

  // Checked again by hand: the same break, and no second email.
  await broken.getByTestId('access.check').click();
  await expect(broken.getByTestId('access.chain')).toHaveText('Gebrochen bei Eintrag 2');
  await server.quiesce();
  const alarms = (await mail.to(marc.email)).filter((m) => m.subject === 'Schulkern: Alarm des Zugriffsprotokolls');
  expect(alarms).toHaveLength(1);
  expect(alarms[0].text).toContain('Die Prüfkette des Zugriffsprotokolls ist gebrochen');
  expect(alarms[0].text).toContain('Eintrag 2');
  const operator = (await mail.to(HEALTH.operator)).filter((m) => m.subject === 'Schulkern alert: AuditChainBroken');
  expect(operator).toHaveLength(1);
  for (const { text } of [...alarms, ...operator])
    for (const word of ['Leo', 'Keller', 'EpiPen', 'Allergie']) expect(text).not.toContain(word);
});
