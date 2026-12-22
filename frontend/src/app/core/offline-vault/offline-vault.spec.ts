import { TestBed } from '@angular/core/testing';
import { PageOwner } from '../page-owner';
import { SessionEnd } from '../session-end';
import { CHECK_MS, OfflineVault } from './offline-vault';

const HOUR = 3_600_000;
const bytes = (text: string) => new TextEncoder().encode(text);
const text = (value: Uint8Array | undefined) => value && new TextDecoder().decode(value);
const tick = (id: string) => ({ id, value: bytes(id) });

describe('OfflineVault', () => {
  let person = 'beat';
  const setUp = () => {
    TestBed.configureTestingModule({
      providers: [
        {
          provide: PageOwner,
          useValue: {
            get account() {
              return person;
            },
          },
        },
      ],
    });
    return { vault: TestBed.inject(OfflineVault), session: TestBed.inject(SessionEnd) };
  };
  const closes = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
  /** A trip with a list and three ticks. */
  const filled = async (vault: OfflineVault) => {
    const safe = await vault.open('bus-trip:t1', HOUR);
    await safe.put('trip', bytes('Leo'));
    for (const id of ['1', '2', '3']) await safe.add(tick(id));
    return safe;
  };
  beforeEach(() => {
    person = 'beat';
    vi.useFakeTimers({ now: new Date('2027-01-12T06:15:00Z') });
  });
  afterEach(() => vi.useRealTimers());

  it('gives back what it holds, in any page of the app, and nothing of another safe', async () => {
    const { vault } = setUp();
    const value = bytes('Leo');
    const safe = await vault.open('bus-trip:t1', HOUR);
    await safe.put('trip', value);
    value.fill(0);
    expect(text(await (await vault.open('bus-trip:t1', 0)).get('trip'))).toBe('Leo');
    expect(await (await vault.open('bus-trip:t2', HOUR)).get('trip')).toBeUndefined();
    expect(await vault.ids('bus-trip:')).toEqual(['bus-trip:t1', 'bus-trip:t2']);
    expect(await vault.ids('alarm:')).toEqual([]);
    await vault.destroy('bus-trip:t1');
    expect(await vault.has('bus-trip:t1')).toBe(false);
    // A handle from before is dead, and says so instead of losing a tick in silence.
    expect(await safe.add(tick('1'))).toBe(false);
    expect(vault.waiting()).toBe(0);
  });

  it('keeps a tick that is made while others are being sent, and counts the same one once', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    const sent = (await safe.waiting()).map((e) => e.id);
    await safe.add(tick('4'));
    await safe.add(tick('4'));
    await safe.remove(sent);
    expect((await safe.waiting()).map((e) => e.id)).toEqual(['4']);
    expect(vault.waiting()).toBe(1);
  });

  it('ends the list after its time and keeps the ticks; a clock that is set back prolongs nothing', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    vi.setSystemTime(new Date('2027-01-01T06:15:00Z'));
    await vi.advanceTimersByTimeAsync(HOUR - 1);
    expect(safe.listed()).toBe(true);
    expect(text(await safe.get('trip'))).toBe('Leo');
    await vi.advanceTimersByTimeAsync(1);
    // Nobody asked: the timer took it away.
    expect(safe.listed()).toBe(false);
    expect(await safe.get('trip')).toBeUndefined();
    expect(await safe.put('trip', bytes('Leo'))).toBe(false);
    // Another tick after the end of the list still counts.
    expect(await safe.add(tick('4'))).toBe(true);
    expect(vault.waiting()).toBe(4);
    expect(await vault.ids('bus-trip:')).toEqual(['bus-trip:t1']);
    await safe.remove(['1', '2', '3', '4']);
    expect(await vault.has('bus-trip:t1')).toBe(false);
  });

  it('ends the list of a device that slept: the elapsed time stood still, its clock went on', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    vi.setSystemTime(new Date('2027-01-12T09:00:00Z'));
    document.dispatchEvent(new Event('visibilitychange'));
    expect(safe.listed()).toBe(false);
    expect((await safe.waiting()).length).toBe(3);
    // Also when the screen was on all the time and nobody asks.
    const other = await vault.open('bus-trip:t2', HOUR);
    vi.setSystemTime(new Date('2027-01-12T12:00:00Z'));
    await vi.advanceTimersByTimeAsync(CHECK_MS);
    expect(other.listed()).toBe(false);
  });

  it('goes on until a later end, never ends earlier than it was opened for, and begins empty after its end', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    await vault.open('bus-trip:t1', 2 * HOUR);
    await vault.open('bus-trip:t1', 0);
    await vi.advanceTimersByTimeAsync(2 * HOUR - 1);
    expect(text(await safe.get('trip'))).toBe('Leo');
    await vi.advanceTimersByTimeAsync(1);
    expect(safe.listed()).toBe(false);
    const again = await vault.open('bus-trip:t1', HOUR);
    expect(await again.get('trip')).toBeUndefined();
    expect((await again.waiting()).length).toBe(3);
    expect(await again.put('trip', bytes('Mael'))).toBe(true);
    expect(again.listed()).toBe(true);
  });

  it('wipes everything when she signs out, and only the lists when the server ended the session', async () => {
    const { vault, session } = setUp();
    const safe = await filled(vault);
    await session.end('ended');
    expect(safe.listed()).toBe(false);
    expect((await safe.waiting()).length).toBe(3);
    expect(session.waiting()).toBe(3);
    const wiped = session.end();
    // At once, not when somebody waits for it.
    expect(session.waiting()).toBe(0);
    await wiped;
    expect(await safe.waiting()).toEqual([]);
  });

  it('is not opened or filled by a late answer until somebody has signed in', async () => {
    const { vault, session } = setUp();
    for (const reason of ['ended', 'left'] as const) {
      session.began();
      const before = await filled(vault);
      await session.end(reason);
      expect(await before.put('trip', bytes('Leo'))).toBe(false);
      expect(await before.add(tick('9'))).toBe(false);
      for (const id of ['bus-trip:t1', 'bus-trip:late']) {
        const late = await vault.open(id, HOUR);
        expect(await late.put('trip', bytes('Leo'))).toBe(false);
        expect(late.listed()).toBe(false);
      }
      expect(await vault.ids('')).toEqual(reason === 'ended' ? ['bus-trip:t1'] : []);
    }
    session.began();
    expect(await (await vault.open('bus-trip:t1', HOUR)).put('trip', bytes('Leo'))).toBe(true);
  });

  it('shows one person nothing of another, and her entries never count for the other', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    person = 'sandra';
    expect(await vault.has('bus-trip:t1')).toBe(false);
    expect(await vault.ids('')).toEqual([]);
    const hers = await vault.open('bus-trip:t1', HOUR);
    expect(await hers.get('trip')).toBeUndefined();
    expect(await hers.waiting()).toEqual([]);
    expect(await safe.add(tick('4'))).toBe(false);
    expect(vault.waiting()).toBe(0);
  });

  it('drops the list alone when a right is gone', async () => {
    const { vault } = setUp();
    const safe = await filled(vault);
    await vault.dropList('bus-trip:t1');
    expect(safe.listed()).toBe(false);
    expect(vault.waiting()).toBe(3);
  });

  it('lets the browser ask before the page closes, only while something waits', async () => {
    const { vault } = setUp();
    const safe = await vault.open('a', HOUR);
    await safe.put('trip', bytes('Leo'));
    expect(closes()).toBe(false);
    await safe.add(tick('1'));
    expect(closes()).toBe(true);
    await safe.remove(['1']);
    expect(closes()).toBe(false);
  });
});
