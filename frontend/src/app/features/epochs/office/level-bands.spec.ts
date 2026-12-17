import type { LevelBand } from '../../../../gen/schulkern/epochs/v1/catalog';
import { bandRange, lowest, rangesText } from './level-bands';

// The bands the server returns for a level without its own (16–18, 22–24, 28).
const DEFAULT_BANDS: readonly LevelBand[] = [
  { fromTenths: 160, toTenths: 180 },
  { fromTenths: 220, toTenths: 240 },
  { fromTenths: 280, toTenths: 280 },
];

// The workload bands of a level (slice 2D.25; UJ-17.S83, E64): a level reads its bands as "16–18 · 22–24 · 28" with the lowest
// value as its minimum, and the defaults are 16–18, 22–24 and 28.
describe('the bands of a level', () => {
  it('writes a range, and a fixed value as one number', () => {
    expect(bandRange({ fromTenths: 160, toTenths: 180 }, 'de-CH')).toBe('16–18');
    expect(bandRange({ fromTenths: 280, toTenths: 280 }, 'de-CH')).toBe('28');
    expect(bandRange({ fromTenths: 155, toTenths: 175 }, 'de-CH')).toBe('15,5–17,5');
    expect(bandRange({ fromTenths: 155, toTenths: 175 }, 'en')).toBe('15.5–17.5');
  });

  it('lists the bands of a level and the defaults', () => {
    expect(rangesText(DEFAULT_BANDS, 'de-CH')).toBe('16–18 · 22–24 · 28');
    expect(
      rangesText(
        [
          { fromTenths: 160, toTenths: 180 },
          { fromTenths: 200, toTenths: 220 },
        ],
        'de-CH',
      ),
    ).toBe('16–18 · 20–22');
    expect(rangesText([], 'de-CH')).toBe('');
  });

  it('takes the lowest value as the minimum', () => {
    expect(lowest(DEFAULT_BANDS)).toBe(160);
    expect(
      lowest([
        { fromTenths: 200, toTenths: 220 },
        { fromTenths: 150, toTenths: 180 },
      ]),
    ).toBe(150);
    expect(lowest([])).toBe(0);
  });
});
