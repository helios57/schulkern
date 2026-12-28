import type { Page } from '@playwright/test';
import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../frontend/src/gen/schulkern/core/v1/settings';
import { CatalogServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/catalog';
import { ModuleServiceDefinition } from '../../../frontend/src/gen/schulkern/epochs/v1/modules';
import { OfferingFields } from '../../../frontend/src/gen/schulkern/epochs/v1/offerings';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import type { Server } from '../../fixtures/harness';
import { signIn, useSession } from '../../fixtures/login';
import { type RawRpc, rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';

// UJ-14.E16, E19, E20: the week programme of an offering (slice 2A.10, feature epochs, boards
// OfferingEdit and Modules). Lukas Meier (UP-04) teaches Holzwerkstatt II; he uses the session the
// setup project signed in for real (useSession). The student side of UJ-14.S24 (the section on the
// offering page, Diese Woche) belongs to the page OfferingInfo of slice 2B.3.

const catalog = CatalogServiceDefinition;

const card = (page: Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

const statusOf = (call: Promise<unknown>) =>
  call.then(
    () => GrpcStatus.OK,
    (error: { code?: GrpcStatus }) => error.code,
  );

async function withRpc<T>(page: Page, server: Server, fn: (rpc: RawRpc) => Promise<T>): Promise<T> {
  const rpc = await rawRpc(page.request, server.url);
  try {
    return await fn(rpc);
  } finally {
    rpc.close();
  }
}

const programme = (rpc: RawRpc, offeringId: string) =>
  firstValueFrom(rpc.transport.request(catalog, catalog.methods.getWeekProgramme, { offeringId })).then((r) => r.weeks);

/** The precondition: Lukas's Holzwerkstatt II released for Epoch 2 on Tue W4-W5 (as for UJ-14.E3). */
async function holzwerkstatt(rpc: RawRpc): Promise<{ offeringId: string; moduleId: string }> {
  const settings = (
    await firstValueFrom(
      rpc.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    )
  ).settings!;
  const modules = (
    await firstValueFrom(
      rpc.transport.request(ModuleServiceDefinition, ModuleServiceDefinition.methods.listMyModules, {
        archived: false,
      }),
    )
  ).modules;
  const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
  const moduleId = modules.find((m) => m.title === 'Holzwerkstatt II')!.id;
  const created = await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.createOffering, {
      idempotencyKey: crypto.randomUUID(),
      moduleId,
      teacherId: '',
      fields: OfferingFields.fromPartial({
        epochId: mine.epochs.find((e) => e.number === 2)!.id,
        weekday: 2,
        firstWindow: 4,
        lastWindow: 5,
        roomId: settings.rooms.find((r) => r.name === 'Werkraum')!.id,
        minParticipants: 6,
        maxParticipants: 12,
      }),
    }),
  );
  const offeringId = created.offering!.id;
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.releaseOffering, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      overrideReason: '',
    }),
  );
  return { offeringId, moduleId };
}

/** The programme of UJ-14.S24 as Lukas saved it: weeks 1 and 8 filled, and week 2 added by the school admin. */
async function saveProgramme(rpc: RawRpc, offeringId: string): Promise<void> {
  const weeks = await programme(rpc, offeringId);
  const filled = new Map<
    number,
    { topic?: string; input?: string; tasks?: string; handIn?: string; timeNeeded?: string }
  >([
    [
      1,
      {
        topic: 'Messen und Anreissen',
        input: 'Werkzeuge kennenlernen',
        tasks: 'Brett nach Plan anreissen',
        handIn: 'Anriss zeigen',
        timeNeeded: '1 h',
      },
    ],
    [2, { topic: 'Werkzeugpflege' }],
    [8, { topic: 'Lernkontrolle', handIn: 'Werkstück abgeben' }],
  ]);
  await firstValueFrom(
    rpc.transport.request(catalog, catalog.methods.saveWeekProgramme, {
      idempotencyKey: crypto.randomUUID(),
      offeringId,
      weeks: weeks
        .filter((w) => filled.has(w.position))
        .map((w) => ({
          weekStart: w.weekStart,
          texts: { topic: '', input: '', tasks: '', handIn: '', timeNeeded: '', ...filled.get(w.position)! },
        })),
    }),
  );
}

