/** The largest image an item takes (internal/core/feedback MaxImageBytes): one NgGoRPC frame holds it. */
export const MAX_IMAGE_BYTES = 200 * 1024;

const SENT_AS_IS = ['image/png', 'image/jpeg', 'image/webp'];

/** Thrown when a file cannot become an image the server takes. */
export class UnusableImageError extends Error {}

/** Whether a picture has at most so many pixels; false for one the browser cannot read. */
async function within(file: Blob, pixels: number): Promise<boolean> {
  if (pixels === Infinity) return true;
  const bitmap = await createImageBitmap(file).catch(() => undefined);
  const fits = !!bitmap && bitmap.width * bitmap.height <= pixels;
  bitmap?.close();
  return fits;
}

/**
 * The bytes to send for a picked file: a PNG, JPEG or WebP that fits is sent as it is; anything
 * larger (a phone photo), with more pixels, or of a type that is not in asIs, is drawn smaller and sent as JPEG, step by step until it fits.
 */
export async function imageBytes(
  file: Blob,
  asIs: readonly string[] = SENT_AS_IS,
  pixels = Infinity,
): Promise<Uint8Array> {
  if (asIs.includes(file.type) && file.size <= MAX_IMAGE_BYTES && (await within(file, pixels)))
    return new Uint8Array(await file.arrayBuffer());
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file);
  } catch {
    throw new UnusableImageError();
  }
  try {
    for (const edge of [1600, 1200, 900, 600]) {
      for (const quality of [0.85, 0.7, 0.55]) {
        const blob = await scaled(bitmap, edge, quality);
        if (blob && blob.size <= MAX_IMAGE_BYTES) return new Uint8Array(await blob.arrayBuffer());
      }
    }
  } finally {
    bitmap.close();
  }
  throw new UnusableImageError();
}

function scaled(bitmap: ImageBitmap, edge: number, quality: number): Promise<Blob | null> {
  const factor = Math.min(1, edge / Math.max(bitmap.width, bitmap.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(bitmap.width * factor));
  canvas.height = Math.max(1, Math.round(bitmap.height * factor));
  canvas.getContext('2d')?.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality));
}
