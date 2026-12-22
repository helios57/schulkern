import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { MealBillingServiceDefinition } from '../../../frontend/src/gen/schulkern/meals/v1/billing';
import { MealMenu, MealPeriod } from '../../../frontend/src/gen/schulkern/meals/v1/meals';
import { StaffMealServiceDefinition } from '../../../frontend/src/gen/schulkern/meals/v1/menu';
import { expect, test } from '../../fixtures';
import { signInByLink, useSession } from '../../fixtures/login';
import {
  LEO,
  NORA,
  SITES,
  at,
  childId,
  day,
  key,
  lunchSites,
  mealCall,
  nobodyPays,
  subscribeLeo,
} from '../../fixtures/meals';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { codeOf } from '../../fixtures/weekplans';

// UJ-03.E11 (slice 3A.6): without finance the lunch lines of November leave as one CSV for the school's own accounting, each line exactly
// once: Leo's subscription and his waived Thursday (S11), Lukas's meal and his guest's (S9). Board Exports.

const COLUMNS =
  'line_id,kind,external_id,debtor_email,cost_centre,site,service_from,service_to,quantity,unit_price,discount_percent,amount,currency,text,calculation';

/** Downloads the file and returns its rows without the header, each as an object by column (no cell of it holds a comma). */
async function download(page: Page): Promise<Record<string, string>[]> {
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('mealExport.download').click()]);
  expect(file.suggestedFilename()).toBe('mittagstisch-2026-11.csv');
  const lines = readFileSync(await file.path(), 'utf8')
    .replace('﻿', '')
    .trimEnd()
    .split('\n');
  expect(lines[0]).toBe(COLUMNS);
  const names = COLUMNS.split(',');
  return lines.slice(1).map((l) => Object.fromEntries(l.split(',').map((cell, i) => [names[i]!, cell])));
}