/** Opens the offering form of the released Holzwerkstatt II (*Angebot bearbeiten*). */
async function openForm(page: Page): Promise<void> {
  await page.getByTestId('shell.nav.modules').click();
  await (await openEpochs(card(page, 'Holzwerkstatt II'))).getByTestId('modules.card.change').click();
  await expect(page.getByTestId('offeringEdit.weeks')).toBeVisible();
}

test.describe('UJ-14 week programme', () => {
  test('copying Holzwerkstatt II into Epoch 3 (7 weeks): weeks 1 and 2 by position, week 8 named as dropped, nobody told @UJ-14.E16', async ({
    page,
    server,
    mail,
    shot,
  }) => {
    await server.clock.set('2026-12-01T09:00:00+01:00');
    await server.quiesce();
    await useSession(page, 'lukas');
    const { offeringId } = await withRpc(page, server, async (rpc) => {
      const made = await holzwerkstatt(rpc);
      await saveProgramme(rpc, made.offeringId);
      return made;
    });
    await server.quiesce();
    const before = await mail.recipients();
    await page.reload();
    await page.getByTestId('shell.nav.modules').click();

    await card(page, 'Holzwerkstatt II').getByTestId('modules.card.copy').click();
    await expect(page.getByTestId('modules.toast')).toHaveText(
      '«Holzwerkstatt II» als Entwurf aus Epoche 2 übernommen. Prüfen und freigeben.',
    );
    await expect(page.getByTestId('modules.toast.weeks')).toHaveText(
      'Epoche 3 hat 7 Wochen: Woche 8 («Lernkontrolle») wurde nicht übernommen.',
    );
    await shot('UJ-14.E16', 'Modules');

    // The new draft: weeks 1 and 2 as in Epoch 2, weeks 3 to 7 empty and open for text, no week 8.
    await (await openEpochs(card(page, 'Holzwerkstatt II'))).getByTestId('modules.card.change').click();
    await expect(page.getByTestId('offeringEdit.week.1.title')).toHaveText('Woche 1 · 04.–08.01.');
    await expect(page.getByTestId('offeringEdit.week.1.topic')).toHaveValue('Messen und Anreissen');
    await expect(page.getByTestId('offeringEdit.week.1.timeNeeded')).toHaveValue('1 h');
    await expect(page.getByTestId('offeringEdit.week.2.topic')).toHaveValue('Werkzeugpflege');
    for (const n of [3, 4, 5, 6, 7])
      for (const f of ['topic', 'input', 'tasks', 'handIn', 'timeNeeded'])
        await expect(page.getByTestId(`offeringEdit.week.${n}.${f}`)).toHaveValue('');
    await expect(page.getByTestId('offeringEdit.week.8')).toHaveCount(0);
    await shot('UJ-14.E16', 'OfferingEdit');
    await page.getByTestId('offeringEdit.week.3.topic').fill('Hobeln');
    await page.getByTestId('offeringEdit.weeks.save').click();
    await expect(page.getByTestId('offeringEdit.weeks.status')).toHaveText('Wochenprogramm gespeichert.');

    // The Epoch 2 offering and its programme are unchanged; nobody is notified.
    await withRpc(page, server, async (rpc) => {
      const source = await programme(rpc, offeringId);
      expect(source).toHaveLength(8);
      expect(source.filter((w) => w.texts?.topic).map((w) => [w.position, w.texts!.topic])).toEqual([
        [1, 'Messen und Anreissen'],
        [2, 'Werkzeugpflege'],
        [8, 'Lernkontrolle'],
      ]);
      const mine = await firstValueFrom(rpc.transport.request(catalog, catalog.methods.listMyOfferings, {}));
      const draft = mine.offerings.find((o) => o.moduleTitle === 'Holzwerkstatt II' && o.epochNumber === 3)!;
      expect((await programme(rpc, draft.id)).map((w) => w.texts!.topic)).toEqual([
        'Messen und Anreissen',
        'Werkzeugpflege',
        'Hobeln',
        '',
        '',
        '',
        '',
      ]);
    });
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
  });

  test('a task of 201 characters in week 3: the cell says the limit, nothing is saved, the other input stays; with 200 both are saved @UJ-14.E19', async ({
    page,
    server,
    shot,
  }) => {
    await server.clock.set('2026-10-06T09:00:00+02:00');
    await server.quiesce();
    await useSession(page, 'lukas');
    const { offeringId } = await withRpc(page, server, holzwerkstatt);
    await page.reload();
    await openForm(page);

    await page.getByTestId('offeringEdit.week.3.tasks').fill('a'.repeat(201));
    await page.getByTestId('offeringEdit.week.4.topic').fill('Hobeln');
    await page.getByTestId('offeringEdit.weeks.save').click();
    await expect(page.getByTestId('offeringEdit.week.3').getByText('Höchstens 200 Zeichen.')).toBeVisible();
    await expect(page.getByTestId('offeringEdit.week.4').getByText('Höchstens 200 Zeichen.')).toHaveCount(0);
    await expect(page.getByTestId('offeringEdit.week.4.topic')).toHaveValue('Hobeln');
    await shot('UJ-14.E19', 'OfferingEdit');
    await withRpc(page, server, async (rpc) => {
      expect((await programme(rpc, offeringId)).filter((w) => w.texts?.topic || w.texts?.tasks)).toHaveLength(0);
    });

    // With 200 characters both weeks are saved.
    await page.getByTestId('offeringEdit.week.3.tasks').fill('a'.repeat(200));
    await page.getByTestId('offeringEdit.weeks.save').click();
    await expect(page.getByTestId('offeringEdit.weeks.status')).toHaveText('Wochenprogramm gespeichert.');
    await expect(page.getByTestId('offeringEdit.week.3').getByText('Höchstens 200 Zeichen.')).toHaveCount(0);
    await withRpc(page, server, async (rpc) => {
      const weeks = await programme(rpc, offeringId);
      expect(weeks[2]!.texts!.tasks).toBe('a'.repeat(200));
      expect(weeks[3]!.texts!.topic).toBe('Hobeln');
    });
  });

  test('Simon Hunziker, who does not teach Holzwerkstatt II, is refused by SaveWeekProgramme; the programme stays @UJ-14.E20', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set('2026-10-06T09:00:00+02:00');
    await server.quiesce();
    await useSession(page, 'lukas');
    const { offeringId } = await withRpc(page, server, async (rpc) => {
      const made = await holzwerkstatt(rpc);
      await saveProgramme(rpc, made.offeringId);
      return made;
    });

    const simon = seed.roster.staff.find((x) => x.name === 'Simon Hunziker')!;
    const other = await newPage();
    await signIn(other, server, mail, simon.email);
    await server.quiesce();
    const before = await mail.recipients();
    const rpc = await rawRpc(other.request, server.url);
    try {
      const weeks = await programme(rpc, offeringId);
      const call = firstValueFrom(
        rpc.transport.request(catalog, catalog.methods.saveWeekProgramme, {
          idempotencyKey: crypto.randomUUID(),
          offeringId,
          weeks: [
            {
              weekStart: weeks[0]!.weekStart,
              texts: { topic: 'Von Simon', input: '', tasks: '', handIn: '', timeNeeded: '' },
            },
          ],
        }),
      );
      expect(await statusOf(call)).toBe(GrpcStatus.PERMISSION_DENIED);
      const after = await programme(rpc, offeringId);
      expect(after.filter((w) => w.texts?.topic).map((w) => w.texts!.topic)).toEqual([
        'Messen und Anreissen',
        'Werkzeugpflege',
        'Lernkontrolle',
      ]);
    } finally {
      rpc.close();
    }
    await server.quiesce();
    expect(await mail.recipients()).toEqual(before);
    // Lukas still sees his own programme in the form.
    await page.reload();
    await openForm(page);
    await expect(page.getByTestId('offeringEdit.week.1.topic')).toHaveValue('Messen und Anreissen');
    await shot('UJ-14.E20', 'OfferingEdit');
  });
});
