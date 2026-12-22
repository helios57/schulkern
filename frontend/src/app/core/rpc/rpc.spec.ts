import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { PageOwner } from '../page-owner';
import { fakeDocument } from '../page-owner.testing';
import { socketUrl, ticketSubprotocols } from './rpc';

describe('rpc', () => {
  it('opens the socket on the page origin, wss next to https', () => {
    expect(socketUrl({ protocol: 'https:', host: 'app.schulkern.test' })).toBe('wss://app.schulkern.test/rpc');
    expect(socketUrl({ protocol: 'http:', host: '127.0.0.1:41873' })).toBe('ws://127.0.0.1:41873/rpc');
  });

  it('retries a ticket endpoint that does not answer with a ticket, instead of giving up', async () => {
    // The Vitest server has no /auth/ws-ticket: 404 is a plain error (retried with backoff), not auth_failed.
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    await expect(ticketSubprotocols(TestBed.inject(PageOwner))).rejects.toThrow('the ticket endpoint answered 404');
  });

  it('uses no ticket of another person: the page of the one before her is loaded anew', async () => {
    const page = { opened: [] as string[] };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: DOCUMENT, useValue: fakeDocument(page) }],
    });
    const owner = TestBed.inject(PageOwner);
    let user = 'mirjam';
    const fetched = vi
      .spyOn(window, 'fetch')
      .mockImplementation(async () => new Response(JSON.stringify({ ticket: 't', user }), { status: 200 }));
    try {
      const ticket = () => ticketSubprotocols(owner);
      owner.claim('mirjam');
      await expect(ticket()).resolves.toEqual(['nggorpc.v1', 'nggorpc.ticket.t']);
      expect(page.opened).toEqual([]);
      user = 'sandra';
      let used = false;
      void ticket().then(() => (used = true));
      await vi.waitUntil(() => page.opened.length > 0);
      expect(page.opened).toEqual(['/']);
      expect(used).toBe(false);
    } finally {
      fetched.mockRestore();
    }
  });
});
