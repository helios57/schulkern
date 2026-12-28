import { GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionServiceDefinition,
  CompletionStatus,
} from '../../../frontend/src/gen/schulkern/epochs/v1/completions';
import { expect, test } from '../../fixtures';
import { openEpochs } from '../../fixtures/epoch-groups';
import { useSession } from '../../fixtures/login';
import { JOURNEY_DAY, searchWorld } from '../../fixtures/planner';
import { rawRpc } from '../../fixtures/rpc';
import { studentId } from '../../fixtures/warnings';
import { codeOf } from '../../fixtures/weekplans';

// UJ-02.E9: a teacher who does not teach an offering cannot record its completions (slice 2F.1, feature epochs, board Modules).
// Robotik-Labor is Simon Hunziker's; Lukas Meier gets PERMISSION_DENIED from a raw call and finds neither *Teilnehmende* nor
// *Abschluss* for it in *Meine Module*.

const completions = CompletionServiceDefinition;

test.describe('UJ-02 completions of another offering', () => {
  test('Lukas records a completion for Robotik-Labor by a raw call: PERMISSION_DENIED, and no entry in Meine Module @UJ-02.E9', async ({
    server,
    page,
    newPage,
    shot,
  }) => {
    await server.clock.set(JOURNEY_DAY);
    await server.quiesce();
    const office = await newPage();
    await useSession(office, 'karin');
    const admin = await rawRpc(office.request, server.url);
    let world;
    let nora;
    try {
      world = await searchWorld(admin);
      nora = await studentId(admin, 'Norah Keller');
    } finally {
      admin.close();
    }
    await useSession(page, 'lukas');
    const rpc = await rawRpc(page.request, server.url);
    try {
      const code = await codeOf(
        firstValueFrom(
          rpc.transport.request(completions, completions.methods.recordCompletions, {
            idempotencyKey: crypto.randomUUID(),
            offeringId: world.offerings['robotik']!,
            entries: [
              {
                studentId: nora,
                status: CompletionStatus.COMPLETION_STATUS_COMPLETED,
                comment: '',
                testsPercent: undefined,
                assignmentsPercent: undefined,
                assessedOn: undefined,
                requiredPercent: undefined,
                goalLevels: [],
                upgrades: [],
                clear: false,
              },
            ],
          }),
        ),
      );
      expect(code).toBe(GrpcStatus.PERMISSION_DENIED);
    } finally {
      rpc.close();
    }

    // *Meine Module* holds his own modules with their participants; Robotik-Labor is not among them.
    await page.goto('/modules');
    await expect(page.getByTestId('modules.card').first()).toBeVisible();
    await expect(
      page
        .getByTestId('modules.card')
        .filter({ has: page.getByTestId('modules.card.title').getByText('Robotik-Labor', { exact: true }) }),
    ).toHaveCount(0);
    await openEpochs(
      page
        .getByTestId('modules.card')
        .filter({ has: page.getByTestId('modules.card.people') })
        .first(),
    );
    await expect(page.getByTestId('modules.card.people').first()).toBeVisible();
    await shot('UJ-02.E9', 'Modules', page);
  });
});
