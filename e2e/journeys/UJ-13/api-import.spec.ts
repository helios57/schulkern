import { expect, test } from '../../fixtures';
import { ApiAccess, ApiKeyMode, callApi, createApiKey, setApiAccess } from '../../fixtures/api';
import { storedFactor, useSession } from '../../fixtures/login';
import { csvRows, rosterFiles } from '../../fixtures/roster';
import { seed } from '../../fixtures/seed';
import { totpCode, totpStep } from '../../fixtures/totp';

// UJ-13: Claude takes over people with a dry run (slice 1D.23; REQ-TECH-RPC-017). The test is the client: raw HTTP
// from Node with Karin's key checks the two roster files (DryRunRoster) and asks to apply them; Karin opens the run
// in the browser, applies it after the step-up and reads the report; then the tool
// reads the new people and the run through the API.

const IMPORT = 'schulkern.core.v1.AdapterService/';
const LIST_PEOPLE = 'schulkern.core.v1.MasterDataService/ListPeople';

test.describe('UJ-13 the roster import through the API', () => {
  test('a dry run through the API, applied in the browser after the step-up, then read back @UJ-13.S16', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'karin');
    await setApiAccess(page.request, server.url, ApiAccess.API_ACCESS_ALL);
    const key = await createApiKey(page.request, server.url, 'Claude Datenübernahme', ApiKeyMode.API_KEY_MODE_WRITE);
    const factor = storedFactor(server, 'karin', seed.people.karin.email);

    // The students of the roster, two new ones and the row without a grade the export already holds; staff unchanged.
    const header = rosterFiles.firstStudents.toString().split('\n')[0]!;
    const columns = header.split(';');
    const row = (v: Record<string, string>) => columns.map((c) => v[c] ?? '').join(';');
    const students =
      rosterFiles.firstStudents.toString().trimEnd() +
      '\n' +
      row({
        external_id: 'S-2001',
        first_name: 'Mia',
        last_name: 'Beispiel',
        birth_date: '2015-03-02',
        grade: '5',
        class: '3./4. Klasse',
        guardian1_first_name: 'Anna',
        guardian1_last_name: 'Beispiel',
        guardian1_email: 'anna.beispiel@example.ch',
      }) +
      '\n' +
      row({
        external_id: 'S-2002',
        first_name: 'Noah',
        last_name: 'Muster',
        birth_date: '2014-09-30',
        grade: '6',
        class: '3./4. Klasse',
        guardian1_first_name: 'Peter',
        guardian1_last_name: 'Muster',
        guardian1_email: 'peter.muster@example.ch',
      }) +
      '\n';
    const noGrade = csvRows(students).findIndex((r) => r['grade'] === '') + 2;
    const base64 = (text: string) => Buffer.from(text, 'utf8').toString('base64');

    // The dry run: the report and the run; nothing of the school's people changes.
    const people = await callApi(server.url, key, LIST_PEOPLE, { kind: 'PERSON_KIND_STUDENT', query: 'Beispiel' });
    expect(JSON.stringify(people.body)).not.toContain('Mia');
    const dry = await callApi(server.url, key, `${IMPORT}DryRunRoster`, {
      studentsCsv: base64(students),
      staffCsv: base64(rosterFiles.staff.toString()),
    });
    expect(dry.status).toBe(200);
    const report = dry.body.run;
    expect([report.newCount, report.changedCount ?? 0, report.errorCount]).toEqual([2, 0, 1]);
    expect(report.issues).toEqual([
      expect.objectContaining({ file: 'students.csv', line: noGrade, column: 'grade', code: 'grade_missing' }),
    ]);
    expect(report.id).toMatch(/^[0-9a-f-]{36}$/);
    const stillNobody = await callApi(server.url, key, LIST_PEOPLE, { kind: 'PERSON_KIND_STUDENT', query: 'Beispiel' });
    expect(JSON.stringify(stillNobody.body)).not.toContain('Mia');

    // Applying needs the second factor, which a key never has.
    const apply = await callApi(server.url, key, `${IMPORT}ApplyRoster`, { runId: report.id });
    expect(apply.status).toBe(412);
    expect(JSON.stringify(apply.body)).toContain('step_up_required');

    // Karin opens the run: it names its key; applying asks for the code (11 minutes later).
    await server.clock.advance('11m');
    await server.quiesce();
    await page.goto(`/people/import?run=${report.id}`);
    await expect(page.getByTestId('people.import.check')).toBeVisible();
    await expect(page.getByTestId('people.import.via')).toHaveText('Probelauf über API: Claude Datenübernahme');
    await expect(page.getByTestId('people.import.unchanged')).toBeVisible();
    await shot('UJ-13.S16', 'RosterImport');
    await page.getByTestId('people.import.toCommit').click();
    await page.getByTestId('people.import.commit').click();
    await expect(page.getByTestId('shell.stepUp.title')).toHaveText('Bestätige, dass du es bist');
    await shot('UJ-13.S16', 'Totp');
    let now = await server.clock.now();
    if (totpStep(now) <= factor.lastStep) now = await server.clock.advance('30s');
    await page.getByTestId('shell.stepUp.code').fill(totpCode(factor.secret, now));
    await page.getByTestId('shell.stepUp.submit').click();
    await expect(page.getByTestId('people.import.commit.title')).toHaveText('Import übernommen');
    await shot('UJ-13.S16', 'RosterImport');

    // The tool reads the result: the two new people and the applied run with the key it came through.
    const found = await callApi(server.url, key, LIST_PEOPLE, { kind: 'PERSON_KIND_STUDENT', query: 'Beispiel' });
    expect(JSON.stringify(found.body)).toContain('Mia');
    const muster = await callApi(server.url, key, LIST_PEOPLE, { kind: 'PERSON_KIND_STUDENT', query: 'Muster' });
    expect(JSON.stringify(muster.body)).toContain('Noah');
    const run = await callApi(server.url, key, `${IMPORT}GetSyncRun`, { runId: report.id });
    expect(run.status).toBe(200);
    expect(run.body.run).toEqual(
      expect.objectContaining({
        id: report.id,
        status: 'SYNC_RUN_STATUS_APPLIED',
        createdViaApiKey: 'Claude Datenübernahme',
        newCount: 2,
      }),
    );
  });
});
