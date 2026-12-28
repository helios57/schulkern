import { firstValueFrom } from 'rxjs';
import { Role, SessionServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/session';
import { expect, test } from '../fixtures';
import { signIn } from '../fixtures/login';
import { rawRpc } from '../fixtures/rpc';
import { seed } from '../fixtures/seed';

// Slice K3: the signed-in shell over NgGoRPC, and the raw RPC client of the denial steps.
// (The steps of K3, UJ-01.E2–E4, are Go tests: backend/cmd/schulkern-e2e/server/socket_test.go.)

test.describe('signed-in shell', () => {
  test('talks NgGoRPC with a ticket and shows who is signed in, with the server day', async ({
    page,
    newTab,
    server,
    mail,
    shot,
  }) => {
    const mirjam = seed.people.mirjam;
    await signIn(page, server, mail, mirjam.email);

    // WhoAmI arrived over the socket: the person, the role, today on the server's clock.
    await expect(page.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);
    await expect(page.getByTestId('shell.start.today')).toHaveText('Montag, 11. Januar 2027');
    await expect(page.getByTestId('shell.start.email')).toHaveText(mirjam.email);
    await expect(page.getByTestId('shell.brand.school')).toHaveText(seed.school.name);
    await expect(page.getByTestId('shell.nav.start')).toHaveAttribute('aria-current', 'page');
    await expect.poll(async () => (await server.stats()).connections).toBeGreaterThanOrEqual(1);
    await shot('K3-smoke', 'Home');

    await page.getByTestId('shell.account.open').click();
    await expect(page.getByTestId('shell.account.name')).toHaveText(mirjam.name);
    await expect(page.getByTestId('shell.account.role')).toHaveText('Elternteil');
    await expect(page.getByTestId('shell.account.view')).toHaveCount(0);
    await shot('K3-smoke', 'Home-account');

    // A second tab shares the socket (one leader per browser) and shows the same person.
    const tab = await newTab();
    await tab.goto('/');
    await expect(tab.getByTestId('shell.start.title')).toHaveText(`Hallo ${mirjam.name}`);

    // Signing out closes the socket with 1008: both tabs end on the login page.
    await page.getByTestId('shell.account.signout').click();
    await expect(page).toHaveURL('/login');
    await expect(tab).toHaveURL('/login');
  });

  test('the raw RPC client runs in Node with a ticket from the context cookies', async ({ page, server, mail }) => {
    const mirjam = seed.people.mirjam;
    await signIn(page, server, mail, mirjam.email);

    const rpc = await rawRpc(page.request, server.url);
    try {
      const me = await firstValueFrom(
        rpc.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
      expect(me).toMatchObject({
        firstName: mirjam.firstName,
        lastName: mirjam.lastName,
        email: mirjam.email,
        roles: [Role.ROLE_GUARDIAN],
        today: { year: 2027, month: 1, day: 11 },
        locale: mirjam.locale,
      });
      expect(rpc.client.negotiatedSubprotocol()).toBe('nggorpc.v1');
    } finally {
      rpc.close();
    }

    // Without a session there is no ticket, so no socket.
    await page.request.post('/auth/logout');
    const refused = await page.request.post('/auth/ws-ticket');
    expect(refused.status()).toBe(401);
  });
});
