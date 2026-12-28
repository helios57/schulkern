import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { ELIN } from '../../fixtures/decide';
import { loginStudents } from '../../fixtures/enrol-admin';
import { signInByLink, useSession } from '../../fixtures/login';
import { JOURNEY_DAY, plannerWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { askFor } from '../../fixtures/places';
import { epochOf, moduleId, offer, setRules } from '../../fixtures/warnings';
import { enrolAllFor, studentIds } from '../../fixtures/week';

// UJ-14.S19: *Meine Module* at a glance (slice 2C.10, feature epochs, boards Modules and TeacherModule).
// Lukas Meier (UP-04) has the page open while 12 students ask for a place in Holzwerkstatt II (max. 12, rule
// *Holzwerkstatt I besucht*) and Elin Bucher, who does not meet the rule, enrols anyway. The day is the journey's.

const card = (page: import('@playwright/test').Page, title: string) =>
  page
    .getByTestId('modules.card')
    .filter({ has: page.getByTestId('modules.card.title').getByText(title, { exact: true }) });

test.describe('UJ-14 Meine Module at a glance', () => {
  test('each module shows its facts and state; Holzwerkstatt II reads 12 von 12 Plätzen angefragt and 1 wartet auf Entscheid live; Teilnehmende opens the list @UJ-14.S19 @phone', async ({
    page,
    server,
    mail,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    await useSession(page, 'karin');
    const admin = await rawRpc(page.request, server.url);
    let holz: string;
    try {
      const world = await plannerWorld(admin);
      holz = world.offerings['holz']!;
      await setRules(admin, await moduleId(admin, 'Holzwerkstatt II'), [
        { requires: await moduleId(admin, 'Holzwerkstatt I') },
      ]);
      // A draft of Holzwerkstatt III for Epoch 2; Holzwerkstatt I has no offering in Epoch 2.
      await offer(
        admin,
        await moduleId(admin, 'Holzwerkstatt III'),
        'Lukas Meier',
        { epochId: (await epochOf(admin, 2)).id, weekday: 4, firstWindow: 4, lastWindow: 5 },
        false,
      );
    } finally {
      admin.close();
    }
    const [lukas, elin] = await Promise.all([newPage(), newPage()]);
    await Promise.all([useSession(lukas, 'lukas'), signInByLink(elin, server, mail, ELIN.email)]);
    await lukas.getByTestId('shell.nav.modules').click();

    // Each module shows its subject, kind, WS, its rules and its Epoch 2 state.
    const holz2 = card(lukas, 'Holzwerkstatt II');
    await expect(holz2.getByTestId('modules.card.meta')).toHaveText('Werken · Treffpunkt · 2 WS');
    await expect(holz2.getByTestId('modules.card.rules.count')).toHaveText('1 Regel:');
    await expect(holz2.getByTestId('modules.card.rules.text')).toHaveText('Holzwerkstatt I besucht');
    await expect(holz2.getByTestId('modules.card.state')).toHaveText('Freigegeben');
    await expect(card(lukas, 'Holzwerkstatt III').getByTestId('modules.card.state')).toHaveText('Entwurf');
    await expect(card(lukas, 'Holzwerkstatt I').getByTestId('modules.card.state')).toHaveText('Noch nicht angeboten');
    await expect(holz2.getByTestId('modules.card.requested')).toHaveText('0 von 12 Plätzen angefragt');
    await expect(holz2.getByTestId('modules.card.waiting')).toHaveCount(0);

    // Twelve students ask for a place (the school admin enrols them), and Elin enrols anyway.
    const admin2 = await rawRpc(page.request, server.url);
    try {
      const ids = await studentIds(admin2);
      await enrolAllFor(
        admin2,
        loginStudents()
          .filter((s) => s.name !== ELIN.name)
          .slice(0, 12)
          .map((s) => [ids.get(s.name)!, holz] as const),
      );
    } finally {
      admin2.close();
    }
    await askFor(elin, server, holz);

    // The card follows live.
    await expect(holz2.getByTestId('modules.card.requested')).toHaveText('12 von 12 Plätzen angefragt');
    await expect(holz2.getByTestId('modules.card.waiting')).toHaveText('1 wartet auf Entscheid');
    await shot('UJ-14.S19', 'Modules', lukas);

    // Teilnehmende opens the participant list of the offering.
    await (await openEpochs(holz2)).getByTestId('modules.card.people').click();
    await expect(lukas.getByTestId('tm.title')).toHaveText('Holzwerkstatt II');
    await expect(lukas.getByTestId('tm.asking')).toHaveCount(12);
    await shot('UJ-14.S19', 'TeacherModule', lukas);
  });
});
