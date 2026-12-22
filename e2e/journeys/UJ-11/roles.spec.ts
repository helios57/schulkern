import { firstValueFrom } from 'rxjs';
import {
  MasterDataServiceDefinition,
  PersonKind,
  PersonStatus,
} from '../../../frontend/src/gen/schulkern/core/v1/people';
import { expect, test } from '../../fixtures';
import { lukasHasMia } from '../../fixtures/exit';
import { START, confirmLink, factorOf, signIn } from '../../fixtures/login';
import { rawRpc } from '../../fixtures/rpc';
import { seed } from '../../fixtures/seed';
import { totpCode } from '../../fixtures/totp';

// UJ-11.S5: one account with two roles (slice 5C.4). Lukas Meier teaches, and his daughter Mia is in the Basisstufe.

test.use({ sessions: false });

const { karin, lukas } = seed.people;
// Roles 1 and 3 are ROLE_GUARDIAN and ROLE_TEACHER of schulkern.core.v1.Role.
const GUARDIAN = 'shell.account.role-1';
const TEACHER = 'shell.account.role-3';

test.describe('UJ-11 one account, several roles', () => {
  test('a teacher who is a father switches between his two views @UJ-11.S5 @phone', async ({
    page,
    newPage,
    server,
    mail,
    shot,
  }) => {
    const office = await newPage();
    await signIn(office, server, mail, karin.email);
    // With one role there is nothing to switch, and the header names no view.
    await office.getByTestId('shell.account.open').click();
    await expect(office.getByTestId('shell.account.view')).toHaveCount(0);
    await expect(office.getByTestId('shell.brand.view')).toHaveCount(0);
    await office.keyboard.press('Escape');

    // One sign-in, with the second factor his work asks for. When the office enters his daughter, his second view appears at
    // once; he stays a teacher, and his start page shows no child.
    await signIn(page, server, mail, lukas.email);
    await expect(page.getByTestId('shell.start.card')).toBeVisible();
    await expect(page.getByTestId('shell.brand.view')).toHaveCount(0);
    await lukasHasMia(office, server);
    await expect(page.getByTestId('shell.brand.view')).toHaveText('Ansicht: Lehrperson');
    await expect(page.getByTestId('shell.start.card')).toBeVisible();
    await expect(page.getByTestId('shell.children')).toHaveCount(0);
    // The narrow bar at the side has room for the view alone.
    const size = page.viewportSize()!;
    await page.setViewportSize({ width: 800, height: 800 });
    await expect(page.getByTestId('shell.brand.view')).toBeInViewport();
    await expect(page.getByTestId('shell.brand.school')).toBeHidden();
    await page.setViewportSize(size);
    await shot('UJ-11.S5', 'Home');

    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.view')).toHaveText('Ansicht');
    await expect(page.getByTestId(TEACHER)).toHaveAttribute('aria-current', 'true');
    await page.getByTestId(GUARDIAN).click();
    await expect(page).toHaveURL(START);
    await expect(page.getByTestId('shell.brand.view')).toHaveText('Ansicht: Elternteil');
    // The new page is said aloud and takes the keyboard, at its top.
    await expect(page.getByTestId('shell.viewNote')).toHaveText('Ansicht Elternteil');
    await expect(page.getByRole('main')).toBeFocused();
    // His child, and none of the children he coaches.
    await expect(page.getByTestId('shell.child.name')).toHaveText(['Mia Meier']);
    await expect(page.getByTestId('shell.child.coach')).toHaveText('Miriam Hofer');
    await shot('UJ-11.S5', 'Home');
    // The tab keeps the view.
    await page.reload();
    await expect(page.getByTestId('shell.brand.view')).toHaveText('Ansicht: Elternteil');
    await expect(page.getByTestId('shell.child.name')).toHaveText(['Mia Meier']);

    // The view is no right: the server refuses the office's list in either, and answers his children in either.
    const rpc = await rawRpc(page.request, server.url);
    try {
      const refused = await firstValueFrom(
        rpc.transport.request(MasterDataServiceDefinition, MasterDataServiceDefinition.methods.listPeople, {
          kind: PersonKind.PERSON_KIND_GUARDIAN,
          query: '',
          classId: '',
          status: PersonStatus.PERSON_STATUS_UNSPECIFIED,
          limit: 10,
          siteId: '',
        }),
      ).then(
        () => 0,
        (error: { code?: number }) => error.code,
      );
      expect(refused, 'PERMISSION_DENIED').toBe(7);
    } finally {
      rpc.close();
    }

    await page.getByTestId('shell.account.open').click();
    await page.getByTestId(TEACHER).click();
    await expect(page.getByTestId('shell.brand.view')).toHaveText('Ansicht: Lehrperson');
    await expect(page.getByTestId('shell.start.card')).toBeVisible();
    await expect(page.getByTestId('shell.children')).toHaveCount(0);

    // Whichever view he leaves in, the next sign-in link asks for the second factor before anything opens.
    await page.getByTestId('shell.account.open').click();
    await page.getByTestId(GUARDIAN).click();
    await expect(page.getByTestId('shell.child.name')).toBeVisible();
    await server.quiesce();
    await page.context().clearCookies();
    await confirmLink(page, server, mail, lukas.email);
    await expect(page).toHaveURL('/login/totp');
    expect((await page.request.post('/auth/ws-ticket')).status(), 'no socket before the factor').toBe(403);
    const now = await server.clock.advance('30s');
    await page.getByTestId('auth.totp.code').fill(totpCode(factorOf(server, lukas.email)!.secret, now));
    await page.getByTestId('auth.totp.submit').click();
    await expect(page).toHaveURL(START);
  });
});
