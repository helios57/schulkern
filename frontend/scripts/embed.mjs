// Copies the Angular build into backend/web/dist, where the Go binary embeds it.
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const from = join(root, 'frontend', 'dist', 'schulkern', 'browser');
const to = join(root, 'backend', 'web', 'dist');

if (!existsSync(join(from, 'index.html'))) {
  console.error(`embed: no build at ${from}`);
  process.exit(1);
}
mkdirSync(to, { recursive: true });
for (const name of readdirSync(to)) {
  if (name !== '.gitkeep') rmSync(join(to, name), { recursive: true, force: true });
}
cpSync(from, to, { recursive: true });
console.log(`embed: ${readdirSync(to).length - 1} entries in backend/web/dist`);
