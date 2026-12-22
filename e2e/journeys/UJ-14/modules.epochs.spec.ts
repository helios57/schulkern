import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { chooseEpoch } from '../../fixtures/module-list';
import { signIn, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14: a teacher creates modules and looks up the catalog (slice 2A.2, feature epochs, boards
// Modules and ModuleEdit). Lukas uses the session the setup project signed in for real (useSession);
// the 16 modules of the catalog are seed v4 (backend/internal/seed/modules.go). The project
// alone-epochs runs these tests with SCHULKERN_FEATURES=epochs, phone-epochs the @phone ones at 390 px.

const lukas = seed.people.lukas;
const modules = seed.modules;
const mine = modules.filter((m) => m.owner === lukas.name);
const technik = seed.lists.subjects.find((s) => s.name === 'Technik')!;

/** Kinds as the pages name them. */
const KIND: Record<string, string> = {
  MODULE_KIND_GUIDED: 'Treffpunkt',
  MODULE_KIND_GUIDED_TASKS: 'Treffpunkt mit Aufträgen',
  MODULE_KIND_TASKS: 'Selbstauftrag',
  MODULE_KIND_SELF: 'Selbstmodul',
  MODULE_KIND_STUDY_TIME: 'Lernzeit/Blockzeit',
};

const byTitle = (a: { title: string }, b: { title: string }) =>
  a.title.toLowerCase().localeCompare(b.title.toLowerCase(), 'de');

async function openModules(page: Page): Promise<void> {
  await useSession(page, 'lukas');
  await page.getByTestId('shell.nav.modules').click();
  await expect(page).toHaveURL('/modules');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Meine Module');
}

/** Opens the empty form from Meine Module. */
async function openNew(page: Page): Promise<void> {
  await page.getByTestId('modules.create').click();
  await expect(page).toHaveURL('/modules/new');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Neues Modul');
}

/** Opens Weitere Angaben and checks the code shown there, read-only. */
async function codeIs(page: Page, code: string): Promise<void> {
  await page.getByTestId('moduleEdit.more').click();
  const shown = page.getByTestId('moduleEdit.code');
  await expect(shown).toHaveText(code);
  await expect(shown.locator('input, textarea, select')).toHaveCount(0);
}

test.describe('UJ-14 modules of the catalog', () => {
  test('a module with the five required fields gets TEC-001 and is listed, no student reads it @UJ-14.S1 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await openModules(page);
    await expect(page.getByTestId('modules.card.title')).toHaveText(mine.sort(byTitle).map((m) => m.title));
    await shot('UJ-14.S1', 'Modules');

    await openNew(page);
    await expect(page.getByTestId('moduleEdit.code')).toHaveCount(0);
    await page.getByTestId('moduleEdit.title').fill('Werkstatt: Velo flicken');
    await page.getByTestId('moduleEdit.subject').selectOption({ label: technik.name });
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Treffpunkt' });
    await page.getByTestId('moduleEdit.ws.10').click();
    await expect(page.getByTestId('moduleEdit.ws.10')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('moduleEdit.description').fill('Platten flicken, Bremsen und Schaltung einstellen.');
    await shot('UJ-14.S1', 'ModuleEdit');
    await page.getByTestId('moduleEdit.save').click();

    // Saved with the generated code, shown read-only under Weitere Angaben.
    await expect(page).toHaveURL(/\/modules\/[0-9a-f-]{36}\?saved=1$/);
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
    await codeIs(page, `${technik.prefix}-001`);
    await shot('UJ-14.S1', 'ModuleEdit');

    // In Meine Module with the chip Noch nicht angeboten.
    await page.getByTestId('moduleEdit.back').click();
    await expect(page).toHaveURL('/modules');
    const card = page.getByTestId('modules.card').filter({ hasText: 'Werkstatt: Velo flicken' });
    await expect(card.getByTestId('modules.card.meta')).toHaveText('Technik · Treffpunkt · 1 WS');
    await expect(card.getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
    await expect(page.getByTestId('modules.card')).toHaveCount(mine.length + 1);
    await shot('UJ-14.S1', 'Modules');

    // And in Alle Module der Schule.
    await page.getByTestId('modules.view.all').click();
    await chooseEpoch(page, 'all');
    await expect(page.getByTestId('modules.count')).toHaveText(
      `${modules.length + 1} von ${modules.length + 1} Modulen`,
    );
    const row = page.getByTestId('modules.row').filter({ hasText: 'Werkstatt: Velo flicken' });
    await expect(row.getByTestId('modules.row.code')).toHaveText('TEC-001');
    await expect(row.getByTestId('modules.row.edit')).toBeVisible();

    // No student sees it: the catalog is the staff's; a signed-in student's raw calls are refused.
    const student = seed.roster.students.find((s) => s.status === 'ACTIVE' && s.grade >= 9)!;
    const home = await newPage();
    await signIn(home, server, mail, student.email);
    const rpc = await rawRpc(home.request, server.url);
    try {
      const svc = ModuleServiceDefinition;
      for (const call of [
        () =>
          firstValueFrom(
            rpc.transport.request(svc, svc.methods.listAllModules, { archived: false, applyScope: false }),
          ),
        () => firstValueFrom(rpc.transport.request(svc, svc.methods.listMyModules, { archived: false })),
      ]) {
        const code = await call().then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
        expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
      }
    } finally {
      rpc.close();
    }
  });

  test('all modules of the school: search by title or code, filter, reset @UJ-14.S14', async ({ page, shot }) => {
    await openModules(page);
    await page.getByTestId('modules.view.all').click();
    await chooseEpoch(page, 'all');
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Alle Module der Schule');
    const count = page.getByTestId('modules.count');
    await expect(count).toHaveText(`${modules.length} von ${modules.length} Modulen`);
    await shot('UJ-14.S14', 'Modules');

    // "holz": title or code; each row shows code, subject, kind, rules and how often it was offered.
    await page.getByTestId('modules.search').fill('holz');
    const holz = modules.filter((m) => m.title.toLowerCase().includes('holz')).sort(byTitle);
    await expect(count).toHaveText(`${holz.length} von ${modules.length} Modulen`);
    expect(holz).toHaveLength(3);
    const rows = page.getByTestId('modules.row');
    await expect(rows.getByTestId('modules.row.title')).toHaveText(holz.map((m) => m.title));
    await expect(rows.getByTestId('modules.row.code')).toHaveText(holz.map((m) => m.code));
    await expect(rows.getByTestId('modules.row.subject')).toHaveText(holz.map((m) => m.subject));
    await expect(rows.getByTestId('modules.row.kind')).toHaveText(holz.map((m) => KIND[m.kind]!));
    await expect(rows.getByTestId('modules.row.rules')).toHaveText(holz.map(() => 'keine'));
    await expect(rows.getByTestId('modules.row.offered')).toHaveText(holz.map(() => 'noch nie'));
    await shot('UJ-14.S14', 'Modules');

    // A code matches too.
    const other = modules.find((m) => m.owner !== lukas.name)!;
    await page.getByTestId('modules.search').fill(other.code.toLowerCase());
    await expect(rows.getByTestId('modules.row.title')).toHaveText([other.title]);
    // Modules of other teachers have no edit action.
    await expect(rows.getByTestId('modules.row.edit')).toHaveCount(0);
    await expect(rows.getByTestId('modules.row.other')).toHaveText('Modul einer anderen Lehrperson');

    // The filters narrow further: kind Treffpunkt keeps the three Holzwerkstatt modules, subject
    // Technik leaves none (no module of the seed is Technik, so a new one gets TEC-001, UJ-14.S1).
    await page.getByTestId('modules.search').fill('holz');
    await page.getByTestId('modules.filter.kind').selectOption({ label: 'Treffpunkt' });
    await expect(count).toHaveText(
      `${holz.filter((m) => m.kind === 'MODULE_KIND_GUIDED').length} von ${modules.length} Modulen`,
    );
    await page.getByTestId('modules.filter.subject').selectOption({ label: technik.name });
    await expect(count).toHaveText(`0 von ${modules.length} Modulen`);
    await expect(page.getByTestId('modules.none')).toContainText('Kein Modul gefunden.');
    await shot('UJ-14.S14', 'Modules');

    // Filter zurücksetzen restores all 16.
    await page.getByTestId('modules.filter.reset').first().click();
    await expect(count).toHaveText(`${modules.length} von ${modules.length} Modulen`);
    await expect(page.getByTestId('modules.search')).toHaveValue('');
    await expect(rows).toHaveCount(modules.length);
    // Lukas's own modules carry the edit action.
    await expect(rows.getByTestId('modules.row.edit')).toHaveCount(mine.length);
  });

  test('a new module without title and description: field errors, nothing saved, input kept @UJ-14.E1', async ({
    page,
    shot,
  }) => {
    await openModules(page);
    await openNew(page);
    await page.getByTestId('moduleEdit.ws.15').click();
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByText('Bitte einen Titel eintragen.')).toBeVisible();
    await expect(page.getByText('Bitte kurz beschreiben, worum es geht.')).toBeVisible();
    await expect(page.getByTestId('moduleEdit.title')).toHaveAttribute('aria-invalid', 'true');
    await expect(page.getByTestId('moduleEdit.description')).toHaveAttribute('aria-invalid', 'true');
    await expect(page).toHaveURL('/modules/new');
    await expect(page.getByTestId('moduleEdit.ws.15')).toHaveAttribute('aria-pressed', 'true');
    await shot('UJ-14.E1', 'ModuleEdit');

    // With a title only: the description's error stays, the title is kept.
    await page.getByTestId('moduleEdit.title').fill('Werkstatt: Velo flicken');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByText('Bitte einen Titel eintragen.')).toHaveCount(0);
    await expect(page.getByText('Bitte kurz beschreiben, worum es geht.')).toBeVisible();
    await expect(page.getByTestId('moduleEdit.title')).toHaveValue('Werkstatt: Velo flicken');
    await expect(page).toHaveURL('/modules/new');

    // Nothing was saved.
    await page.getByTestId('moduleEdit.back').click();
    await expect(page.getByTestId('modules.card')).toHaveCount(mine.length);
  });

  test('Lernzeit replaces the weekly hours; the module counts no WS @UJ-14.E6', async ({ page, shot }) => {
    await openModules(page);
    await openNew(page);
    await expect(page.getByTestId('moduleEdit.ws')).toBeVisible();
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Lernzeit/Blockzeit' });
    await expect(page.getByTestId('moduleEdit.ws')).toHaveCount(0);
    await expect(page.getByTestId('moduleEdit.noWs')).toHaveText('Diese Modulform zählt keine Wochenstunden.');
    await shot('UJ-14.E6', 'ModuleEdit');

    await page.getByTestId('moduleEdit.title').fill('Lernzeit Mathematik');
    await page.getByTestId('moduleEdit.subject').selectOption({ label: 'Mathematik' });
    await page.getByTestId('moduleEdit.description').fill('Betreute Lernzeit für die Aufträge in Mathematik.');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await expect(page.getByTestId('moduleEdit.noWs')).toBeVisible();

    // Its card names no weekly hours.
    await page.getByTestId('moduleEdit.back').click();
    const card = page.getByTestId('modules.card').filter({ hasText: 'Lernzeit Mathematik' });
    await expect(card.getByTestId('modules.card.meta')).toHaveText('Mathematik · Lernzeit/Blockzeit');
  });

  test('a module without a subject gets MOD-001 and is listed under ohne Fach @UJ-14.E21', async ({ page, shot }) => {
    await openModules(page);
    await openNew(page);
    await page.getByTestId('moduleEdit.title').fill('Lernatelier');
    await page.getByTestId('moduleEdit.subject').selectOption({ label: 'ohne Fach' });
    await page.getByTestId('moduleEdit.kind').selectOption({ label: 'Lernzeit/Blockzeit' });
    await page.getByTestId('moduleEdit.description').fill('Ruhig an den eigenen Aufträgen arbeiten.');
    await page.getByTestId('moduleEdit.save').click();
    await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
    await codeIs(page, 'MOD-001');
    await shot('UJ-14.E21', 'ModuleEdit');

    await page.getByTestId('moduleEdit.back').click();
    const card = page.getByTestId('modules.card').filter({ hasText: 'Lernatelier' });
    await expect(card.getByTestId('modules.card.meta')).toHaveText('ohne Fach · Lernzeit/Blockzeit');
    await shot('UJ-14.E21', 'Modules');
  });
  test('at most 15 learning goals of at most 200 characters; a raw call with 16 is refused @UJ-14.E10', async ({
    page,
    server,
    shot,
  }) => {
    await openModules(page);
    // The precondition: Holzwerkstatt II has 15 learning goals.
    const goals = Array.from({ length: 15 }, (_, i) => `Ich kann Arbeitsschritt ${i + 1} sicher ausführen.`);
    const rpc = await rawRpc(page.request, server.url);
    const svc = ModuleServiceDefinition;
    const holz = (
      await firstValueFrom(rpc.transport.request(svc, svc.methods.listMyModules, { archived: false }))
    ).modules.find((m) => m.title === 'Holzwerkstatt II')!;
    const fields = (learningGoals: string[]) => ({
      title: holz.title,
      subjectId: holz.subjectId,
      kind: holz.kind,
      workloadTenths: holz.workloadTenths,
      description: holz.description,
      completionCriteria: 'Anwesenheit, Werkstück, Lernkontrolle',
      learningGoals,
      additionalInfo: 'Arbeitskleidung mitbringen',
      typeLabel: '',
      typeBuiltin: false,
      code: holz.code,
    });
    try {
      await firstValueFrom(
        rpc.transport.request(svc, svc.methods.updateModule, {
          idempotencyKey: crypto.randomUUID(),
          overrideReason: '',
          moduleId: holz.id,
          fields: fields(goals),
        }),
      );

      // With 15 goals the add action is replaced by the hint.
      await page.reload();
      await page
        .getByTestId('modules.card')
        .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt II', { exact: true }) })
        .getByTestId('modules.card.edit')
        .click();
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
      await expect(page.getByTestId('moduleEdit.about.line')).toHaveText(
        'Abschlusskriterien · 15 Lernziele · Zusatzinformationen · alles freiwillig',
      );
      await page.getByTestId('moduleEdit.about').click();
      await expect(page.getByTestId('moduleEdit.goal')).toHaveCount(15);
      await expect(page.getByTestId('moduleEdit.goal.add')).toHaveCount(0);
      await expect(page.getByTestId('moduleEdit.goals.full')).toHaveText('Höchstens 15 Lernziele.');
      await shot('UJ-14.E10', 'ModuleEdit');

      // A goal of 201 characters: a field error with the limit; nothing is saved and nothing else is lost.
      await page.getByTestId('moduleEdit.info').fill('Arbeitskleidung und Schutzbrille mitbringen');
      const third = page.getByTestId('moduleEdit.goal').nth(2);
      await third.getByTestId('moduleEdit.goal.text').fill('a'.repeat(201));
      await page.getByTestId('moduleEdit.save').click();
      await expect(third.getByRole('alert')).toHaveText('Höchstens 200 Zeichen.');
      await expect(page.getByTestId('moduleEdit.status')).toHaveText('');
      await expect(page.getByTestId('moduleEdit.goal')).toHaveCount(15);
      await expect(page.getByTestId('moduleEdit.goal').nth(3).getByTestId('moduleEdit.goal.text')).toHaveValue(
        goals[3]!,
      );
      await expect(page.getByTestId('moduleEdit.info')).toHaveValue('Arbeitskleidung und Schutzbrille mitbringen');
      await shot('UJ-14.E10', 'ModuleEdit');
      const saved = (await firstValueFrom(rpc.transport.request(svc, svc.methods.getModule, { moduleId: holz.id })))
        .module!;
      expect(saved.learningGoals).toEqual(goals);
      expect(saved.additionalInfo).toBe('Arbeitskleidung mitbringen');

      // The raw call with 16 goals answers INVALID_ARGUMENT.
      const code = await firstValueFrom(
        rpc.transport.request(svc, svc.methods.updateModule, {
          idempotencyKey: crypto.randomUUID(),
          overrideReason: '',
          moduleId: holz.id,
          fields: fields([...goals, 'Ich kann noch mehr.']),
        }),
      ).then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
      expect(code).toBe(GrpcStatus.INVALID_ARGUMENT);
    } finally {
      rpc.close();
    }
  });
});
