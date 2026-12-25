import type { Page } from '@playwright/test';
import { expect, test } from '../../fixtures';
import {
  endByRpc,
  isThere,
  openAlarm,
  plannedAtLernwil,
  startByRpc,
  tapsAt,
  tick,
  tickTheRest,
} from '../../fixtures/alarm';
import { PETRA } from '../../fixtures/lists';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { losesNetwork } from '../../fixtures/offline';
import { seed } from '../../fixtures/seed';

// UJ-09.S90: the assembly point opens again without a network (slice 7B.9; REQ-CUST-SAFE-008, REQ-TECH-RPC-010, REQ-TECH-SEC-007, board AssemblyPoint). It
// needs the feature safety. The day is Tuesday 2027-01-12.

/** What the phone keeps of an alarm: the names of its databases, and whether the browser still knows whose it is. */
const onTheDisk = (page: Page) =>
  page.evaluate(async () => ({
    databases: (await indexedDB.databases()).map((d) => d.name),
    owner: localStorage.getItem('sk.alarm'),
  }));

test('the phone drops the page without a network: the running alarm opens again with his ticks, which go out once, and nothing stays after the end @UJ-09.S90 @phone', async ({
  page: lukas,
  server,
  mail,
  newPage,
  shot,
}) => {
  const [karin, petra] = [await newPage(), await newPage()];
  await useSession(karin, 'karin');
  await plannedAtLernwil(karin, server);
  await server.clock.set(tapsAt('14:05'));
  storedFactor(server, 'lukas', seed.people.lukas.email);
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(petra, server, mail, PETRA.email);
  const id = await startByRpc(petra, server, 'drill');
  await openAlarm(petra, id);
  const his = await losesNetwork(lukas);
  // Nothing is lost when this page closes, so the browser never asks.
  const asked: string[] = [];
  lukas.on('dialog', (dialog) => {
    asked.push(dialog.type());
    void dialog.accept();
  });
  await signIn(lukas, server, mail, seed.people.lukas.email);
  await openAlarm(lukas, id);
  const all = Number(await lukas.getByTestId('alarm.open').textContent());
  // The app is on the phone as soon as the list is: the worker answers for the page then.
  await expect.poll(() => lukas.evaluate(async () => (await caches.match('/'))?.ok)).toBe(true);
  expect(await onTheDisk(lukas)).toEqual({ databases: ['schulkern-alarm'], owner: expect.any(String) });

  await his.lose();
  await tick(lukas, 'Mia R.');
  await tick(lukas, 'Kevin I.');
  await expect(lukas.getByTestId('alarm.waiting')).toHaveText('2 Einträge warten.');

  // The phone sleeps and drops the page; he opens Schulkern again.
  await lukas.goto('/');
  await expect(lukas.getByTestId('alarm.since')).toHaveText('Übung in Lernwil seit 14:05');
  await expect(lukas.getByTestId('alarm.offline')).toContainText('Kein Netz');
  await expect(lukas.getByTestId('alarm.waiting')).toHaveText('2 Einträge warten.');
  await expect(isThere(lukas, 'Mia R.')).toHaveCount(1);
  await expect(isThere(lukas, 'Kevin I.')).toHaveCount(1);
  await tick(lukas, 'Emma V.');
  await expect(lukas.getByTestId('alarm.waiting')).toHaveText('3 Einträge warten.');
  await expect(lukas.getByTestId('alarm.open')).toHaveText(String(all - 3));
  // What needs the school is not offered here.
  for (const needs of ['alarm.end', 'alarm.add']) await expect(lukas.getByTestId(needs)).toHaveCount(0);
  await shot('UJ-09.S90', 'AssemblyPoint', lukas);

  // Nothing else opens, and the page says so.
  await lukas.goto('/overview');
  await expect(lukas).toHaveURL('/overview');
  await expect(lukas.getByTestId('alarm.standby')).toContainText('Ohne Netz öffnet sich nur der Sammelplatz.');
  await expect(isThere(lukas, 'Emma V.')).toHaveCount(1);
  await expect(petra.getByTestId('alarm.open')).toHaveText(String(all));

  // The network is back, but slow: a whole page and its first question take longer than the phone waits for them. The page of the alarm opens by itself all
  // the same, without a full load, and Petra sees each tick once.
  const slow = lukas.context();
  await slow.route('**/*', async (route, request) => {
    if (request.resourceType() === 'document') return; // it does not come
    if (new URL(request.url()).pathname === '/auth/session') await lukas.locator('main').waitFor();
    await route.continue();
  });
  await his.find();
  await expect(lukas).toHaveURL(`/attendance/assembly/${id}`);
  for (const p of [lukas, petra]) {
    await expect(p.getByTestId('alarm.open')).toHaveText(String(all - 3));
    await expect(isThere(p, 'Emma V.')).toContainText('Lukas Meier, 14:0');
  }
  await expect(lukas.getByTestId('alarm.offline')).toHaveCount(0);
  await expect(lukas.getByTestId('alarm.waiting')).toHaveCount(0);
  await slow.unrouteAll({ behavior: 'ignoreErrors' });

  // The network hangs: the server takes every question and answers none, and the page opens all the same.
  const release = server.hang();
  await lukas.goto('/');
  await expect(lukas.getByTestId('alarm.since')).toHaveText('Übung in Lernwil seit 14:05');
  await expect(isThere(lukas, 'Emma V.')).toHaveCount(1);
  release();
  await lukas.reload();
  await expect(lukas.getByTestId('alarm.standby')).toHaveCount(0);

  // The end: neither the list nor a tick is on the phone any more, whatever page he is on, and without a network nothing of it opens.
  await openAlarm(lukas, id);
  await lukas.getByTestId('shell.nav.daily').click();
  await expect(lukas.getByTestId('alarm.bar')).toBeVisible();
  await tickTheRest(petra, server, id);
  await endByRpc(petra, server, id);
  await expect(lukas.getByTestId('alarm.bar')).toHaveCount(0);
  await expect.poll(() => onTheDisk(lukas)).toEqual({ databases: [], owner: null });
  await his.lose();
  await lukas.goto('/');
  await expect(lukas.getByTestId('alarm.standby')).toBeVisible();
  await expect(lukas.getByTestId('alarm.since')).toHaveCount(0);
  await his.find();

  // An alarm that runs on his phone when somebody else signs in there is never hers.
  await server.clock.set(tapsAt('14:15'));
  const second = await startByRpc(petra, server, 'drill');
  await expect(lukas.getByTestId('alarm.bar')).toBeVisible();
  await openAlarm(lukas, second);
  await expect.poll(async () => (await onTheDisk(lukas)).databases).toEqual(['schulkern-alarm']);
  await signIn(lukas, server, mail, seed.people.karin.email);
  await expect.poll(async () => (await onTheDisk(lukas)).databases).toEqual([]);
  expect(asked).toEqual([]);
});
