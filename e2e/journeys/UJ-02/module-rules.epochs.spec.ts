import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ModuleRule, ModuleServiceDefinition, RuleKind } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';

// UJ-02.E3: a prerequisite that would lead back to the module is refused (slice 2A.3, feature epochs,
// board ModuleEdit; REQ-TECH-DB-002, REQ-CUST-ACAD-007). Lukas uses the session the setup project
// signed in (useSession); Holzwerkstatt I to III are his seed modules without rules.

const svc = ModuleServiceDefinition;
const needs = (id: string, title: string): ModuleRule => ({
  kind: RuleKind.RULE_KIND_PREREQUISITE,
  gradeFrom: 0,
  gradeTo: 0,
  requiredModuleId: id,
  requiredModuleTitle: title,
  requiredModuleCode: '',
});

test.describe('UJ-02 prerequisite cycles', () => {
  test('II requires III over 2 hops, I over 3: the rule is marked, the offer is gone, the raw call is refused @UJ-02.E3', async ({
    page,
    server,
    shot,
  }) => {
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    try {
      const own = (await firstValueFrom(rpc.transport.request(svc, svc.methods.listMyModules, { archived: false })))
        .modules;
      const [h1, h2, h3] = ['Holzwerkstatt I', 'Holzwerkstatt II', 'Holzwerkstatt III'].map((t) =>
        own.find((m) => m.title === t)!,
      );
      const set = (id: string, rules: ModuleRule[]) =>
        firstValueFrom(
          rpc.transport.request(svc, svc.methods.setModuleRules, {
            idempotencyKey: crypto.randomUUID(),
            moduleId: id,
            rules,
          }),
        );
      // The precondition: Holzwerkstatt III requires Holzwerkstatt II.
      await set(h3.id, [needs(h2.id, h2.title)]);

      // 2 hops: Holzwerkstatt II would require Holzwerkstatt III.
      await page.goto(`/modules/${h2.id}`);
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
      await expect(page.getByTestId('moduleEdit.offer')).toBeVisible();
      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.kind.module').click();
      await page.getByTestId('moduleEdit.rules.module').selectOption({ label: 'Holzwerkstatt III' });
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.text')).toHaveText(['Holzwerkstatt III besucht']);
      await expect(page.getByTestId('moduleEdit.rule.error')).toHaveText(
        'Das geht nicht: «Holzwerkstatt III» setzt selbst «Holzwerkstatt II» voraus. So entstünde ein Kreis, und niemand könnte beginnen. Entferne diese Regel oder ändere zuerst die Regel bei «Holzwerkstatt III».',
      );
      await expect(page.getByTestId('moduleEdit.offer')).toHaveCount(0);
      await page.getByTestId('moduleEdit.save').click();
      await expect(page.getByTestId('moduleEdit.status')).toHaveText(
        'Nicht gespeichert: Zuerst den Kreis bei den Regeln auflösen.',
      );
      await shot('UJ-02.E3', 'ModuleEdit');
      // Nothing was saved.
      const stored = async (id: string) =>
        (await firstValueFrom(rpc.transport.request(svc, svc.methods.getModule, { moduleId: id }))).module!.rules;
      expect(await stored(h2.id)).toHaveLength(0);

      // Remove it: the offer is back, saving works.
      await page.getByTestId('moduleEdit.rule.remove').click();
      await expect(page.getByTestId('moduleEdit.rule.error')).toHaveCount(0);
      await expect(page.getByTestId('moduleEdit.offer')).toBeVisible();

      // 3 hops: Holzwerkstatt II requires I, III requires II; Holzwerkstatt I would require III.
      await set(h2.id, [needs(h1.id, h1.title)]);
      await page.goto(`/modules/${h1.id}`);
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Modul bearbeiten');
      await page.getByTestId('moduleEdit.rules.add').click();
      await page.getByTestId('moduleEdit.rules.kind.module').click();
      await page.getByTestId('moduleEdit.rules.module').selectOption({ label: 'Holzwerkstatt III' });
      await page.getByTestId('moduleEdit.rules.confirm').click();
      await expect(page.getByTestId('moduleEdit.rule.error')).toHaveText(
        'Das geht nicht: «Holzwerkstatt III» setzt über «Holzwerkstatt II» «Holzwerkstatt I» voraus. So entstünde ein Kreis, und niemand könnte beginnen. Entferne diese Regel oder ändere zuerst die Regel bei «Holzwerkstatt III».',
      );
      await expect(page.getByTestId('moduleEdit.offer')).toHaveCount(0);
      await shot('UJ-02.E3', 'ModuleEdit');

      // The raw calls are FAILED_PRECONDITION and change nothing.
      for (const [id, rule] of [
        [h2.id, needs(h3.id, h3.title)],
        [h1.id, needs(h3.id, h3.title)],
      ] as const) {
        const code = await set(id, [rule]).then(
          () => GrpcStatus.OK,
          (error: { code?: GrpcStatus }) => error.code,
        );
        expect(code).toBe(GrpcStatus.FAILED_PRECONDITION);
      }
      expect(await stored(h1.id)).toHaveLength(0);
      expect((await stored(h2.id)).map((r) => r.requiredModuleTitle)).toEqual(['Holzwerkstatt I']);
    } finally {
      rpc.close();
    }
  });
});
