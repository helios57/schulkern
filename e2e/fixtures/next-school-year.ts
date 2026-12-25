import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import { withRpc } from './catalog';
import type { Server } from './harness';
import { commit, csvRows, openImport, rosterFiles } from './roster';

const settings = SettingsServiceDefinition;

/** Creates 2027/28 (16.08.2027 to 31.07.2028), as the school admin of the page, and releases it with the classes of today and without its children. */
export async function createNextYear(office: Page, server: Server): Promise<void> {
  await withRpc(office, server, async (rpc) => {
    const current = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: current.settings!.version,
        section: {
          $case: 'calendar',
          calendar: {
            yearId: '',
            firstDay: { year: 2027, month: 8, day: 16 },
            lastDay: { year: 2028, month: 7, day: 31 },
            holidays: [],
            released: false,
          },
        },
      }),
    );
  });
  await server.releaseYear();
}

/** Imports the school's list of today without some of its students: in a new school year everybody on it gets a class, and who is missing has left. */
export async function importRoster(office: Page, without: readonly string[] = []): Promise<void> {
  const rows = csvRows(rosterFiles.students).filter((r) => !without.includes(`${r['first_name']} ${r['last_name']}`));
  const names = Object.keys(rows[0]!);
  await office.goto('/people');
  await openImport(office);
  await commit(office, [names.join(';'), ...rows.map((r) => names.map((n) => r[n]).join(';'))].join('\n'));
}
