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
// wording, an empty week shows the new one; the secretary and a teacher are refused. E95: two windows with the form open, neither drops
// the other's change unseen.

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
    await expect(nora.getByTestId('nt.week.card').locator('[aria-pressed="true"]')).toHaveCount(1);
    await expect(statement(9).getByTestId('rw.statement.text')).toHaveText('9. Ich arbeite konzentriert.');
    await expect(pick(statement(9), 'Meistens')).toHaveAttribute('aria-pressed', 'true');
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
      'Nicht gespeichert: Weiter oben stimmt eine Eingabe noch nicht.',
    ]);
    await expect(card.getByTestId('settings.reflection.failed')).toBeInViewport({ ratio: 1 });
    await expect(card.getByTestId('settings.reflection.form')).toBeVisible();
    await shot('UJ-17.E94', 'SettingsSchool');
    await card.getByRole('button', { name: 'Zur Eingabe' }).click();
    await expect(card.getByLabel('Aussage 1', { exact: true })).toBeFocused();
    await expect(card.getByLabel('Aussage 1', { exact: true })).toBeInViewport();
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
            catalogId: before.catalogId,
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

  test('two open forms: the one saved second says what changed, keeps what is typed and replaces it only knowingly; a raw save from the old version is ABORTED stale @UJ-17.E95', async ({
    page,
    newPage,
    server,
    shot,
  }) => {
    await server.clock.set(DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const other = await newPage();
    await useSession(other, 'karin');
    const mine = page.getByTestId('settings.reflection');
    const theirs = other.getByTestId('settings.reflection');
    for (const [window, card] of [
      [page, mine],
      [other, theirs],
    ] as const) {
      await window.goto('/settings');
      await card.getByTestId('settings.reflection.edit').click();
    }
    await mine.getByLabel('Aussage 1', { exact: true }).fill('Ich kenne meinen Plan.');
    await theirs.getByLabel('Aussage 2', { exact: true }).fill('Ich bin pünktlich.');
    await theirs.getByTestId('settings.reflection.save').click();
    await expect(theirs.getByTestId('settings.reflection.saved')).toContainText('Gespeichert');

    // The first window says it live and keeps the typed text; saving does nothing before the choice.
    const newer = mine.getByTestId('settings.reflection.newer');
    await expect(newer).toContainText('Inzwischen hat jemand die Reflexion geändert.');
    await expect(newer.getByTestId('settings.reflection.newer.added')).toHaveText('Neu: «Ich bin pünktlich.»');
    await expect(newer.getByTestId('settings.reflection.newer.gone')).toHaveText(`Nicht mehr da: «${STATEMENTS[1]}»`);
    await expect(mine.getByLabel('Aussage 1', { exact: true })).toHaveValue('Ich kenne meinen Plan.');
    await shot('UJ-17.E95', 'SettingsSchool');
    const stale = await withRpc(page, server, (rpc) =>
      firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.saveReflectionCatalog, {
          idempotencyKey: crypto.randomUUID(),
          catalogId: '',
          scale: [
            { key: 'scale.1', text: '' },
            { key: 'scale.4', text: '' },
          ],
          statements: [],
          questions: [],
        }),
      ).then(
        () => 'saved',
        (e: { code: number; message: string }) => `${e.code} ${e.message}`,
      ),
    );
    expect(stale).toBe(`${GrpcStatus.ABORTED} stale`);

    // She loads the new state, enters hers again and saves: both changes hold.
    await newer.getByTestId('settings.reflection.newer.load').click();
    await expect(newer).toHaveCount(0);
    await expect(mine.getByLabel('Aussage 2', { exact: true })).toHaveValue('Ich bin pünktlich.');
    await mine.getByLabel('Aussage 1', { exact: true }).fill('Ich kenne meinen Plan.');
    await mine.getByTestId('settings.reflection.save').click();
    await expect(mine.getByTestId('settings.reflection.saved')).toContainText('Gespeichert');
    await expect(
      theirs.getByTestId('settings.reflection.statements').getByTestId('settings.reflection.shown'),
    ).toHaveText(['Ich kenne meinen Plan.', 'Ich bin pünktlich.', ...STATEMENTS.slice(2)]);
  });
});
