import { imageBytes } from './image';

/** A picture of one colour as a small file. */
async function picture(width: number, height: number): Promise<File> {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  canvas.getContext('2d')!.fillRect(0, 0, width, height);
  const blob = await new Promise<Blob>((done) => canvas.toBlob((b) => done(b!), 'image/png'));
  return new File([blob], 'a.png', { type: 'image/png' });
}

describe('imageBytes', () => {
  it('sends a small file as it is, but makes one with too many pixels smaller', async () => {
    const [small, large] = [await picture(100, 100), await picture(2400, 1800)];
    expect(large.size).toBeLessThan(200 * 1024);
    const as = async (file: File, pixels?: number) => (await imageBytes(file, ['image/png'], pixels)).length;
    expect(await as(small, 2_000_000)).toBe(small.size);
    expect(await as(large)).toBe(large.size);
    const drawn = await imageBytes(large, ['image/png'], 2_000_000);
    const bitmap = await createImageBitmap(new Blob([drawn.slice()]));
    expect([bitmap.width, bitmap.height]).toEqual([1600, 1200]);
  });
});
