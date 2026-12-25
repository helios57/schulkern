import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { ConnectionState, GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { BehaviorSubject, of } from 'rxjs';
import { Notification } from '../../../gen/schulkern/account/v1/account';
import { shellDictionary } from '../shell/shell.i18n';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { SessionStore } from '../rpc/session.store';
import { NotificationOpenPage } from './notification-open.page';
import { notificationsDictionary } from './notifications.i18n';
import { NotificationStore } from './notifications.store';

const entry = Notification.fromPartial({ id: 'old', what: 'Coach von Elin: A → B', button: 'Zum Start', link: '/' });
const refused = (code: GrpcStatus) => Promise.reject(new GrpcError(code, 'x'));

/** The page of a notice that is older than the list the page has loaded; answer is what the server says when it is asked for. */
async function render(answer: () => Promise<Notification>) {
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  const state = new BehaviorSubject<ConnectionState>(ConnectionState.Connected);
  const reads = signal(1);
  const server = { answer, asked: 0 };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: NG_GO_RPC_CLIENT, useValue: { connectionState$: state } },
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'old' })) } },
      { provide: NavigationNote, useValue: {} },
      { provide: SessionStore, useValue: { me: () => undefined, roles: () => [] } },
      {
        provide: NotificationStore,
        useValue: {
          reads,
          items: signal([Notification.fromPartial({ id: 'another' })]),
          open: () => {
            server.asked++;
            return server.answer();
          },
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('shell', shellDictionary);
  await i18n.register('notifications', notificationsDictionary);
  const fixture = TestBed.createComponent(NotificationOpenPage);
  await fixture.whenStable();
  const el: HTMLElement = fixture.nativeElement;
  return {
    server,
    text: () => el.textContent!,
    gone: () => el.querySelector('[data-e2e="notifications.notFound"]') !== null,
    readAgain: async () => {
      reads.update((n) => n + 1);
      await fixture.whenStable();
    },
    back: async () => {
      state.next(ConnectionState.Reconnecting);
      state.next(ConnectionState.Connected);
      await fixture.whenStable();
    },
  };
}

// UJ-11.E14
describe('the page of a notice', () => {
  it('asks again whenever the list is read again, and empties itself when she may no longer see it', async () => {
    const page = await render(() => Promise.resolve(entry));
    expect(page.text()).toContain('Elin');
    expect(page.server.asked).toBe(1);
    await page.readAgain();
    expect([page.server.asked, page.text().includes('Elin')]).toEqual([2, true]);
    page.server.answer = () => refused(GrpcStatus.NOT_FOUND);
    await page.readAgain();
    expect(page.gone()).toBe(true);
    expect(page.text()).not.toContain('Elin');
  });

  it('never says that a notice does not exist because the server was away, and asks again with the connection', async () => {
    const page = await render(() => refused(GrpcStatus.UNAVAILABLE));
    expect(page.gone()).toBe(false);
    page.server.answer = () => Promise.resolve(entry);
    await page.back();
    await vi.waitFor(() => expect(page.text()).toContain('Elin'));
    // The text stays while a second question fails.
    page.server.answer = () => refused(GrpcStatus.UNAVAILABLE);
    await page.readAgain();
    expect([page.gone(), page.text().includes('Elin')]).toEqual([false, true]);
    page.server.answer = () => refused(GrpcStatus.PERMISSION_DENIED);
    await page.back();
    await vi.waitFor(() => expect(page.gone()).toBe(true));
  });

  it('asks again when the connection came back before the lost answer', async () => {
    let fail: (error: Error) => void = () => undefined;
    const page = await render(() => new Promise<never>((_, reject) => (fail = reject)));
    page.server.answer = () => Promise.resolve(entry);
    await page.back();
    fail(new GrpcError(GrpcStatus.UNAVAILABLE, 'x'));
    await vi.waitFor(() => expect(page.text()).toContain('Elin'));
  });
});
