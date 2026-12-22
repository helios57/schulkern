import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { ModuleKind, ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14: the rules of a module (slice 2A.3, feature epochs, board ModuleEdit; REQ-CUST-ACAD-007) and
// the code that stays (UJ-14.E8). Lukas uses the session the setup project signed in (useSession);
// his modules are the seed's (Holzwerkstatt I to III), the one of S1 (Velo flicken) a raw call creates.
// The grades are HarmoS numbers; the screens name them through the one grade label (OS 8 is grade 10).

const svc = ModuleServiceDefinition;
const technik = seed.lists.subjects.find((s) => s.name === 'Technik')!;

type Rpc = Awaited<ReturnType<typeof rawRpc>>;

async function mine(rpc: Rpc) {
  return (await firstValueFrom(rpc.transport.request(svc, svc.methods.listMyModules, { archived: false }))).modules;
}

/** Werkstatt: Velo flicken as S1 leaves it (TEC-001, Treffpunkt, 1 WS). */
async function velo(rpc: Rpc) {
  const settings = await firstValueFrom(
    rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
  );
  const subjectId = settings.settings!.subjects.find((x) => x.name === technik.name)!.id;
  const out = await firstValueFrom(
    rpc.transport.request(svc, svc.methods.createModule, {
      idempotencyKey: crypto.randomUUID(),
      fields: {
        title: 'Werkstatt: Velo flicken',
        subjectId,
        kind: ModuleKind.MODULE_KIND_GUIDED,
        workloadTenths: 10,
        description: 'Platten flicken, Bremsen und Schaltung einstellen.',
        completionCriteria: '',
        learningGoals: [],
        additionalInfo: '',
        typeLabel: '',
        typeBuiltin: false,
        code: '',
      },
    }),
  );
  return out.module!;
}

async function openEdit(page: Page, id: string): Promise<void> {
  await page.goto(`/modules/${id}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
}

test.describe('UJ-14 rules of a module', () => {
  test('a grade range reads Ab OS 8, the module shows 1 Regel, a second grade rule replaces it @UJ-14.S3', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    try {
      const m = await velo(rpc);
      await openEdit(page, m.id);
      await expect(page.getByTestId('moduleEdit.rules.empty')).toHaveText(
        'Keine Regeln: Alle können sich einschreiben.',
      );

      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.from').selectOption({ label: '10 · OS 8' });
      await page.getByTestId('moduleEdit.rules.to').selectOption({ label: '11 · OS 9' });
      await expect(page.getByTestId('moduleEdit.rules.preview')).toHaveText('«Ab OS 8»');
      await shot('UJ-14.S3', 'ModuleEdit');
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText(['Ab OS 8']);
      await page.getByTestId('moduleEdit.save').click();
      await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

      // The module shows 1 Regel.
      await page.getByTestId('moduleEdit.back').click();
      const card = page.getByTestId('modules.card').filter({ hasText: 'Werkstatt: Velo flicken' });
      await expect(card.getByTestId('modules.card.rules.count')).toHaveText('1 Regel:');
      await expect(card.getByTestId('modules.card.rules.text')).toHaveText('Ab OS 8');
      const saved = (await mine(rpc)).find((x) => x.id === m.id)!;
      expect(saved.rules.map((r) => [r.gradeFrom, r.gradeTo])).toEqual([[10, 12]]);

      // A second grade rule replaces the first.
      await card.getByTestId('modules.card.edit').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText(['Ab OS 8']);
      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.from').selectOption({ label: '9 · OS 7' });
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText(['Ab OS 7']);
      await page.getByTestId('moduleEdit.save').click();
      await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');
      const replaced = (await mine(rpc)).find((x) => x.id === m.id)!;
      expect(replaced.rules.map((r) => [r.gradeFrom, r.gradeTo])).toEqual([[9, 12]]);
      await shot('UJ-14.S3', 'ModuleEdit');
    } finally {
      rpc.close();
    }
  });

  test('Holzwerkstatt II besucht; several modules can be required, one rule each @UJ-14.S4', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    try {
      const own = await mine(rpc);
      const h3 = own.find((x) => x.title === 'Holzwerkstatt III')!;
      await openEdit(page, h3.id);

      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.kind.module').click();
      // The module itself is not offered.
      await expect(
        page.getByTestId('moduleEdit.rules.module').locator('option', { hasText: 'Holzwerkstatt III' }),
      ).toHaveCount(0);
      await page.getByTestId('moduleEdit.rules.module').selectOption({ label: 'Holzwerkstatt II' });
      await expect(page.getByTestId('moduleEdit.rules.preview')).toHaveText('«Holzwerkstatt II besucht»');
      await shot('UJ-14.S4', 'ModuleEdit');
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText(['Holzwerkstatt II besucht']);

      // A second one: the first is no longer offered.
      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.kind.module').click();
      await expect(
        page.getByTestId('moduleEdit.rules.module').locator('option', { hasText: 'Holzwerkstatt II' }),
      ).toHaveCount(0);
      await page.getByTestId('moduleEdit.rules.module').selectOption({ label: 'Holzwerkstatt I' });
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText([
        'Holzwerkstatt I besucht',
        'Holzwerkstatt II besucht',
      ]);
      await page.getByTestId('moduleEdit.save').click();
      await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

      const saved = (await mine(rpc)).find((x) => x.id === h3.id)!;
      expect(saved.rules.map((r) => r.requiredModuleTitle).sort()).toEqual(['Holzwerkstatt I', 'Holzwerkstatt II']);
      await page.getByTestId('moduleEdit.back').click();
      const card = page
        .getByTestId('modules.card')
        .filter({ has: page.getByTestId('modules.card.title').getByText('Holzwerkstatt III', { exact: true }) });
      await expect(card.getByTestId('modules.card.rules.count')).toHaveText('2 Regeln:');
      await expect(card.getByTestId('modules.card.rules.text')).toHaveText(
        'Holzwerkstatt I besucht · Holzwerkstatt II besucht',
      );
    } finally {
      rpc.close();
    }
  });

  test('the subject changes, the code stays; a raw call with another code is refused @UJ-14.E8', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    try {
      const m = await velo(rpc);
      expect(m.code).toBe('TEC-001');
      await openEdit(page, m.id);
      await page.getByTestId('moduleEdit.subject').selectOption({ label: 'Werken' });
      await page.getByTestId('moduleEdit.save').click();
      await expect(page.getByTestId('moduleEdit.status')).toHaveText('Gespeichert.');

      // The code is shown read-only and is still TEC-001.
      await page.getByTestId('moduleEdit.more').click();
      const shown = page.getByTestId('moduleEdit.code');
      await expect(shown).toHaveText('TEC-001');
      await expect(shown.locator('input, textarea, select')).toHaveCount(0);
      await shot('UJ-14.E8', 'ModuleEdit');
      const after = (await mine(rpc)).find((x) => x.id === m.id)!;
      expect(after.code).toBe('TEC-001');
      expect(after.subjectName).toBe('Werken');

      const code = await firstValueFrom(
        rpc.transport.request(svc, svc.methods.updateModule, {
          idempotencyKey: crypto.randomUUID(),
          overrideReason: '',
          moduleId: m.id,
          fields: {
            title: after.title,
            subjectId: after.subjectId,
            kind: after.kind,
            workloadTenths: after.workloadTenths,
            description: after.description,
            completionCriteria: '',
            learningGoals: [],
            additionalInfo: '',
            typeLabel: '',
            typeBuiltin: false,
            code: 'WER-099',
          },
        }),
      ).then(
        () => GrpcStatus.OK,
        (error: { code?: GrpcStatus }) => error.code,
      );
      expect(code).toBe(GrpcStatus.INVALID_ARGUMENT);
      expect((await mine(rpc)).find((x) => x.id === m.id)!.code).toBe('TEC-001');
    } finally {
      rpc.close();
    }
  });
});