test.describe('UJ-03 the lunch for the accounting', () => {
  test('November leaves as a CSV once @UJ-03.E11 @phone', async ({ page, server, mail, newPage, shot }) => {
    await at(server, '2026-11-02T10:00');
    const karin = await newPage();
    await useSession(karin, 'karin');
    const sites = await lunchSites(karin, server);
    const mirjam = await newPage();
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    const studentId = await subscribeLeo(mirjam, server);

    // Thomas waives Leo's Thursday (S11), and Lukas books himself and a guest at Lernwil (S9).
    await at(server, '2026-11-12T07:40');
    await useSession(page, 'thomas');
    const thursday = { idempotencyKey: key(), studentId, day: day(2026, 11, 12) };
    await mealCall(page, server, 'cancelMeal', thursday);
    await mealCall(page, server, 'waiveMeal', { ...thursday, idempotencyKey: key(), reason: 'krank' });
    const lukas = await newPage();
    await useSession(lukas, 'lukas');
    const rpc = await rawRpc(lukas.request, server.url);
    const book = StaffMealServiceDefinition.methods.bookStaffMeals;
    await firstValueFrom(
      rpc.transport.request(
        StaffMealServiceDefinition,
        book,
        book.requestType.fromPartial({
          idempotencyKey: key(),
          day: day(2026, 11, 17),
          siteId: sites[SITES.lernwil]!,
          ownMenu: MealMenu.MEAL_MENU_VEGETARIAN,
          guestMenu: MealMenu.MEAL_MENU_VEGETARIAN,
          guest: `Gast von ${seed.people.lukas.name}`,
        }),
      ),
    );

    // The first export holds the five new lines.
    await page.goto('/');
    await page.getByTestId('shell.nav.exports').click();
    await expect(page.getByTestId('mealExport.month')).toHaveValue('01.11.2026');
    await expect(page.getByTestId('mealExport.new')).toHaveText('5 neue Positionen');
    await expect(page.getByTestId('mealExport.history.none')).toBeVisible();
    const rows = await download(page);
    const leo = { external_id: LEO.externalId, debtor_email: seed.people.mirjam.email, cost_centre: '' };
    expect(rows).toHaveLength(5);
    expect(rows.filter((r) => r['kind'] === 'meals.subscription')).toEqual([
      expect.objectContaining({ ...leo, service_from: '2026-11-03', site: SITES.spielhausen, unit_price: '9.50' }),
      expect.objectContaining({ ...leo, service_from: '2026-11-05', site: SITES.spielhausen, unit_price: '9.50' }),
    ]);
    expect(rows).toContainEqual(
      expect.objectContaining({ ...leo, kind: 'meals.goodwill', service_from: '2026-11-12', amount: '-9.50' }),
    );
    expect(rows).toContainEqual(
      expect.objectContaining({
        kind: 'meals.staff',
        debtor_email: seed.people.lukas.email,
        cost_centre: '',
        site: SITES.lernwil,
        amount: '4.75',
      }),
    );
    expect(rows).toContainEqual(
      expect.objectContaining({
        kind: 'meals.guest',
        external_id: '',
        debtor_email: '',
        cost_centre: 'Verpflegung',
        amount: '9.50',
      }),
    );
    await expect(page.getByTestId('mealExport.note')).toHaveText(
      'mittagstisch-2026-11.csv heruntergeladen: 5 Positionen.',
    );
    await expect(page.getByTestId('mealExport.new')).toHaveText('0 neue Positionen');
    await shot('UJ-03.E11', 'Exports');

    // The second one holds none; both are in the history, the export in the audit trail.
    expect(await download(page)).toEqual([]);
    await expect(page.getByTestId('mealExport.note')).toHaveText('0 neue Positionen');
    const history = page.getByTestId('mealExport.history.row');
    await expect(history).toHaveCount(2);
    for (const text of ['Mittagstisch November 2026 (CSV)', seed.people.thomas.name, '0 Positionen'])
      await expect(history.nth(0)).toContainText(text);
    await expect(history.nth(1)).toContainText('5 Positionen');
    await karin.goto('/audit');
    await expect(
      karin.getByText('Mittagstisch 11.2026 für die Buchhaltung exportiert: 5 Positionen, 0 ohne externe ID'),
    ).toBeVisible();

    // December holds a line of Nora, whose guardians have no right *Rechnungen*: it is named and does not leave.
    await server.quiesce(); // her notices of the waiver are mailed before the next link
    await signInByLink(mirjam, server, mail, seed.people.mirjam.email);
    await mealCall(mirjam, server, 'subscribeMeals', {
      idempotencyKey: key(),
      studentId: await childId(mirjam, server, NORA.firstName),
      plan: {
        weekdays: [2],
        menu: MealMenu.MEAL_MENU_STANDARD,
        period: MealPeriod.MEAL_PERIOD_MONTH,
        firstDay: day(2026, 12, 1),
      },
    });
    await nobodyPays(karin, server, NORA.name);
    await page.goto('/exports');
    await page.getByTestId('mealExport.month').selectOption('01.12.2026');
    await expect(page.getByTestId('mealExport.unpaid')).toContainText(
      `1 Position ohne Zahler bleibt liegen: ${NORA.name}.`,
    );
    await expect(page.getByTestId('mealExport.new')).toHaveText('0 neue Positionen');
    await shot('UJ-03.E11', 'Exports');

    // A guardian and a teacher export nothing.
    const take = MealBillingServiceDefinition.methods.exportMealLines;
    const family = await rawRpc(mirjam.request, server.url);
    for (const raw of [family, rpc]) {
      const request = take.requestType.fromPartial({ idempotencyKey: key(), month: day(2026, 11, 1) });
      expect(await codeOf(firstValueFrom(raw.transport.request(MealBillingServiceDefinition, take, request)))).toBe(
        GrpcStatus.PERMISSION_DENIED,
      );
      raw.close();
    }
  });
});
