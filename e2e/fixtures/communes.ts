import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { Commune, CommuneServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/communes';
import { MasterDataServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/people';
import type { Server } from './harness';
import { withRpc } from './health';
import { childId } from './lists';

// The communes of the children and the confirmations for them (slice 9B.50; UJ-19.S54 to S57): what the steps before the one that is tested have written.

const communes = CommuneServiceDefinition;
const master = MasterDataServiceDefinition;

export const TIMO = 'Timo Brunner';
export const TALWIL = { name: 'Gemeinde Talwil', email: 'schule@talwil.example.ch' };
export const BERGWIL = { name: 'Gemeinde Bergwil', email: 'schule@bergwil.example.ch' };

/** The office enters Timo Brunner into the class of Leo Keller, from a day on (none: as the form does without one). */
export async function enterTimo(office: Page, server: Server, day?: { year: number; month: number; day: number }) {
  return withRpc(office, server, async (rpc) => {
    const { classes } = await firstValueFrom(rpc.transport.request(master, master.methods.listClasses, {}));
    const { id } = await firstValueFrom(
      rpc.transport.request(master, master.methods.createStudent, {
        idempotencyKey: crypto.randomUUID(),
        firstName: 'Timo',
        lastName: 'Brunner',
        birthDate: { year: 2017, month: 5, day: 9 },
        enteredOn: day,
        locale: 'de-CH',
        email: '',
        grade: 5,
        classId: classes.find((c) => c.name === '3./4. Klasse')!.id,
        coachUserId: '',
        guardians: [],
      }),
    );
    return id;
  });
}

/** The communes with their children, and the day of the preparation; the page is the school admin's. */
export async function setUpCommunes(
  admin: Page,
  server: Server,
  day: { month: number; day: number },
  children: Readonly<Record<string, readonly string[]>>,
): Promise<void> {
  await withRpc(admin, server, async (rpc) => {
    for (const { name, email } of [TALWIL, BERGWIL]) {
      const { id } = await firstValueFrom(
        rpc.transport.request(communes, communes.methods.saveCommune, {
          idempotencyKey: crypto.randomUUID(),
          commune: Commune.fromPartial({ name, email }),
        }),
      );
      for (const child of children[name] ?? [])
        await firstValueFrom(
          rpc.transport.request(communes, communes.methods.setStudentCommune, {
            idempotencyKey: crypto.randomUUID(),
            studentId: await childId(rpc, child),
            communeId: id,
            seenCommuneId: '',
          }),
        );
    }
    const now = await firstValueFrom(rpc.transport.request(communes, communes.methods.listCommunes, {}));
    await firstValueFrom(
      rpc.transport.request(communes, communes.methods.saveCommuneRules, {
        idempotencyKey: crypto.randomUUID(),
        rules: { ...now.rules!, ...day },
        version: now.version,
      }),
    );
  });
}

/** The part of the page about a commune, by its name. */
export const group = (page: Page, name: string): Locator =>
  page
    .getByTestId('confirmations.commune')
    .filter({ has: page.getByTestId('confirmations.commune.name').getByText(name, { exact: true }) });
