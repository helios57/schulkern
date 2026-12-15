import { expect, test } from '../../fixtures';
import { ApiAccess, ApiKeyMode, callApi, createApiKey, setApiAccess } from '../../fixtures/api';
import { useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-13: a tool works through the JSON API (slice 1D.20; REQ-TECH-RPC-014, REQ-TECH-SEC-014). The test is the tool:
// raw HTTP from Node with Karin's key. It reads the people, adds a student once per Idempotency-Key, the secretary's
// open people list follows live, and the audit trail names the key.

const PEOPLE = 'schulkern.core.v1.MasterDataService';

test.describe('UJ-13 the JSON API', () => {
  test('ListPeople and CreateStudent with a key: once per Idempotency-Key, live, in the trail @UJ-13.S13', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    const key = await createApiKey(page.request, server.url, 'Claude Datenübernahme', ApiKeyMode.API_KEY_MODE_WRITE);
    const office = await newPage();
    await useSession(office, 'andrea');
    await office.goto('/people');
    await expect(office.getByTestId('people.list.row').first()).toBeVisible();
    await office.getByTestId('people.list.search').fill('Beispiel');
    await expect(office.getByTestId('people.list.name')).toHaveCount(0);

    // The students of the seed.
    const people = await callApi(server.url, key, `${PEOPLE}/ListPeople`, {
      kind: 'PERSON_KIND_STUDENT',
      query: 'Aeschlimann',
    });
    expect(people.status).toBe(200);
    const first = seed.roster.students.find((s) => s.lastName === 'Aeschlimann')!;
    expect(people.body.rows.map((r: { firstName: string }) => r.firstName)).toContain(first.firstName);

    // Mia Beispiel in the 3./4. Klasse, twice with the same key: one student.
    const classes = await callApi(server.url, key, `${PEOPLE}/ListClasses`, {});
    const klass = classes.body.classes.find((c: { name: string }) => c.name === '3./4. Klasse');
    const idempotency = crypto.randomUUID();
    const mia = { firstName: 'Mia', lastName: 'Beispiel', locale: 'de-CH', grade: 5, classId: klass.id };
    const once = await callApi(server.url, key, `${PEOPLE}/CreateStudent`, mia, { 'Idempotency-Key': idempotency });
    expect(once.status).toBe(200);
    const again = await callApi(server.url, key, `${PEOPLE}/CreateStudent`, mia, { 'Idempotency-Key': idempotency });
    expect(again).toEqual(once);
    const found = await callApi(server.url, key, `${PEOPLE}/ListPeople`, {
      kind: 'PERSON_KIND_STUDENT',
      query: 'Beispiel',
    });
    expect(found.body.rows).toHaveLength(1);

    // Live in Andrea's open list, without reload.
    await expect(office.getByTestId('people.list.name')).toHaveCount(1);
    await expect(office.getByTestId('people.list.name')).toContainText('Mia Beispiel');
    await shot('UJ-13.S13', 'People', office);

    // The trail names the key.
    await page.goto('/audit');
    const row = page.getByTestId('audit.row').filter({ hasText: 'Mia Beispiel' }).first();
    await expect(row.getByTestId('audit.actor')).toHaveText('Karin Tobler');
    await expect(row.getByTestId('audit.via')).toHaveText('über API: Claude Datenübernahme');
    await shot('UJ-13.S13', 'AuditTrail');

    // The key's last use.
    await page.goto('/account/api');
    await expect(page.getByTestId('api.key.line')).toContainText('zuletzt 11.01.2027, 08:00');
  });
});
