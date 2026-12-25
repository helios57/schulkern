import { Component, provideZonelessChangeDetection, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { BehaviorSubject } from 'rxjs';
import { vi } from 'vitest';
import { I18n } from './i18n/i18n';
import { cardTexts, lazyCard } from './lazy-card';

@Component({ selector: 'sk-test-card', template: '' })
class Card {}

/** The socket is away for a moment and back: whoever was gone, the network or only the server. */
const back = (state: BehaviorSubject<ConnectionState>) => {
  state.next(ConnectionState.Reconnecting);
  state.next(ConnectionState.Connected);
};
const away = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module'));
const settle = async () => {
  TestBed.tick();
  for (let turn = 0; turn < 12; turn++) await Promise.resolve();
};
/** A card while the connection is `state`, whose first loads are `loads`; after them it is there. */
const cardWith = (state: BehaviorSubject<ConnectionState>, ...loads: (() => Promise<never>)[]) => {
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  TestBed.configureTestingModule({
    providers: [provideZonelessChangeDetection(), { provide: NG_GO_RPC_CLIENT, useValue: { connectionState$: state } }],
  });
  const load = vi.fn(() => Promise.resolve(Card));
  for (const x of loads) load.mockImplementationOnce(x);
  return { load, card: TestBed.runInInjectionContext(() => lazyCard(load)) };
};

describe('a card that loads on its own', () => {
  it('comes with the connection when the network was away, and goes when it is not wanted any more', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const state = new BehaviorSubject(ConnectionState.Connected);
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        { provide: NG_GO_RPC_CLIENT, useValue: { connectionState$: state } },
      ],
    });
    const on = signal(true);
    const load = vi.fn(() => Promise.resolve(Card));
    load.mockImplementationOnce(() => Promise.reject(new TypeError('Failed to fetch')));
    load.mockImplementationOnce(() => Promise.reject(new TypeError('Failed to fetch')));
    const card = TestBed.runInInjectionContext(() => lazyCard(load, on));
    const settle = async () => {
      TestBed.tick();
      for (let turn = 0; turn < 5; turn++) await Promise.resolve();
    };
    await settle();
    expect(card()).toBeNull();
    expect(warn).toHaveBeenCalledOnce();
    // The device says that the network is back, but it is not there yet; then the live connection comes.
    window.dispatchEvent(new Event('online'));
    await settle();
    expect(card()).toBeNull();
    expect(load).toHaveBeenCalledTimes(2);
    back(state);
    await settle();
    expect(card()).toBe(Card);
    back(state);
    await settle();
    expect(load).toHaveBeenCalledTimes(3);
    on.set(false);
    await settle();
    expect(card()).toBeNull();
  });

  it('brings its texts with the connection when the network was away while they loaded', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    warn.mockClear();
    const state = new BehaviorSubject(ConnectionState.Connected);
    TestBed.configureTestingModule({
      providers: [
        provideZonelessChangeDetection(),
        { provide: NG_GO_RPC_CLIENT, useValue: { connectionState$: state } },
      ],
    });
    const there = vi.fn(() => Promise.resolve({ title: 'Angaben' }));
    const away = vi.fn(() => Promise.resolve({ title: 'Organisatorisches' }));
    away.mockImplementationOnce(() => Promise.reject(new TypeError('Failed to fetch dynamically imported module')));
    const ready = TestBed.runInInjectionContext(() => cardTexts(['one', there], ['two', away]));
    const settle = async () => {
      for (let turn = 0; turn < 10; turn++) await Promise.resolve();
    };
    await settle();
    expect(ready()).toBe(false);
    expect(warn).toHaveBeenCalledOnce();
    back(state);
    await settle();
    expect(ready()).toBe(true);
    expect(TestBed.inject(I18n).t('two.title' as never)).toBe('Organisatorisches');
    // Once they are there, nothing is asked for again.
    window.dispatchEvent(new Event('online'));
    back(state);
    await settle();
    expect(away).toHaveBeenCalledTimes(2);
  });

  it('comes when only the server was away, without a word of the device', async () => {
    const state = new BehaviorSubject(ConnectionState.Reconnecting);
    const { card, load } = cardWith(state, away);
    await settle();
    expect(card()).toBeNull();
    state.next(ConnectionState.Connected);
    await settle();
    expect(card()).toBe(Card);
    expect(load).toHaveBeenCalledTimes(2);
  });

  it('comes with the word of the device alone, when the socket outlasted the gap', async () => {
    const { card } = cardWith(new BehaviorSubject<ConnectionState>(ConnectionState.Connected), away);
    await settle();
    expect(card()).toBeNull();
    window.dispatchEvent(new Event('online'));
    await settle();
    expect(card()).toBe(Card);
  });

  it('is asked for again when the connection came back while the lost try still hung', async () => {
    const state = new BehaviorSubject(ConnectionState.Connected);
    let fail: (error: Error) => void = () => undefined;
    const { card, load } = cardWith(state, () => new Promise<never>((_, reject) => (fail = reject)));
    await settle();
    back(state);
    await settle();
    expect(load).toHaveBeenCalledOnce();
    fail(new TypeError('Failed to fetch'));
    await settle();
    expect(card()).toBe(Card);
  });
});
