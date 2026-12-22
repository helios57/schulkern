import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { CatalogImportServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog_import';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { OfferingStatus } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { BAD_KIND_ROW, BAD_SUBJECT_ROW, WRONG_OFFERINGS, bad, files, lukas } from '../../fixtures/catalog-import';
import type { Server } from '../../fixtures/harness';
import { renewFactor, useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-17.S48, E23, E24: the one-time import of the existing modules and offerings (slice 2E.4, feature epochs, boards
// Catalog and ModuleImport). The school admin uses the session the setup project signed in for real (useSession) and
// uploads the two files of fixtures/catalog-import.ts (synthetic rows built from the seed): 40 modules, 2 of them wrong;
// 72 offerings for Epoch 3, 6 of them wrong. Lukas (the owner of some modules and a teacher of some offerings) and the
// secretary use their stored sessions.

const karin = seed.people.karin;
const importService = CatalogImportServiceDefinition;
const moduleService = ModuleServiceDefinition;
const catalogService = CatalogServiceDefinition;
const f = files();

/** The eight problems of the files, in file order: where they are and what the page says. */
const PROBLEMS = [
  {
    file: 'modules.csv',
    line: BAD_KIND_ROW,
    column: 'kind',
    text: `Modulform «${bad.kindName}» ist keine der sechs Modulformen.`,
  },
  {
    file: 'modules.csv',
    line: BAD_SUBJECT_ROW,
    column: 'subject',
    text: `Fach «${bad.subjectName}» ist nicht in der Liste der Schule.`,
  },
  {
    file: 'offerings.csv',
    line: WRONG_OFFERINGS.teacher + 1,
    column: 'teacher_external_ids',
    text: 'Lehrperson P-199 unbekannt.',
  },
  { file: 'offerings.csv', line: WRONG_OFFERINGS.room + 1, column: 'room', text: 'Raum «Zimmer 99» ist unbekannt.' },
  { file: 'offerings.csv', line: WRONG_OFFERINGS.epoch + 1, column: 'epoch', text: '«Epoche 9» gibt es nicht.' },
  {
    file: 'offerings.csv',
    line: WRONG_OFFERINGS.window + 1,
    column: 'first_window',
    text: 'Zeitfenster «Mo 6» gibt es nicht.',
  },
  {
    file: 'offerings.csv',
    line: WRONG_OFFERINGS.module + 1,
    column: 'module_external_id',
    text: `Das Modul ${bad.kind} des Angebots wurde nicht importiert.`,
  },
  {
    file: 'offerings.csv',
    line: WRONG_OFFERINGS.both + 1,
    column: 'first_window',
    text: 'Zeitfenster oder eigene Zeit, nicht beides.',
  },
];

const upload = (page: Page, name: 'modules.csv' | 'offerings.csv', buffer: Buffer) =>
  page.getByTestId(`import.input.${name}`).setInputFiles({ name, mimeType: 'text/csv', buffer });

async function chooseBoth(page: Page, offerings = f.offeringsBuffer): Promise<void> {
  await upload(page, 'modules.csv', f.modulesBuffer);
  await upload(page, 'offerings.csv', offerings);
}

async function openImport(page: Page): Promise<void> {
  await page.goto('/modules/catalog');
  await page.getByTestId('catalog.import').click();
  await expect(page.getByTestId('import.title')).toHaveText('Module importieren');
}

async function onTheJourneysDay(server: Server): Promise<void> {
  await server.clock.set('2026-10-12T09:00:00+02:00');
  await server.quiesce();
}

/** Every module of the school through the page's person (the catalog as the office reads it). */
async function allModules(page: Page, server: Server) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return (
      await firstValueFrom(
        rpc.transport.request(moduleService, moduleService.methods.listAllModules, {
          archived: false,
          applyScope: false,
        }),
      )
    ).modules;
  } finally {
    rpc.close();
  }
}

/** The offerings of Epoch 3 as the office reads them: the drafts and the released ones. */
async function epochOfferings(page: Page, server: Server) {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const epochs = (
      await firstValueFrom(rpc.transport.request(catalogService, catalogService.methods.listEpochs, { yearId: '' }))
    ).epochs;
    const epochId = epochs.find((e) => e.number === 3)!.id;
    const list = (
      await firstValueFrom(
        rpc.transport.request(catalogService, catalogService.methods.listEpochOfferings, {
          epochId,
          applyScope: false,
        }),
      )
    ).offerings;
    return {
      drafts: list.filter((o) => o.status === OfferingStatus.OFFERING_STATUS_DRAFT).length,
      released: list.filter((o) => o.status === OfferingStatus.OFFERING_STATUS_RELEASED).length,
    };
  } finally {
    rpc.close();
  }
}

