const CONSONANTS = 'bdfgmnrst';
const VOWELS = 'aeio';

/** A random number below n, without favouring any (crypto.getRandomValues, never Math.random). */
function below(n: number): number {
  const limit = Math.floor(0x1_0000_0000 / n) * n;
  const buffer = new Uint32Array(1);
  do crypto.getRandomValues(buffer);
  while (buffer[0]! >= limit);
  return buffer[0]! % n;
}

const syllable = () => CONSONANTS[below(CONSONANTS.length)]! + VOWELS[below(VOWELS.length)]!;

/**
 * A made-up password that a child can read, say and type: "Bamo-tige-47". A capital, small letters, two digits and a hyphen satisfy the usual rules of
 * the services; letters and digits that look alike (l, I, 1, O, 0, u, v) never appear. It has 107 million forms: enough for a login whose service
 * counts wrong attempts, never for something that can be tried offline.
 */
export function madeUp(): string {
  const [a, b, c, d] = [syllable(), syllable(), syllable(), syllable()];
  const digits = `${2 + below(8)}${2 + below(8)}`;
  return `${a[0]!.toUpperCase()}${a[1]}${b}-${c}${d}-${digits}`;
}

/** A pasted text as rows of cells: a column of a spreadsheet is one cell per line, several columns are separated by tabs. */
export function cells(text: string): string[][] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n');
  while (lines.length > 1 && lines.at(-1)!.trim() === '') lines.pop();
  return lines.map((line) => line.split('\t').map((c) => c.trim()));
}

/** Whether a slip can show every character (backend/internal/pdf Printable): another one would be refused by the server. */
export function printable(text: string): boolean {
  return /^[\x20-\x7e\xa0-\xff€‚„…‘’“”•–—]*$/.test(text);
}

/** The longest value of a field. */
export const MAX_VALUE = 200;
