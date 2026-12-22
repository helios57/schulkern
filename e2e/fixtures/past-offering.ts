import { firstValueFrom } from 'rxjs';
import { ModuleKind, ModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/modules';
import type { Server } from './harness';
import type { RawRpc } from './rpc';
import { epochOf, moduleId, offer } from './warnings';

/** The autumn holidays: Epoch 1 is over, Epoch 2 is ahead. */
export const HOLIDAYS = '2026-10-14T09:00:00+02:00';

/**
 * *Holzwerkstatt III* of Lukas Meier was held in Epoch 1 without a fixed time; in the autumn holidays its module becomes an
 * *Angebot*. The clock stands there afterwards. Returns the IDs of Epoch 1 and of the module.
 */
export async function heldWithoutATime(admin: RawRpc, server: Server): Promise<{ epoch: string; module: string }> {
  const modules = ModuleServiceDefinition;
  const epoch = (await epochOf(admin, 1)).id;
  const module = await moduleId(admin, 'Holzwerkstatt III');
  await offer(admin, module, 'Lukas Meier', { epochId: epoch, noFixedTime: true });
  await server.clock.set(HOLIDAYS);
  await server.quiesce();
  const m = (await firstValueFrom(admin.transport.request(modules, modules.methods.getModule, { moduleId: module })))
    .module!;
  await firstValueFrom(
    admin.transport.request(modules, modules.methods.updateModule, {
      idempotencyKey: crypto.randomUUID(),
      overrideReason: '',
      moduleId: module,
      fields: { ...m, kind: ModuleKind.MODULE_KIND_OFFER, workloadTenths: 0 },
    }),
  );
  return { epoch, module };
}
