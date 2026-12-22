import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  type ReflectionCatalog,
  ReflectionCatalogServiceDefinition,
} from '../../../frontend/src/gen/schulkern/epochs/v1/reflections';
import { expect, test } from '../../fixtures';
import { withRpc } from '../../fixtures/catalog';
import { useSession } from '../../fixtures/login';
import { noraAccepts } from '../../fixtures/planner';
import { QUESTIONS, SCALE, STATEMENTS, numbered, pick } from '../../fixtures/reflections';
import { newestAudit, noticeCount } from '../../fixtures/weekplans';

// UJ-17.S94, E94 (slice 2F.11, feature epochs, boards SettingsSchool and SelfReflection; REQ-CUST-ACAD-057): the school admin changes the
// statements of the weekly reflection, their answers and the questions of the epoch reflection; what Nora has answered keeps its
// wording, an empty week shows the new one; the secretary and a teacher are refused.

const catalog = ReflectionCatalogServiceDefinition;
const DAY = '2026-11-13T09:00:00+01:00';
const NEW = 'Ich habe diese Woche jemandem geholfen.';

test.describe('UJ-17 the questions of the reflection', () => {
  test('Karin rewords, adds and removes: Nora’s answered week keeps its statements, her empty week shows the new ones live, one audit row, nobody is told @UJ-17.S94 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const nora = await newPage();
    await noraAccepts(page, nora, server, mail);
    const statement = (n: number) => nora.getByTestId('rw.statement').nth(n - 1);
    // Nora has answered statement 9 of the week 09.–13.11. and looks at the empty week before.
    await nora.goto('/plan/reflections');
    await expect(nora.getByTestId('rw.statement.text')).toHaveText(numbered(STATEMENTS));
    await pick(statement(9), 'Meistens').click();
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await nora.locator('[data-e2e="nt.week"][data-week="2026-11-02"]').click();
    await expect(nora.getByTestId('nt.week.card')).toContainText('02.–06.11.');
    const noticesBefore = await noticeCount(nora, server);

    // *Reflexion* in the settings shows the built-in set.
    await page.goto('/settings');
    const card = page.getByTestId('settings.reflection');
    const shown = (name: string) =>
      card.getByTestId(`settings.reflection.${name}`).getByTestId('settings.reflection.shown');
    await expect(shown('scale')).toHaveText(SCALE.join(' · '));
    await expect(shown('statements')).toHaveText(STATEMENTS);
    await expect(shown('questions')).toHaveText(QUESTIONS);
    await shot('UJ-17.S94', 'SettingsSchool');

    // She rewords answer 2, replaces statement 16 with a new one, moves it to the top and removes question 6.
    await card.getByTestId('settings.reflection.edit').click();
    await expect(card.getByTestId('settings.reflection.kept')).toHaveText(
      'Was schon beantwortet ist, behält seine Fragen. Die Änderung gilt für Wochen und Epochen ohne Antwort.',
    );
    await card.getByLabel('Antwort 2', { exact: true }).fill('Oft');
    await card.getByRole('button', { name: 'Aussage 16 entfernen' }).click();
    await card.getByRole('button', { name: 'Aussage hinzufügen' }).click();
    await card.getByLabel('Aussage 16', { exact: true }).fill(NEW);
    // The focus stays on the entry that moves, so the keyboard moves it to the top; there only *nach unten* is left.
    await card.getByRole('button', { name: 'Aussage 16 nach oben', exact: true }).focus();
    for (let n = 15; n > 0; n--) {
      await page.keyboard.press('Enter');
      await expect(card.getByLabel(`Aussage ${n}`, { exact: true })).toHaveValue(NEW);
    }
    await expect(card.getByRole('button', { name: 'Aussage 1 nach unten', exact: true })).toBeFocused();
    await card.getByRole('button', { name: 'Frage 6 entfernen' }).click();
    await card.getByTestId('settings.reflection.save').click();
    await expect(card.getByTestId('settings.reflection.saved')).toContainText('Gespeichert');
    const statements = [NEW, ...STATEMENTS.slice(0, 15)];
    await expect(shown('scale')).toHaveText('Immer · Oft · Selten · Nie');
    await expect(shown('statements')).toHaveText(statements);
    await expect(shown('questions')).toHaveText(QUESTIONS.slice(0, 5));

    // Nora's empty week shows the new statements and answers without a reload; the answered week keeps its own.
    await expect(nora.getByTestId('rw.statement.text')).toHaveText(numbered(statements));
    await expect(statement(1).getByRole('button')).toHaveText(['Immer', 'Oft', 'Selten', 'Nie']);
    await pick(statement(1), 'Oft').click();
    await expect(nora.getByTestId('nt.status')).toHaveText('Gespeichert.');
    await shot('UJ-17.S94', 'SelfReflection', nora);
    await nora.locator('[data-e2e="nt.week"][data-week="2026-11-09"]').click();
    await expect(nora.getByTestId('rw.statement.text')).toHaveText(numbered(STATEMENTS));
    await expect(nora.getByTestId('nt.week.card').locator('[aria-pressed="true"]')).toHaveText('Meistens');
    await nora.getByTestId('nt.tab.epoch').click();
    await expect(nora.getByTestId('nt.epoch.card').locator('label')).toHaveText(numbered(QUESTIONS.slice(0, 5)));

    // One audit row with the new texts; nobody is told.
    const audit = await newestAudit(page);
    expect(audit).toContain('16 Aussagen, 4 Antworten, 6 Fragen → 16 Aussagen, 4 Antworten, 5 Fragen');
    expect(audit).toContain(`«Oft», «${NEW}»`);
    await server.quiesce();
    expect(await noticeCount(nora, server)).toBe(noticesBefore);
  });

  test('an empty, a doubled and a long entry and a single answer are refused next to the field; the secretary and a teacher get PERMISSION_DENIED @UJ-17.E94', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const read = (): Promise<ReflectionCatalog> =>
      withRpc(page, server, async (rpc) => {
        const got = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.getReflectionCatalog, {}));
        return got.catalog!;
      });
    const before = await read();
    const auditBefore = await newestAudit(page);
    await page.goto('/settings');
    const card = page.getByTestId('settings.reflection');
    await card.getByTestId('settings.reflection.edit').click();
    await card.getByLabel('Aussage 1', { exact: true }).fill(' ');
    await card.getByLabel('Aussage 3', { exact: true }).fill(STATEMENTS[1]!);
    await card.getByLabel('Frage 1', { exact: true }).fill('x'.repeat(301));
    for (let n = 0; n < 3; n++) await card.getByRole('button', { name: 'Antwort 2 entfernen' }).click();
    await card.getByTestId('settings.reflection.save').click();
    await expect(card.getByRole('alert')).toHaveText([
      'Es braucht mindestens zwei Antworten.',
      'Der Text fehlt.',
      'Dieser Text steht schon in der Liste.',
      'Höchstens 300 Zeichen.',
    ]);
    await expect(card.getByTestId('settings.reflection.form')).toBeVisible();
    await shot('UJ-17.E94', 'SettingsSchool');
    expect(await read()).toEqual(before);

    // UP-12 and UP-04 through the raw RPC.
    const [andrea, lukas] = [await newPage(), await newPage()];
    await useSession(andrea, 'andrea');
    await useSession(lukas, 'lukas');
    for (const person of [andrea, lukas]) {
      const code = await withRpc(person, server, (rpc) =>
        firstValueFrom(
          rpc.transport.request(catalog, catalog.methods.saveReflectionCatalog, {
            idempotencyKey: crypto.randomUUID(),
            scale: before.scale,
            statements: [],
            questions: [],
          }),
        ).then(
          () => GrpcStatus.OK,
          (e: { code: number }) => e.code,
        ),
      );
      expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
    }
    expect(await read()).toEqual(before);
    expect(await newestAudit(page)).toBe(auditBefore);
  });
});
