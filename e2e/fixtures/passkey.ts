import type { CDPSession, Page } from '@playwright/test';

/** The virtual authenticator of a page's browser (Chrome DevTools Protocol, domain WebAuthn). */
export interface Authenticator {
  /**
   * Whether the person answers the device's prompt. While she does not, a prompt waits: the list under the
   * address field of the login page must not sign in by itself before the test clicks the button.
   */
  answers(on: boolean): Promise<void>;
  /** Whether the device checks who she is (fingerprint, face, PIN). */
  verifies(on: boolean): Promise<void>;
  /** How many passkeys the device holds. */
  count(): Promise<number>;
}

/**
 * Gives the page's browser a device of its own that can hold passkeys. The server of the test must be
 * reached as localhost (the harness option `host`).
 */
export async function addAuthenticator(page: Page): Promise<Authenticator> {
  const cdp: CDPSession = await page.context().newCDPSession(page);
  await cdp.send('WebAuthn.enable');
  const { authenticatorId } = await cdp.send('WebAuthn.addVirtualAuthenticator', {
    options: {
      protocol: 'ctap2',
      transport: 'internal',
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
  return {
    answers: async (enabled) =>
      void (await cdp.send('WebAuthn.setAutomaticPresenceSimulation', { authenticatorId, enabled })),
    verifies: async (isUserVerified) =>
      void (await cdp.send('WebAuthn.setUserVerified', { authenticatorId, isUserVerified })),
    count: async () => (await cdp.send('WebAuthn.getCredentials', { authenticatorId })).credentials.length,
  };
}
