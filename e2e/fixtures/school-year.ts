import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/settings';
import type { Server } from './harness';
import { signIn, storedFactor } from './login';
import type { Mail } from './mail';
import { rawRpc } from './rpc';
import { seed } from './seed';

const day = (iso: string) => {
  const [year, month, d] = iso.split('-').map(Number);
  return { year: year!, month: month!, day: d! };
};

/**
 * A morning of May or June 2027 on which 2027/28 (16.08.2027 to 07.07.2028) is in preparation (UJ-07.S3 creates it on the page): the school admin
 * is signed in on the page and has created it through the call of the settings.
 */
export async function inPreparation(page: Page, server: Server, mail: Mail, date: string): Promise<void> {
  await server.clock.set(`${date}T08:00:00+02:00`);
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(page, server, mail, seed.people.karin.email);
  await createYear(page, server);
}

/** Creates 2027/28 as the person signed in on the page, with its autumn holidays when asked for. */
export async function createYear(page: Page, server: Server, autumn = false): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const settings = SettingsServiceDefinition;
    const now = await firstValueFrom(rpc.transport.request(settings, settings.methods.getSchoolSettings, {}));
    await firstValueFrom(
      rpc.transport.request(settings, settings.methods.saveSchoolSettings, {
        idempotencyKey: crypto.randomUUID(),
        expectedVersion: now.settings!.version,
        section: {
          $case: 'calendar',
          calendar: {
            yearId: '',
            firstDay: day('2027-08-16'),
            lastDay: day('2028-07-07'),
            holidays: autumn ? [{ name: 'Herbstferien', firstDay: day('2027-10-11'), lastDay: day('2027-10-22') }] : [],
            released: false,
          },
        },
      }),
    );
  } finally {
    rpc.close();
  }
}

/** The row of a group on the overview: the class of today and the grade its children reach, as the page writes it ("OS 9"). */
export const group = (page: Page, from: string, grade: string): Locator =>
  page
    .getByTestId('schoolyear.group')
    .filter({ has: page.getByTestId('schoolyear.group.from').getByText(from, { exact: true }) })
    .filter({ hasText: `${grade} ·` });

/** The row of a class of the new year. */
export const schoolClass = (page: Page, name: string): Locator =>
  page
    .getByTestId('schoolyear.class')
    .filter({ has: page.getByTestId('schoolyear.class.title').getByText(name, { exact: true }) });

/** The row of a child in *Kinder*. */
export const child = (page: Page, name: string): Locator =>
  page
    .getByTestId('schoolyear.child')
    .filter({ has: page.getByTestId('schoolyear.child.name').getByText(name, { exact: true }) });

/** Opens a child of the list. */
export async function openChild(page: Page, name: string): Promise<void> {
  await child(page, name).getByTestId('schoolyear.child.edit').click();
}