const teacherCounts = [...f.drafts.entries()].sort(([a], [b]) => a.localeCompare(b, 'de'));

test.describe('UJ-17 catalog import', () => {
  test('Module importieren: dry run with every problem, then one commit with codes, drafts and one notice per teacher @UJ-17.S48 @phone', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await useSession(page, 'karin');
    const before = (await allModules(page, server)).length;
    // Lukas has his own modules open: the drafts and the notice arrive live.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/modules');
    await expect(teacher.getByTestId('modules.card').first()).toBeVisible();

    await page.goto('/modules/catalog');
    await expect(page.getByTestId('catalog.import')).toHaveText('Module importieren');
    await shot('UJ-17.S48', 'Catalog');

    // Step 1 lists the expected columns of both files and offers both templates.
    await page.getByTestId('catalog.import').click();
    await expect(page.getByTestId('import.title')).toHaveText('Module importieren');
    await expect(page.getByTestId('import.step.1')).toHaveAttribute('aria-label', /Schritt 1: Dateien wählen/);
    const modulesCard = page.getByTestId('import.file.modules.csv');
    const offeringsCard = page.getByTestId('import.file.offerings.csv');
    await expect(modulesCard.getByTestId('import.column')).toHaveText([
      'external_id',
      'title',
      'subject',
      'kind',
      'weekly_hours',
      'description',
      'completion_criteria (optional)',
      'learning_goals (optional)',
      'additional_info (optional)',
      'owner_external_id (optional)',
    ]);
    await expect(offeringsCard.getByTestId('import.column')).toContainText([
      'external_id',
      'module_external_id',
      'epoch',
    ]);
    await expect(offeringsCard.getByTestId('import.column')).toHaveCount(17);
    await expect(modulesCard.getByTestId('import.template')).toHaveText('Vorlage modules.csv');
    await expect(modulesCard.getByTestId('import.template')).toHaveAttribute(
      'href',
      `data:text/csv;charset=utf-8,${encodeURIComponent(`${f.modules.text.split('\n')[0]}\n`)}`,
    );
    await expect(offeringsCard.getByTestId('import.template')).toHaveAttribute('download', 'offerings.csv');

    // Both files are read: 40 and 72 rows.
    await chooseBoth(page);
    await expect(modulesCard.getByTestId('import.chosen.line')).toHaveText(/^40 Zeilen · \d+ KB · Trennzeichen ;$/);
    await expect(offeringsCard.getByTestId('import.chosen.line')).toHaveText(/^72 Zeilen · \d+ KB · Trennzeichen ;$/);
    await expect(page.getByTestId('import.hint')).toHaveText(
      'Der Probelauf ändert nichts. Auch eine einzelne Datei genügt.',
    );
    await shot('UJ-17.S48', 'ModuleImport');

    // The dry run changes nothing and shows the counts and every problem with file, line, column and what to do.
    await page.getByTestId('import.run').click();
    await expect(page.getByTestId('import.check.lead')).toContainText(
      'modules.csv 40 Zeilen · offerings.csv 72 Zeilen',
    );
    await expect(page.getByTestId('import.check.lead')).toContainText('Es wurde noch nichts geändert.');
    await expect(page.getByTestId('import.group.modules').getByTestId('import.group.line')).toHaveText(
      'Neu 38 · Schon vorhanden 0 · Fehler 2',
    );
    await expect(page.getByTestId('import.group.offerings').getByTestId('import.group.line')).toHaveText(
      'Neu 66 · Schon vorhanden 0 · Fehler 6',
    );
    const issues = page.getByTestId('import.issue');
    await expect(issues).toHaveCount(PROBLEMS.length);
    for (const [i, p] of PROBLEMS.entries()) {
      const row = issues.nth(i);
      await expect(row.getByTestId('import.issue.problem')).toHaveText(p.text);
      await expect(row.getByTestId('import.issue.file')).toHaveText(p.file);
      await expect(row.getByTestId('import.issue.line')).toHaveText(String(p.line));
      await expect(row.getByTestId('import.issue.column')).toHaveText(p.column);
      await expect(row.getByTestId('import.issue.todo')).not.toHaveText('');
    }
    await expect(issues.nth(7).getByTestId('import.issue.todo')).toHaveText(
      'Entweder die Zeitfenster oder die eigene Start- und Endzeit eintragen.',
    );
    await expect(page.getByTestId('import.commit')).toHaveText('Übernehmen');
    await shot('UJ-17.S48', 'ModuleImport');
    expect((await allModules(page, server)).length).toBe(before);

    // The commit is one step: 38 modules, 66 drafts, one notice per teacher named in the files.
    await renewFactor(page, server, 'karin', karin.email);
    await page.getByTestId('import.commit').click();
    await expect(page.getByTestId('import.done.chip')).toHaveText('38 Module und 66 Angebote übernommen');
    await expect(page.getByTestId('import.done.by')).toContainText(`durch ${karin.name}`);
    await expect(page.getByTestId('import.report.modules')).toHaveText(
      'Neu 38 (mit erzeugtem Code) · Schon vorhanden, übersprungen 0 · Fehler 2',
    );
    await expect(page.getByTestId('import.report.offerings')).toHaveText(
      'Neu 66, alle als Entwurf in Epoche 3 · Schon vorhanden, übersprungen 0 · Fehler 6',
    );
    await expect(page.getByTestId('import.report.visible')).toHaveText(
      'Noch nichts: erst nach der Freigabe durch die Lehrperson',
    );
    await expect(page.getByTestId('import.teacher.name')).toHaveText(teacherCounts.map(([name]) => name));
    await expect(page.getByTestId('import.teacher.drafts')).toHaveText(
      teacherCounts.map(([, n]) => `${n} Entwürfe in «Meine Module»`),
    );
    await expect(page.getByTestId('import.toCatalog')).toHaveText('Zu den Angeboten von Epoche 3');
    await shot('UJ-17.S48', 'ModuleImport');

    // 38 more modules with generated codes; the rows with the owner belong to Lukas, the others to the school admin.
    const after = await allModules(page, server);
    expect(after.length).toBe(before + 38);
    const imported = after.filter((m) => m.title.startsWith('Importmodul '));
    expect(imported).toHaveLength(38);
    for (const m of imported) {
      const row = f.modules.rows.find((r) => r.title === m.title)!;
      expect(m.code).toMatch(/^[A-Z]{3}-\d{3,}$/);
      expect(m.ownerName).toBe(row.owner ? lukas.name : karin.name);
      expect(m.learningGoals).toHaveLength(2);
      expect(m.completionCriteria).not.toBe('');
      expect(m.additionalInfo).not.toBe('');
    }
    // Epoch 3 holds the 66 drafts and nothing is released.
    expect(await epochOfferings(page, server)).toEqual({ drafts: 66, released: 0 });

    // Lukas finds his drafts as *Entwurf* in *Meine Module* without reloading and has one notice from Karin.
    // His notice counts the drafts of his modules too, also those the file gives to another teacher (REQ-CUST-ACAD-022).
    const mine = f.drafts.get(lukas.name)!;
    const taught = f.offerings.rows.filter((o) => o.valid && o.teacher?.name === lukas.name).length;
    expect(mine).toBeGreaterThan(taught);
    await expect(teacher.getByTestId('modules.card.state').filter({ hasText: 'Entwurf' })).toHaveCount(taught);
    await teacher.goto('/notifications');
    const entry = teacher.getByTestId('notifications.entry');
    await expect(entry.getByTestId('notifications.entry.what')).toHaveText([
      `${mine} Angebote für dich importiert. Bitte prüfen und freigeben.`,
    ]);
    await expect(entry.getByTestId('notifications.entry.by')).toHaveText([`${karin.name} (Schulleitung)`]);

    // The report stays retrievable: a new visit offers it.
    await page.goto('/modules/import');
    await page.getByTestId('import.latest.open').click();
    await expect(page.getByTestId('import.done.chip')).toHaveText('38 Module und 66 Angebote übernommen');
  });

  test('second run with the same files: nothing new, every row skipped, his text stays; a header without module_external_id cannot be committed @UJ-17.E23', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    await useSession(page, 'karin');
    await renewFactor(page, server, 'karin', karin.email);
    // The first import (UJ-17.S48) through the page's own client; its report is the one the second run follows.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const run = (
        await firstValueFrom(
          rpc.transport.request(importService, importService.methods.dryRunCatalogImport, {
            modulesCsv: f.modulesBuffer,
            offeringsCsv: f.offeringsBuffer,
          }),
        )
      ).run!;
      await firstValueFrom(
        rpc.transport.request(importService, importService.methods.applyCatalogImport, {
          runId: run.id,
          modulesCsv: f.modulesBuffer,
          offeringsCsv: f.offeringsBuffer,
        }),
      );
    } finally {
      rpc.close();
    }

    // UP-04 edits the description of one imported module.
    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/modules');
    const owned = f.modules.rows.find((r) => r.owner)!;
    await teacher
      .getByTestId('modules.card')
      .filter({ has: teacher.getByTestId('modules.card.title').getByText(owned.title, { exact: true }) })
      .getByTestId('modules.card.edit')
      .click();
    await teacher.getByTestId('moduleEdit.description').fill('Von Lukas Meier angepasst.');
    await teacher.getByTestId('moduleEdit.save').click();
    await expect(teacher.getByTestId('moduleEdit.status')).toContainText('Gespeichert');

    // UP-09 commits the same two files again.
    await openImport(page);
    await chooseBoth(page);
    await page.getByTestId('import.run').click();
    await expect(page.getByTestId('import.total')).toHaveText('Neu 0 · Schon vorhanden 104 · Fehler 8');
    await expect(page.getByTestId('import.group.modules').getByTestId('import.group.line')).toHaveText(
      'Neu 0 · Schon vorhanden 38 · Fehler 2',
    );
    await expect(page.getByTestId('import.group.offerings').getByTestId('import.group.line')).toHaveText(
      'Neu 0 · Schon vorhanden 66 · Fehler 6',
    );
    // The same eight errors, and every row that exists is listed as skipped.
    const problems = page.locator('[data-e2e="import.issue"]:not([data-code="exists"])');
    await expect(problems).toHaveCount(8);
    await expect(problems.getByTestId('import.issue.problem')).toHaveText(PROBLEMS.map((p) => p.text));
    const skipped = page.locator('[data-e2e="import.issue"][data-code="exists"]');
    await expect(skipped).toHaveCount(104);
    await expect(skipped.first().getByTestId('import.issue.problem')).toHaveText('Schon vorhanden, übersprungen');
    await shot('UJ-17.E23', 'ModuleImport');
    await page.getByTestId('import.commit').click();
    await expect(page.getByTestId('import.done.chip')).toHaveText('0 Module und 0 Angebote übernommen');
    await expect(page.getByTestId('import.skipped')).toContainText('Schon vorhanden, übersprungen: 104');
    await expect(page.getByTestId('import.tell')).toContainText('Niemand wurde benachrichtigt');
    await shot('UJ-17.E23', 'ModuleImport');

    // Nothing was updated: his text stays, and no module or offering is there twice.
    const modules = await allModules(page, server);
    expect(modules.find((m) => m.title === owned.title)!.description).toBe('Von Lukas Meier angepasst.');
    expect(modules.filter((m) => m.title.startsWith('Importmodul '))).toHaveLength(38);
    expect(await epochOfferings(page, server)).toEqual({ drafts: 66, released: 0 });

    await page.goto('/modules/catalog');
    // An offerings.csv without module_external_id: the dry run names the column and nothing can be committed.
    await page.getByTestId('catalog.import').click();
    const header = f.offerings.text.split('\n');
    header[0] = header[0]!.replace('module_external_id;', '');
    await upload(page, 'offerings.csv', Buffer.from(header.join('\n'), 'utf8'));
    await page.getByTestId('import.run').click();
    await expect(page.getByTestId('import.notCommittable')).toBeVisible();
    const missing = page.getByTestId('import.issue').filter({ hasText: 'module_external_id' });
    await expect(missing.getByTestId('import.issue.problem')).toHaveText(
      'In der Datei fehlt die Spalte module_external_id.',
    );
    await expect(missing.getByTestId('import.issue.file')).toHaveText('offerings.csv');
    await expect(missing.getByTestId('import.issue.line')).toHaveText('1');
    await expect(page.getByTestId('import.commit')).toHaveCount(0);
    await expect(page.getByTestId('import.step.3')).toBeDisabled();
    await shot('UJ-17.E23', 'ModuleImport');
  });

  test('secretary and teacher: no Module importieren, and a raw upload of modules.csv is PERMISSION_DENIED without reading the file @UJ-17.E24', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await onTheJourneysDay(server);
    const secretary = await newPage();
    await useSession(secretary, 'andrea');
    await secretary.goto('/modules/catalog');
    await expect(secretary.getByTestId('catalog.modules')).toBeVisible();
    await expect(secretary.getByTestId('catalog.import')).toHaveCount(0);
    await shot('UJ-17.E24', 'Catalog', secretary);
    // The address itself shows no import page.
    await secretary.goto('/modules/import');
    await expect(secretary.getByTestId('import.title')).toHaveCount(0);

    const teacher = await newPage();
    await useSession(teacher, 'lukas');
    await teacher.goto('/modules');
    await expect(teacher.getByTestId('modules.create')).toBeVisible();
    await expect(teacher.getByTestId('catalog.import')).toHaveCount(0);
    await expect(teacher.getByTestId('modules.import')).toHaveCount(0);
    await teacher.goto('/modules/import');
    await expect(teacher.getByTestId('import.title')).toHaveCount(0);

    // Raw RPC: the three calls of the service are denied for both, and nothing was stored.
    for (const who of [secretary, teacher]) {
      const rpc = await rawRpc(who.request, server.url);
      try {
        for (const call of [
          rpc.transport.request(importService, importService.methods.dryRunCatalogImport, {
            modulesCsv: f.modulesBuffer,
            offeringsCsv: new Uint8Array(),
          }),
          rpc.transport.request(importService, importService.methods.applyCatalogImport, {
            runId: crypto.randomUUID(),
            modulesCsv: f.modulesBuffer,
            offeringsCsv: new Uint8Array(),
          }),
          rpc.transport.request(importService, importService.methods.getCatalogImportRun, { runId: '' }),
        ]) {
          await expect(firstValueFrom(call)).rejects.toMatchObject({ code: 7 });
        }
      } finally {
        rpc.close();
      }
    }
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    try {
      const latest = await firstValueFrom(
        admin.transport.request(importService, importService.methods.getCatalogImportRun, { runId: '' }),
      );
      expect(latest.run).toBeUndefined();
    } finally {
      admin.close();
    }
    expect((await allModules(page, server)).some((m) => m.title.startsWith('Importmodul '))).toBe(false);
  });
});
