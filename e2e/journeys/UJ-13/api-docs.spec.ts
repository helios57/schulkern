import { expect, test } from '../../fixtures';
import { ApiAccess, setApiAccess } from '../../fixtures/api';
import { useSession } from '../../fixtures/login';

// UJ-13.S14: reading the API documentation (slice 1D.21; REQ-TECH-RPC-015). Karin finds CreateStudent by searching,
// reads what it needs and what it answers, and loads the two files; Lukas sees only what he may call, until he asks
// for all.

const CREATE_STUDENT = 'MasterDataService/CreateStudent';
const method = (id: string) => `[data-method="${id}"]`;

test.describe('UJ-13 API documentation', () => {
  test('search, the detail of a method, the two files, and only what the person may call @UJ-13.S14 @phone', async ({
    page,
    server,
    newPage,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);

    // Konto › API-Zugang › Dokumentation.
    await page.goto('/account/api');
    await shot('UJ-13.S14', 'ApiAccess');
    await page.getByTestId('api.docs.link').click();
    await expect(page).toHaveURL('/api/docs');
    await expect(page.getByTestId('api.docs.title')).toHaveText('API-Dokumentation');
    await expect(page.getByTestId('api.docs.method').first()).toBeVisible();

    // Search: Person finds CreateStudent.
    await page.getByTestId('api.docs.search').fill('Person');
    await page.locator(method(CREATE_STUDENT)).click();
    await expect(page.getByTestId('api.docs.name')).toHaveText('CreateStudent');
    await expect(page.getByTestId('api.docs.purpose')).toContainText('Adds a student by hand as a new person');
    await expect(page.getByTestId('api.docs.rights')).toHaveText('Sekretariat, Schulleitung');
    await expect(page.getByTestId('api.docs.row')).toContainText('People list, manual entry');
    await expect(page.getByTestId('api.docs.rights.upper')).toContainText('Obergrenze');
    await expect(page.getByTestId('api.docs.idempotency')).toContainText('neuen Schlüssel');
    await expect(page.getByTestId('api.docs.path')).toContainText(
      'POST /api/v1/schulkern.core.v1.MasterDataService/CreateStudent',
    );
    await expect(page.getByTestId('api.docs.idempotency')).toContainText('Idempotenz-Schlüssel');
    await expect(page.getByTestId('api.docs.mark.command')).toHaveText('Ändert Daten');
    const request = page.getByTestId('api.docs.request');
    await expect(request.getByTestId('api.docs.field').filter({ hasText: 'firstName' })).toContainText('string');
    await expect(request.getByTestId('api.docs.field').filter({ hasText: 'idempotencyKey' })).toContainText('UUID');
    await expect(page.getByTestId('api.docs.response').getByTestId('api.docs.field').first()).toContainText('id');
    await expect(page.getByTestId('api.docs.errors')).toContainText(
      'INVALID_ARGUMENT, FAILED_PRECONDITION, PERMISSION_DENIED, ALREADY_EXISTS',
    );
    await expect(page.getByTestId('api.docs.example')).toContainText('"firstName": "<first name>"');
    await expect(page.getByTestId('api.docs.curl')).toContainText('curl -X POST');
    await expect(page.getByTestId('api.docs.curl')).toContainText(
      '/api/v1/schulkern.core.v1.MasterDataService/CreateStudent',
    );
    // The curl pastes into a shell: real line breaks, each but the last ends with a backslash, the key in the header.
    const curl = (await page.getByTestId('api.docs.curl').textContent()) ?? '';
    const backslash = String.fromCharCode(92);
    expect(curl).not.toContain(`${backslash}n`);
    const curlLines = curl.split(String.fromCharCode(10));
    expect(curlLines.length).toBeGreaterThan(3);
    for (const line of curlLines.slice(1, -1)) expect(line.endsWith(` ${backslash}`)).toBe(true);
    expect(curl.startsWith('KEY=$(uuidgen); echo "Idempotency-Key: $KEY"')).toBe(true);
    expect(curl).toContain('<id from a List... answer>');
    expect(curl).toContain('never uuidgen again');
    expect(curl).toContain('Idempotency-Key: $KEY');
    await shot('UJ-13.S14', 'ApiDocs');

    // A oneof is marked: the school settings take one section.
    await page.getByTestId('api.docs.search').fill('SaveSchoolSettings');
    await page.locator(method('SettingsService/SaveSchoolSettings')).click();
    await expect(page.getByTestId('api.docs.oneof').first()).toContainText('section');

    // Only the school admin; a step-up stays in the browser.
    await page.getByTestId('api.docs.search').fill('colour');
    await page.locator(method('SettingsService/SetSubjectColour')).click();
    await expect(page.getByTestId('api.docs.rights')).toHaveText('Nur Schulleitung');
    await page.getByTestId('api.docs.search').fill('roles');
    await page.locator(method('MasterDataService/SetRoles')).click();
    await expect(page.getByTestId('api.docs.mark.stepup')).toHaveText('Step-up: nur im Browser');

    // A search without a hit.
    await page.getByTestId('api.docs.search').fill('Zebra');
    await expect(page.getByTestId('api.docs.none')).toHaveText('Keine Methode gefunden.');
    await shot('UJ-13.S14', 'ApiDocs');
    await page.getByTestId('api.docs.search').fill('');

    // The two files: the links, and the files themselves (valid OpenAPI 3.1 that names every method).
    await expect(page.getByTestId('api.docs.openapi')).toHaveAttribute('href', '/api/v1/openapi.json');
    await expect(page.getByTestId('api.docs.llms')).toHaveAttribute('href', '/llms.txt');
    const openapi = await page.request.get('/api/v1/openapi.json');
    expect(openapi.status()).toBe(200);
    const doc = (await openapi.json()) as {
      openapi: string;
      info: { title: string };
      paths: Record<
        string,
        { post: { operationId: string; responses: Record<string, unknown>; requestBody: unknown } }
      >;
      components: { schemas: Record<string, unknown> };
    };
    expect(doc.openapi).toMatch(/^3\.1\./);
    expect(doc.info.title).not.toBe('');
    const methods = (await (await page.request.get('/api/v1/methods.json')).json()) as { methods: { path: string }[] };
    expect(methods.methods.length).toBeGreaterThan(100);
    expect(Object.keys(doc.paths).sort()).toEqual(methods.methods.map((m) => m.path).sort());
    for (const [path, item] of Object.entries(doc.paths)) {
      expect(path).toMatch(/^\/api\/v1\/schulkern\.[a-z]+\.v1\.[A-Za-z]+\/[A-Za-z]+$/);
      expect(Object.keys(item)).toEqual(['post']);
      expect(item.post.operationId).not.toBe('');
      expect(item.post.requestBody).toBeTruthy();
      expect(Object.keys(item.post.responses)).toEqual(expect.arrayContaining(['200', 'default']));
    }
    expect(doc.paths['/api/v1/schulkern.core.v1.MasterDataService/CreateStudent']).toBeTruthy();
    expect(doc.components.schemas['schulkern.core.v1.CreateStudentRequest']).toBeTruthy();
    const llms = await page.request.get('/llms.txt');
    expect(llms.status()).toBe(200);
    const text = await llms.text();
    expect(text).toContain('Authorization: Bearer');
    expect(text).toContain('MasterDataService/CreateStudent');
    // The work order and the limits.
    expect(text).toContain('1. Read first');
    expect(text).toContain('2. Dry run');
    expect(text).toContain('3. Write');
    expect(text).toContain('4. Check');
    expect(text).toContain('20 calls a second per key');
    expect(text).toContain('512 KiB');

    // Lukas sees by default only what he may call; CreateStudent only with all, and says so.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/api/docs');
    await teacher.getByTestId('api.docs.search').fill('Person');
    await expect(teacher.getByTestId('api.docs.method').first()).toBeVisible();
    await expect(teacher.locator(method(CREATE_STUDENT))).toHaveCount(0);
    await expect(teacher.locator(method('MasterDataService/ListPeople'))).toHaveCount(0);
    await teacher.getByText('Alle Methoden zeigen').click();
    await expect(teacher.getByTestId('api.docs.all')).toBeChecked();
    await teacher.locator(method(CREATE_STUDENT)).click();
    await expect(teacher.getByTestId('api.docs.denied')).toHaveText('Du darfst diese Methode nicht aufrufen.');
    await expect(teacher.getByTestId('api.docs.rights')).toHaveText('Sekretariat, Schulleitung');
    await shot('UJ-13.S14', 'ApiDocs', teacher);
  });
});
