import type { Page } from '@playwright/test';
import { firstValueFrom } from 'rxjs';
import { LetterServiceDefinition } from '../../frontend/src/gen/schulkern/core/v1/letters';
import type { RawRpc } from './rpc';

/** A drawn line as the picture of a signature: nobody's real one. */
export async function drawnLine(page: Page): Promise<Buffer> {
  const url = await page.evaluate(() => {
    const canvas = document.createElement('canvas');
    [canvas.width, canvas.height] = [400, 120];
    const pen = canvas.getContext('2d')!;
    pen.lineWidth = 5;
    pen.moveTo(10, 90);
    pen.bezierCurveTo(120, 0, 220, 160, 390, 30);
    pen.stroke();
    return canvas.toDataURL('image/png');
  });
  return Buffer.from(url.split(',')[1]!, 'base64');
}

/** Stores a drawn line as the own signature of the client's person. */
export async function sign(rpc: RawRpc, page: Page): Promise<void> {
  await firstValueFrom(
    rpc.transport.request(LetterServiceDefinition, LetterServiceDefinition.methods.saveOwnSignature, {
      idempotencyKey: crypto.randomUUID(),
      function: '',
      picture: await drawnLine(page),
      removePicture: false,
    }),
  );
}

/** Says who signs for a site by name, as the school admin of the client. */
export async function signerOf(rpc: RawRpc, site: string, name: string): Promise<void> {
  const letters = LetterServiceDefinition;
  const now = await firstValueFrom(rpc.transport.request(letters, letters.methods.getLetterSettings, {}));
  const siteId = now.sites.find((s) => s.name === site)!.id;
  const { userId } = now.leaders.find((l) => l.name === name)!;
  await firstValueFrom(
    rpc.transport.request(letters, letters.methods.saveLetterRules, {
      idempotencyKey: crypto.randomUUID(),
      signers: [...now.signers.filter((s) => s.siteId !== siteId), { siteId, userId }],
      trialMonths: now.trialMonths,
      version: now.version,
      confirmedDeletions: 0,
      letterYears: now.letterYears,
      windowLeft: now.windowLeft,
      confirmedLetters: 0,
    }),
  );
}
