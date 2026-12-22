import { MAX_LOGO_BYTES } from './theme';

/** The longest side of the PNG the studio makes: sharp enough for a printout and small enough for every email. */
const SIDE = 512;

/** The logo as it is uploaded, and as an address the preview can show. */
export interface LogoPng {
  png: Blob;
  url: string;
}

/** A file as a data: address: the policy lets a page show one, and nothing has to be released again. */
function dataUrl(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = () => reject(reader.error ?? new Error('the file could not be read'));
    reader.readAsDataURL(file);
  });
}

/** Why a chosen file is not taken as the logo. */
export type LogoProblem = 'big' | 'unreadable';

/**
 * Turns the chosen SVG or PNG into the PNG that is uploaded. The browser draws the file as an image, so nothing in an SVG
 * runs and nothing it links is loaded; only the pixels leave the device. The picture keeps its proportions and gets
 * smaller until it fits into the limit.
 */
export async function logoFromFile(file: File, document: Document): Promise<LogoPng | LogoProblem> {
  if (file.size > MAX_LOGO_BYTES) return 'big';
  const vector = file.type === 'image/svg+xml';
  if (!vector && file.type !== 'image/png') return 'unreadable';
  try {
    const image = document.createElement('img');
    image.src = await dataUrl(file);
    await image.decode();
    // An SVG may name no size of its own; then it is drawn as a square.
    const width = image.naturalWidth || SIDE;
    const height = image.naturalHeight || SIDE;
    const canvas = document.createElement('canvas');
    for (let side = SIDE; side >= 64; side /= 2) {
      const fit = side / Math.max(width, height);
      const scale = vector ? fit : Math.min(1, fit);
      canvas.width = Math.max(1, Math.round(width * scale));
      canvas.height = Math.max(1, Math.round(height * scale));
      canvas.getContext('2d')?.drawImage(image, 0, 0, canvas.width, canvas.height);
      const png = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'));
      if (png && png.size <= MAX_LOGO_BYTES) return { png, url: await dataUrl(png) };
    }
    return 'big';
  } catch (error) {
    console.warn('the logo could not be read', error);
    return 'unreadable';
  }
}
