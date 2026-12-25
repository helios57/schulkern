import { Component, provideZonelessChangeDetection, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Subject } from 'rxjs';
import { vi } from 'vitest';
import { I18n } from './i18n/i18n';
import { cardTexts, lazyCard } from './lazy-card';
import { EventStream } from './rpc/events';

@Component({ selector: 'sk-test-card', template: '' })
class Card {}

describe('a card that loads on its own', () => {
  it('comes with the connection when the network was away, and goes when it is not wanted any more', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const snapshots = new Subject<void>();
    TestBed.configureTestingModule({
      providers: [provideZonelessChangeDetection(), { provide: EventStream, useValue: { snapshots } }],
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
    snapshots.next();
    await settle();
    expect(card()).toBe(Card);
    snapshots.next();
    await settle();
    expect(load).toHaveBeenCalledTimes(3);
    on.set(false);
    await settle();
    expect(card()).toBeNull();
  });

  it('brings its texts with the connection when the network was away while they loaded', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    warn.mockClear();
    const snapshots = new Subject<void>();
    TestBed.configureTestingModule({
      providers: [provideZonelessChangeDetection(), { provide: EventStream, useValue: { snapshots } }],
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
    snapshots.next();
    await settle();
    expect(ready()).toBe(true);
    expect(TestBed.inject(I18n).t('two.title' as never)).toBe('Organisatorisches');
    // Once they are there, nothing is asked for again.
    window.dispatchEvent(new Event('online'));
    snapshots.next();
    await settle();
    expect(away).toHaveBeenCalledTimes(2);
  });
});
