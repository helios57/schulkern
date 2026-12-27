import type { Locator, Page } from '@playwright/test';
import { expect } from '../fixtures';

// The lists the team puts together (slice 9B.21; UJ-17.S210, S211, E210).

/** Opens *Eigene Listen* from the tabs of *Personen*, or by its address for somebody whose menu leads elsewhere. */
export async function openLists(page: Page): Promise<void> {
  await page.goto('/lists/coaches');
  await page.getByTestId('people.tab.own').click();
  await expect(page.getByTestId('childlists.choose')).toBeVisible();
}

/** Opens a list by its name; `Neue Liste` begins one. */
export async function openList(page: Page, title: string): Promise<void> {
  await page.getByTestId('childlists.choose').selectOption({ label: title });
}

export const addColumn = (page: Page, name: string) => page.getByTestId('childlists.add').selectOption({ label: name });

/** The column with this name in the form. */
export const columnOf = (page: Page, name: string): Locator =>
  page.getByTestId('childlists.column').filter({ hasText: name });

/** Only the children with this answer. */
export async function narrow(page: Page, column: string, answer: string): Promise<void> {
  const filter = columnOf(page, column).getByTestId('childlists.filter');
  if (!(await filter.evaluate((d: HTMLDetailsElement) => d.open))) await filter.locator('summary').click();
  await filter.getByLabel(answer, { exact: true }).click();
}

export const rowOf = (page: Page, child: string): Locator =>
  page.getByTestId('childlists.row').filter({ has: page.getByRole('rowheader', { name: child, exact: true }) });

/** An own field in the form of the list, with its options for a choice. */
export async function addField(
  page: Page,
  name: string,
  answer: string,
  per: 'pro Kind' | 'pro Familie',
  options: readonly string[] = [],
): Promise<void> {
  await page.getByTestId('childlists.field.add').click();
  await page.getByTestId('childlists.field.name').fill(name);
  await page.getByTestId('childlists.field.kind').selectOption({ label: answer });
  if (options.length > 0) await page.getByTestId('childlists.field.options').fill(options.join('\n'));
  await page.getByTestId('childlists.field.per').selectOption({ label: per });
  await page.getByTestId('childlists.field.keep').click();
  await expect(page.getByTestId('childlists.field').filter({ hasText: name })).toHaveCount(1);
}

/** Only the children of this class. */
export async function onlyClass(page: Page, name: string): Promise<void> {
  await page.getByTestId('childlists.classes').locator('summary').click();
  await page.getByTestId('childlists.classes').getByLabel(name, { exact: true }).click();
}

/** Begins an own list, runs what it is made of, and saves it. */
export async function ownList(page: Page, title: string, make: () => Promise<void>): Promise<void> {
  await openLists(page);
  await openList(page, 'Neue Liste');
  await page.getByTestId('childlists.name').fill(title);
  await make();
  await page.getByTestId('childlists.save.own').click();
  await expect(page.getByTestId('childlists.done')).toHaveText('Die Liste ist gespeichert.');
}

/** Opens the answer of a child in a column of the list to enter it; `answer` types or chooses it. */
export async function enter(
  page: Page,
  child: string,
  column: number,
  answer: (form: Locator) => Promise<unknown>,
): Promise<void> {
  const cell = rowOf(page, child).getByTestId('childlists.cell').nth(column);
  await cell.getByTestId('childlists.fill').first().click();
  await answer(cell);
  await cell.getByTestId('childlists.fill.save').click();
  await expect(cell.getByTestId('childlists.fill.form')).toHaveCount(0);
}
