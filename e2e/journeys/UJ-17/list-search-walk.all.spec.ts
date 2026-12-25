import type { Page } from '@playwright/test';
import registered from '../../../frontend/scripts/people-lists.json' with { type: 'json' };
import { expect, test } from '../../fixtures';
import { useSession } from '../../fixtures/login';

// UJ-17.E150: every list with people has the same search field (REQ-CUST-GOV-078). The list of the lists is the one the gate check-lists reads; those with a
// person in it show their people without anything set up first.

type Entry = { path: string; as?: 'andrea' | 'lukas' };
const walk = Object.entries(registered.lists as Record<string, Entry>).filter(([, e]) => e.as);

test('a word that nobody has: every list says so in the same words and leads back, and the word stands in no address @UJ-17.E150', async ({
  newPage,
  shot,
}) => {
  const pages: Record<string, Page> = { andrea: await newPage(), lukas: await newPage() };
  await useSession(pages['andrea']!, 'andrea');
  await useSession(pages['lukas']!, 'lukas');
  expect(walk.length).toBeGreaterThan(9);
  for (const [name, { path, as }] of walk)
    await test.step(name, async () => {
      const page = pages[as!]!;
      await page.goto(path);
      const field = page.locator('sk-people-search input');
      await expect(field, `${name}: the search field`).toBeVisible();
      await field.fill('qqq zzz');
      await expect(page.getByTestId('search.none'), name).toContainText('Niemand gefunden.');
      expect(new URL(page.url()).search, name).not.toContain('qqq');
      await page.getByTestId('search.clear').click();
      await expect(field, name).toHaveValue('');
      await expect(page.getByTestId('search.none'), name).toHaveCount(0);
    });
  await shot('UJ-17.E150', 'AttendanceList', pages['andrea']!);
});
