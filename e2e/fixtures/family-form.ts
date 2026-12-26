import type { Locator, Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import {
  type ChildValue,
  FamilyFormServiceDefinition,
  type GetFamilyFormResponse,
} from '../../frontend/src/gen/schulkern/core/v1/family_form';
import { expect } from '../fixtures';
import type { Server } from './harness';
import { withRpc } from './health';
import { childId } from './lists';
import type { RawRpc } from './rpc';

// The form of the families (slice 9B.18; UJ-17.S160 to S164): what the steps before the one that is tested have written, through the calls of the people.

export const form = FamilyFormServiceDefinition;

/** One field of the form, by its key. */
export const field = (page: Page, key: string): Locator => page.locator(`[data-e2e="form.field"][data-field="${key}"]`);

/** The titles of the blocks, in the order of the form. */
export const blocks = (page: Page): Promise<string[]> => page.getByTestId('form.block.title').allInnerTexts();

/** Opens the form of a child from its card on *Start*. */
export async function openForm(page: Page, child: string): Promise<void> {
  await page.goto('/');
  await page
    .getByTestId('shell.child')
    .filter({ has: page.getByTestId('shell.child.name').getByText(child) })
    .getByTestId('shell.child.form')
    .click();
  await expect(page.getByTestId('form.child')).toHaveText(`${child}: Organisatorisches`);
  await expect(page.getByTestId('form.block').first()).toBeVisible();
}

export const idOf = (office: Page, server: Server, name: string): Promise<string> =>
  withRpc(office, server, (rpc) => childId(rpc, name));

export const readForm = (rpc: RawRpc, studentId: string): Promise<GetFamilyFormResponse> =>
  firstValueFrom(rpc.transport.request(form, form.methods.getFamilyForm, { studentId, forUserId: '' }));

/** The page's person answers these fields of a child and confirms the form. */
export async function confirmWith(
  page: Page,
  server: Server,
  studentId: string,
  values: Readonly<Record<string, ChildValue>>,
): Promise<void> {
  await withRpc(page, server, async (rpc) => {
    const { sections } = await readForm(rpc, studentId);
    const items = sections.flatMap((s) => s.items);
    for (const [key, value] of Object.entries(values)) {
      const item = items.find((i) => i.field!.key === key)!;
      await firstValueFrom(
        rpc.transport.request(form, form.methods.saveFamilyFormAnswer, {
          idempotencyKey: crypto.randomUUID(),
          studentId,
          fieldKey: key,
          value,
          drop: false,
          seen: item.seen,
          rowVersion: 0n,
          forUserId: '',
          alsoStudentIds: [],
        }),
      );
    }
    const { seen } = await readForm(rpc, studentId);
    await firstValueFrom(
      rpc.transport.request(form, form.methods.confirmFamilyForm, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        seen,
        forUserId: '',
      }),
    );
  });
}

export const codes = (...list: string[]): ChildValue => ({ value: { $case: 'codes', codes: { codes: list } } });
export const words = (text: string): ChildValue => ({ value: { $case: 'text', text } });

/** One change of a child on the page of the office, by the name of its field. */
export const change = (page: Page, name: string): Locator =>
  page
    .getByTestId('changes.change')
    .filter({ has: page.getByTestId('changes.field').getByText(name, { exact: true }) });
