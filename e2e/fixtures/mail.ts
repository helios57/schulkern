/**
 * The mail fixture (AGENTS.md §6.8): one Mailpit instance is shared by every test of a run, so a
 * test never clears the inbox and never reads it as a whole. It reads only the mail of recipient
 * addresses that no other test uses: an address is derived from the test's database clone, whose
 * name is unique per server process.
 *
 *   const nora = mail.address('nora');   // nora+schulkern_t_3f9c…@demo.schulkern.test
 *   …the app sends a login link to nora…
 *   await server.quiesce();
 *   const [message] = await mail.to(nora);
 *
 * "No email" is asserted after quiesce(): expect(await mail.to(nora)).toEqual([]).
 */
export interface Mail {
  /** A recipient address of this test only: "<name>+<database>@demo.schulkern.test". */
  address(name: string): string;
  /** The messages Mailpit holds for one of this test's addresses, newest first. */
  to(address: string): Promise<Message[]>;
}

export interface Message {
  id: string;
  from: string;
  to: string[];
  subject: string;
  /** The plain-text part. */
  text: string;
}

/** The reserved domain of test mail (AGENTS.md §0.8); it never leaves Mailpit. */
const DOMAIN = 'demo.schulkern.test';

interface Summary {
  ID: string;
}
interface Detail {
  ID: string;
  From: { Address: string };
  To: { Address: string }[] | null;
  Subject: string;
  Text: string;
}

export function mailFor(database: string): Mail {
  const base = process.env['SCHULKERN_TEST_MAILPIT_URL'];
  const get = async <T>(path: string): Promise<T> => {
    if (!base) throw new Error('SCHULKERN_TEST_MAILPIT_URL is not set; run the tests through ci/gates.sh or ci/dev.sh');
    const response = await fetch(base + path);
    if (!response.ok) throw new Error(`Mailpit GET ${path}: ${response.status} ${await response.text()}`);
    return (await response.json()) as T;
  };
  const suffix = `+${database}@${DOMAIN}`;

  return {
    address: (name) => {
      if (!/^[a-z0-9.-]+$/.test(name))
        throw new Error(`mail.address(${JSON.stringify(name)}): use a-z, 0-9, "." and "-"`);
      return name + suffix;
    },
    to: async (address) => {
      // The guard that keeps tests apart: a query for a shared address would see other tests' mail.
      if (!address.endsWith(suffix)) {
        throw new Error(`mail.to(${JSON.stringify(address)}): not an address of this test; use mail.address(name)`);
      }
      const query = encodeURIComponent(`to:"${address}"`);
      const { messages } = await get<{ messages: Summary[] }>(`/api/v1/search?query=${query}&limit=50`);
      const details = await Promise.all(messages.map((m) => get<Detail>(`/api/v1/message/${m.ID}`)));
      return details.map((d) => ({
        id: d.ID,
        from: d.From.Address,
        to: (d.To ?? []).map((t) => t.Address),
        subject: d.Subject,
        text: d.Text,
      }));
    },
  };
}
