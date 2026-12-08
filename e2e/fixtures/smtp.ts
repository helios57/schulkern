import { type AddressInfo, type Server, type Socket, connect, createServer } from 'node:net';

/**
 * A local SMTP server for one test (slice 1A.7, UJ-17.S16): it answers 550 to RCPT TO for the seed
 * addresses it is told to refuse, as a mail server does for an address that does not exist (a hard
 * bounce), and hands every other message on to the shared Mailpit, where the mail fixture reads it
 * as always. Mailpit itself can only refuse recipients for all tests of a run at once, so the test
 * that needs a refusal gets this server of its own (test.use({ refuseMail: [...] })). Nothing is
 * faked: the app's SMTP client talks to a real server over TCP.
 *
 * The test build tags every recipient with its database ("besim.berisha+<database>@example.ch",
 * fixtures/mail.ts); the tag is ignored when the address is compared.
 */
export interface SmtpStub {
  /** host:port for SCHULKERN_TEST_SMTP_ADDR. */
  readonly addr: string;
  close(): Promise<void>;
}

/** The seed address of a tagged recipient: the tag after "+" dropped, lower case. */
export function untagged(address: string): string {
  const [local = '', domain = ''] = address.toLowerCase().split('@');
  return `${local.split('+')[0]}@${domain}`;
}

/** The address of "MAIL FROM:<a> …" or "RCPT TO:<a>". */
function addressOf(line: string): string {
  const rest = line.slice(line.indexOf(':') + 1).trim();
  const end = rest.indexOf('>');
  return (end >= 0 ? rest.slice(0, end) : rest).replace(/^</, '');
}

/** Reads the replies of an SMTP server: one per call, multi-line replies joined. */
class Replies {
  private buffer = '';
  private waiting: ((reply: string) => void)[] = [];
  private lines: string[] = [];

  constructor(socket: Socket) {
    socket.setEncoding('utf8');
    socket.on('data', (chunk: string) => {
      this.buffer += chunk;
      let end: number;
      while ((end = this.buffer.indexOf('\r\n')) >= 0) {
        const line = this.buffer.slice(0, end);
        this.buffer = this.buffer.slice(end + 2);
        this.lines.push(line);
        // "250-…" continues the reply, "250 …" ends it.
        if (/^\d{3}(?: |$)/.test(line)) {
          const reply = this.lines.join('\n');
          this.lines = [];
          this.waiting.shift()?.(reply);
        }
      }
    });
  }

  next(): Promise<string> {
    return new Promise((resolve) => this.waiting.push(resolve));
  }
}

/** Sends one message to the relay (Mailpit): the SMTP dialogue of a client, without TLS or AUTH. */
async function relay(addr: string, from: string, to: readonly string[], data: string): Promise<void> {
  const [host, port] = [addr.slice(0, addr.lastIndexOf(':')), Number(addr.slice(addr.lastIndexOf(':') + 1))];
  const socket = connect(port, host);
  const replies = new Replies(socket);
  const failed = new Promise<never>((_, reject) => socket.once('error', reject));
  const expectReply = async (prefix: string) => {
    const reply = await Promise.race([replies.next(), failed]);
    if (!reply.startsWith(prefix)) throw new Error(`relay: ${reply.split('\n')[0]}`);
  };
  const say = async (line: string, prefix: string) => {
    socket.write(line + '\r\n');
    await expectReply(prefix);
  };
  try {
    await expectReply('220');
    await say('EHLO localhost', '250');
    await say(`MAIL FROM:<${from}>`, '250');
    for (const r of to) await say(`RCPT TO:<${r}>`, '250');
    await say('DATA', '354');
    const stuffed = data
      .split('\r\n')
      .map((line) => (line.startsWith('.') ? '.' + line : line))
      .join('\r\n');
    await say(stuffed + (stuffed.endsWith('\r\n') ? '' : '\r\n') + '.', '250');
    await say('QUIT', '221');
  } finally {
    socket.destroy();
  }
}

/** Starts the server on 127.0.0.1 and a free port. */
export async function startSmtpStub(refused: readonly string[]): Promise<SmtpStub> {
  const relayAddr = process.env['SCHULKERN_TEST_SMTP_ADDR'];
  if (!relayAddr)
    throw new Error('SCHULKERN_TEST_SMTP_ADDR is not set; run the tests through ci/gates.sh or ci/dev.sh');
  const refuse = new Set(refused.map((a) => untagged(a)));
  const sockets = new Set<Socket>();
  const sessions = new Set<Promise<void>>();

  const server: Server = createServer((socket) => {
    sockets.add(socket);
    socket.setEncoding('utf8');
    let buffer = '';
    let from = '';
    let to: string[] = [];
    let data: string[] | null = null;
    // Lines are handled one after the other: a relay finishes before the next command is answered.
    let queue = Promise.resolve();
    const say = (line: string) => {
      if (!socket.destroyed) socket.write(line + '\r\n');
    };
    const handle = async (line: string): Promise<void> => {
      if (data) {
        if (line !== '.') {
          data.push(line.startsWith('.') ? line.slice(1) : line);
          return;
        }
        const message = data.join('\r\n') + '\r\n';
        data = null;
        try {
          await relay(relayAddr, from, to, message);
          say('250 2.0.0 queued');
        } catch {
          say('451 4.3.0 relay failed');
        }
        return;
      }
      const verb = line.split(' ')[0]!.toUpperCase();
      switch (verb) {
        case 'EHLO':
        case 'HELO':
          say('250 localhost');
          return;
        case 'MAIL':
          from = addressOf(line);
          to = [];
          say('250 2.1.0 ok');
          return;
        case 'RCPT': {
          const address = addressOf(line);
          if (refuse.has(untagged(address))) {
            say('550 5.1.1 no such user');
            return;
          }
          to.push(address);
          say('250 2.1.5 ok');
          return;
        }
        case 'DATA':
          data = [];
          say('354 end with a dot');
          return;
        case 'RSET':
        case 'NOOP':
          say('250 ok');
          return;
        case 'QUIT':
          say('221 bye');
          socket.end();
          return;
        default:
          say('502 unknown command');
      }
    };
    socket.on('data', (chunk: string) => {
      buffer += chunk;
      let end: number;
      while ((end = buffer.indexOf('\r\n')) >= 0) {
        const line = buffer.slice(0, end);
        buffer = buffer.slice(end + 2);
        queue = queue.then(() => handle(line));
      }
    });
    const done = new Promise<void>((resolve) => socket.once('close', () => resolve()));
    sessions.add(done);
    void done.then(() => {
      sockets.delete(socket);
      sessions.delete(done);
    });
    socket.on('error', () => socket.destroy());
    say('220 localhost ESMTP test');
  });

  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => resolve());
  });
  const { port } = server.address() as AddressInfo;
  return {
    addr: `127.0.0.1:${port}`,
    close: async () => {
      const closed = new Promise<void>((resolve) => server.close(() => resolve()));
      for (const socket of sockets) socket.destroy();
      await Promise.all([closed, ...sessions]);
    },
  };
}
