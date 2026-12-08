import { socketUrl, ticketSubprotocols } from './rpc';

describe('rpc', () => {
  it('opens the socket on the page origin, wss next to https', () => {
    expect(socketUrl({ protocol: 'https:', host: 'app.schulkern.test' })).toBe('wss://app.schulkern.test/rpc');
    expect(socketUrl({ protocol: 'http:', host: '127.0.0.1:41873' })).toBe('ws://127.0.0.1:41873/rpc');
  });

  it('retries a ticket endpoint that does not answer with a ticket, instead of giving up', async () => {
    // The Vitest server has no /auth/ws-ticket: 404 is a plain error (retried with backoff), not auth_failed.
    await expect(ticketSubprotocols()).rejects.toThrow('the ticket endpoint answered 404');
  });
});
