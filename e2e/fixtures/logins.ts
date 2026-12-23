import { type Page, expect } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { Role } from '../../frontend/src/gen/schulkern/core/v1/session';
import { LoginsServiceDefinition, type NewLogin } from '../../frontend/src/gen/schulkern/logins/v1/logins';
import type { RawRpc } from './rpc';
import { seed } from './seed';

// The logins of the children for external services (UJ-17.S130 to S139, feature logins). The server starts with seed.WriteLogins: two services, logins
// of Nora Keller, Jonas Flury and Leo Keller.

export const LOGINS = seed.logins;

const view = Role.ROLE_UNSPECIFIED;

/** The IDs of the services by name. */
export async function serviceIds(rpc: RawRpc): Promise<Record<string, string>> {
  const { services } = await firstValueFrom(
    rpc.transport.request(LoginsServiceDefinition, LoginsServiceDefinition.methods.listLogins, { view }),
  );
  return Object.fromEntries(services.map((s) => [s.name, s.id]));
}

/** The IDs of the children the person may open, by last name. */
export async function firstOf(rpc: RawRpc): Promise<string[]> {
  const { students } = await firstValueFrom(
    rpc.transport.request(LoginsServiceDefinition, LoginsServiceDefinition.methods.listLogins, { view }),
  );
  return students.filter((s) => s.readable).map((s) => s.id);
}

export const reveal = (rpc: RawRpc, studentId: string, serviceId: string) =>
  firstValueFrom(
    rpc.transport.request(LoginsServiceDefinition, LoginsServiceDefinition.methods.revealLogin, {
      studentId,
      serviceId,
      view,
    }),
  );

/** Saves the first login of a child for *Lernplattform*, as the setup of a later step. */
export async function enterLogin(
  rpc: RawRpc,
  studentId: string,
  serviceId: string,
  user: string,
  covered: string,
): Promise<void> {
  const service = LoginsServiceDefinition;
  const { rows } = await firstValueFrom(
    rpc.transport.request(service, service.methods.getLoginEntry, { serviceId, view }),
  );
  const row = rows.find((r) => r.studentId === studentId)!;
  const values: NewLogin['values'] = row.values.map((v) => ({
    fieldId: v.fieldId,
    text: v.secret ? covered : user,
    clear: false,
  }));
  await firstValueFrom(
    rpc.transport.request(service, service.methods.saveLogins, {
      idempotencyKey: crypto.randomUUID(),
      serviceId,
      rows: [{ studentId, rowVersion: row.rowVersion, values }],
      view,
    }),
  );
}

/** Opens *Zugangsdaten*. */
export async function openLogins(page: Page): Promise<void> {
  await page.goto('/logins');
  await expect(page.locator('h1')).toBeVisible();
}

/** The row of a child in the overview. */
export const row = (page: Page, name: string) =>
  page.getByTestId('logins.row').filter({ has: page.getByTestId('logins.row.name').filter({ hasText: name }) });

/** Opens a child of the overview and returns the part of the page with her logins for a service. */
export async function openChild(page: Page, name: string, service: string) {
  await row(page, name).getByTestId('logins.open').click();
  const part = row(page, name)
    .getByTestId('login.service')
    .filter({ has: page.getByTestId('login.name').filter({ hasText: service }) });
  await expect(part).toBeVisible();
  return part;
}

/** The page goes out of sight and back, as when somebody changes the tab or locks the screen. */
export async function lookAway(page: Page): Promise<void> {
  await page.evaluate(() => {
    const show = (state: string) => {
      Object.defineProperty(document, 'visibilityState', { value: state, configurable: true });
      document.dispatchEvent(new Event('visibilitychange'));
    };
    show('hidden');
    show('visible');
  });
}

/** The rows of the log: "Lukas Meier | Angesehen | Norah Keller | Lernplattform". */
export async function logRows(page: Page): Promise<string[]> {
  const out: string[] = [];
  for (const r of await page.getByTestId('log.row').all()) {
    const cells = ['person', 'action', 'child', 'services'].map((c) => r.getByTestId(`log.row.${c}`).innerText());
    out.push((await Promise.all(cells)).map((t) => t.trim()).join(' | '));
  }
  return out;
}
