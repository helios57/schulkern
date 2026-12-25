import { expect, test } from '../../fixtures';
import { isMissing, isThere, openAlarm, plannedAtLernwil, startByRpc, tapsAt, tick } from '../../fixtures/alarm';
import { signIn, storedFactor, useSession } from '../../fixtures/login';
import { seed } from '../../fixtures/seed';

// UJ-09.S97: the search on the list of an alarm (slice 9B.41; REQ-CUST-GOV-078, REQ-CUST-SAFE-008, issue 505, board AssemblyPoint). Tuesday 2027-01-12.

test('a name is found and ticked, and the number of the missing stays the whole one @UJ-09.S97 @phone', async ({
  page: karin,
  server,
  mail,
  newPage,
  shot,
}) => {
  const claudia = await newPage();
  await useSession(karin, 'karin');
  await plannedAtLernwil(karin, server);
  await server.clock.set(tapsAt('14:05'));
  storedFactor(server, 'karin', seed.people.karin.email);
  await signIn(claudia, server, mail, seed.people.claudia.email);
  await openAlarm(claudia, await startByRpc(claudia, server, 'drill'));
  const open = claudia.getByTestId('alarm.open');
  const all = Number(await open.innerText());
  expect(all).toBeGreaterThan(5);
  const name = 'Julia W.';
  await claudia.getByTestId('search').fill('widmer jul');
  await expect(claudia.getByTestId('alarm.missing.person')).toHaveCount(1);
  await expect(isMissing(claudia, name)).toBeVisible();
  await expect(open).toHaveText(String(all));
  await shot('UJ-09.S97', 'AssemblyPoint', claudia);
  await tick(claudia, name);
  await expect(isThere(claudia, name)).toBeVisible();
  await expect(open).toHaveText(String(all - 1));
  // Nobody of those who are found is missing, and it still does not say that all are there.
  await expect(claudia.getByTestId('alarm.missing.person')).toHaveCount(0);
  await expect(claudia.getByTestId('alarm.allThere')).toHaveCount(0);
  await claudia.getByTestId('search').fill('');
  await expect(claudia.getByTestId('alarm.missing.person')).toHaveCount(all - 1);
});
