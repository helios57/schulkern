import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { SelfModuleServiceDefinition } from '../../frontend/src/gen/schulkern/epochs/v1/self_modules';
import type { Server } from './harness';
import { rawRpc } from './rpc';

/**
 * The self modules of milestone 2D.1 as a test writes them through the domain services (AGENTS.md §6.8): a
 * proposal of the person of a page and the decision of a coach, for the journeys that start from a self
 * module and do not test the form (UJ-15.S16).
 */
const self = SelfModuleServiceDefinition;

/** What the form of a self module takes. */
export interface SelfForm {
  title: string;
  goals?: string;
  commit?: string;
  /** Weekly hours in tenths: 10, 15, 20 or 30. */
  tenths?: number;
  /** "weekday-window" ("4-3"), or none. */
  window?: string;
}

/** Fills the form on `/plan/self-module`; the window is picked among the free ones. */
export async function fillSelfForm(page: Page, form: SelfForm): Promise<void> {
  await page.getByTestId('self.field.title').fill(form.title);
  if (form.goals !== undefined) await page.getByTestId('self.field.goals').fill(form.goals);
  if (form.commit !== undefined) await page.getByTestId('self.field.commit').fill(form.commit);
  if (form.tenths) await page.locator(`[data-e2e="self.ws.option"][data-ws="${form.tenths}"]`).click();
  if (form.window) await page.locator(`[data-e2e="self.window.option"][data-window="${form.window}"]`).check();
}

/** The person of the page proposes a self module for herself or for a child (`studentId`); returns its ID. */
export async function proposeSelf(page: Page, server: Server, form: SelfForm, studentId = ''): Promise<string> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    const [weekday, window] = (form.window ?? '0-0').split('-').map(Number);
    const made = await firstValueFrom(
      rpc.transport.request(self, self.methods.proposeSelfModule, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId: '',
        fields: {
          title: form.title,
          goals: form.goals ?? '',
          commitments: form.commit ?? '',
          workloadTenths: form.tenths ?? 10,
          weekday: weekday!,
          window: window!,
        },
      }),
    );
    return made.selfModule!.id;
  } finally {
    rpc.close();
  }
}

/** The person of the page (a coach) approves a self module, or sends it back with a comment. */
export async function decideSelf(
  page: Page,
  server: Server,
  id: string,
  approve: boolean,
  comment = '',
): Promise<void> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    await firstValueFrom(
      rpc.transport.request(self, self.methods.decideSelfModule, {
        idempotencyKey: crypto.randomUUID(),
        id,
        approve,
        comment,
      }),
    );
  } finally {
    rpc.close();
  }
}
