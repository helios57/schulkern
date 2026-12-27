/** The longest side of the picture that leaves the device, and the most it may weigh (the server refuses more). */
const SIDE = 800;
const MOST = 200 << 10;

/**
 * Makes a chosen picture small enough for a signature, on white paper; undefined when it is none. Only the pixels leave the device.
 */
export async function signatureFromFile(file: File, document: Document): Promise<Uint8Array | undefined> {
  const url = URL.createObjectURL(file);
  try {
    const image = document.createElement('img');
    image.src = url;
    await image.decode();
    const canvas = document.createElement('canvas');
    for (let side = SIDE; side >= 200; side /= 2) {
      const scale = Math.min(1, side / Math.max(image.naturalWidth, image.naturalHeight));
      canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
      canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
      const paper = canvas.getContext('2d')!;
      const blank = paper.createImageData(canvas.width, canvas.height);
      blank.data.fill(255);
      paper.putImageData(blank, 0, 0);
      paper.drawImage(image, 0, 0, canvas.width, canvas.height);
      const small = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.9));
      if (small && small.size <= MOST) return new Uint8Array(await small.arrayBuffer());
    }
  } catch (error) {
    console.warn('the picture could not be read', error);
  } finally {
    URL.revokeObjectURL(url);
  }
  return undefined;
}

/** The bytes of a JPEG as an address a page can show. */
export function shown(picture: Uint8Array): string {
  let text = '';
  for (const b of picture) text += String.fromCharCode(b);
  return `data:image/jpeg;base64,${btoa(text)}`;
}
