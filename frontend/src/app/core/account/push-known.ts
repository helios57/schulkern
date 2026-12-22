/** Where this browser remembers the address the server knows: the browser itself can lose or change its subscription at any time. */
const KNOWN = 'schulkern.push';

/** The pushes to this browser: the address, and the account they are for. */
export interface KnownPush {
  readonly endpoint: string;
  readonly account: string;
}

const NONE: KnownPush = { endpoint: '', account: '' };

export function knownPush(): KnownPush {
  try {
    const { endpoint, account } = JSON.parse(localStorage.getItem(KNOWN) ?? '{}') as Partial<KnownPush>;
    return endpoint && account ? { endpoint, account } : NONE;
  } catch {
    return NONE;
  }
}

/** Without an address nothing is remembered any more. */
export function rememberPush(endpoint: string, account: string): void {
  try {
    if (endpoint) localStorage.setItem(KNOWN, JSON.stringify({ endpoint, account }));
    else localStorage.removeItem(KNOWN);
  } catch {
    // Without a store the browser's own subscription is all that is known.
  }
}
