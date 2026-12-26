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

export const addColumn = (page: Page, name: string) =>
  page.getByTestId('childlists.add').selectOption({ label: name });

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
