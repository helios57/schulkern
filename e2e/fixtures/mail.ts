/**
 * The mail fixture (AGENTS.md §6.8): one Mailpit instance is shared by every test of a run, so a
 * test never clears the inbox and never reads it as a whole.
 *
 * Every test server runs on a clone of the same fixture template, so a seeded persona has the same
 * address in every clone. What keeps the tests apart is the mail transport of the test build
 * (backend/cmd/schulkern-e2e/mail.go): it adds the name of the server's database, which is unique
 * per server process, to the local part of every recipient. The fixture computes the same address
 * and reads only the mail that went to exactly that address:
 *
 *   const nora = 'nora.keller@demo.schulkern.test';   // the seed address, as the app knows it
 *   …the app sends a login link to nora…
 *   await server.quiesce();
 *   const [message] = await mail.to(nora);            // the mail of this test's server only
 *   expect(message.to).toEqual([mail.address(nora)]); // nora.keller+schulkern_t_3f9c…@demo.schulkern.test
 *
 * "No email" is asserted after quiesce(): expect(await mail.to(nora)).toEqual([]).
 */
export interface Mail {
  /** The address at which Mailpit holds this test's mail to a seed address: "<local>+<database>@<domain>". */
  address(seedAddress: string): string;
  /** The messages this test's server sent to a seed address, newest first. */
  to(seedAddress: string): Promise<Message[]>;
  /** The recipients of every message this test's server sent, to any address (tagged). */
  recipients(): Promise<string[]>;
}

export interface Message {
  id: string;
  from: string;
  /** The recipients as Mailpit holds them (tagged). */
  to: string[];
  subject: string;
  /** The plain-text part. */
  text: string;
  /** The HTML part (the school's design, slice 5A.1); empty without one. */
  html: string;
  /** The media types of the pictures inside the message (the school's logo). */
  pictures: string[];
  /** The names of the attached files. */
  files: string[];
}

interface Summary {
  ID: string;
  To: { Address: string }[] | null;
}
interface Detail {
  ID: string;
  From: { Address: string };
  To: { Address: string }[] | null;
  Subject: string;
  Text: string;
  HTML: string;
  Inline: { ContentType: string }[] | null;
  Attachments: { FileName: string }[] | null;
}

/**
 * The address the test build's transport writes to for a seed address. The same rule as
 * tagRecipient in backend/cmd/schulkern-e2e/mail.go; the smoke test holds the two together.
 */
export function taggedAddress(seedAddress: string, database: string): string {
  const match = /^([^\s@+<>,;"]+)@([^\s@+<>,;"]+)$/.exec(seedAddress);
  if (!match) {
    throw new Error(`${JSON.stringify(seedAddress)} is not a seed address: a plain "name@domain" without a tag`);
  }
  return `${match[1]}+${database}@${match[2]}`;
}

export function mailFor(database: string): Mail {
  const base = process.env['SCHULKERN_TEST_MAILPIT_URL'];
  const get = async <T>(path: string): Promise<T> => {
    if (!base) throw new Error('SCHULKERN_TEST_MAILPIT_URL is not set; run the tests through ci/gates.sh or ci/dev.sh');
    const response = await fetch(base + path);
    if (!response.ok) throw new Error(`Mailpit GET ${path}: ${response.status} ${await response.text()}`);
    return (await response.json()) as T;
  };
  const address = (seedAddress: string) => taggedAddress(seedAddress, database);

  return {
    address,
    to: async (seedAddress) => {
      const tagged = address(seedAddress);
      const query = encodeURIComponent(`to:"${tagged}"`);
      const { messages } = await get<{ messages: Summary[] }>(`/api/v1/search?query=${query}&limit=200`);
      const details = await Promise.all(messages.map((m) => get<Detail>(`/api/v1/message/${m.ID}`)));
      return (
        details
          // Mailpit's search matches parts of an address ("nora.keller+…" also finds
          // "eleonora.keller+…"); only a message with exactly this recipient is this address's mail.
          .filter((d) => (d.To ?? []).some((t) => t.Address === tagged))
          .map((d) => ({
            id: d.ID,
            from: d.From.Address,
            to: (d.To ?? []).map((t) => t.Address),
            subject: d.Subject,
            text: d.Text,
            html: d.HTML,
            pictures: (d.Inline ?? []).map((i) => i.ContentType),
            files: (d.Attachments ?? []).map((a) => a.FileName),
          }))
      );
    },
    recipients: async () => {
      // Every tagged recipient carries "+<database>@"; the search finds parts of addresses, so the
      // recipients are filtered once more.
      const tag = `+${database}@`;
      const query = encodeURIComponent(`to:"${tag}"`);
      const { messages } = await get<{ messages: Summary[] }>(`/api/v1/search?query=${query}&limit=1000`);
      return messages.flatMap((m) => (m.To ?? []).map((t) => t.Address)).filter((a) => a.includes(tag));
    },
  };
}
