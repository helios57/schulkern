import { createHmac } from 'node:crypto';
import type { Server } from './harness';

/**
 * The code an authenticator app shows (RFC 6238: HMAC-SHA1, 30-second steps, 6 digits), computed
 * from the test clock, never from the real time (PLAN test architecture 3). The secret is the
 * Base32 text the set-up page shows, with or without its spaces.
 */
export function totpCode(secretBase32: string, at: Date): string {
  const secret = base32(secretBase32);
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(totpStep(at)));
  const sum = createHmac('sha1', secret).update(counter).digest();
  const offset = sum[sum.length - 1]! & 0x0f;
  const value = sum.readUInt32BE(offset) & 0x7fffffff;
  return String(value % 1_000_000).padStart(6, '0');
}

/** The number of the 30-second step an instant falls into. */
export const totpStep = (at: Date) => Math.floor(at.getTime() / 30_000);

/** The code of the server's clock. */
export async function currentCode(server: Server, secretBase32: string): Promise<string> {
  return totpCode(secretBase32, await server.clock.now());
}

const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';

function base32(text: string): Buffer {
  const clean = text.replace(/\s+/g, '').toUpperCase();
  let bits = 0;
  let value = 0;
  const out: number[] = [];
  for (const char of clean) {
    const index = ALPHABET.indexOf(char);
    if (index < 0) throw new Error(`the secret is not Base32: ${char}`);
    value = (value << 5) | index;
    bits += 5;
    if (bits >= 8) {
      out.push((value >>> (bits - 8)) & 0xff);
      bits -= 8;
      value &= (1 << bits) - 1;
    }
  }
  return Buffer.from(out);
}
