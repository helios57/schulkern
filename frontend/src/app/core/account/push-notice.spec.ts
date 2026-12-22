import { TestBed } from '@angular/core/testing';
import { NavigationEnd, Router } from '@angular/router';
import { Subject } from 'rxjs';
import { PushNotice } from './push-notice';

// A push that is tapped while the portal is open (slice 8A.5): the page never moves under a half-written form.
describe('PushNotice', () => {
  const push = { type: 'push', title: 'Neue Nachricht', url: '/notifications/1' };
  const tap = (data: unknown) => navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data }));

  const navigateByUrl = vi.fn(() => Promise.resolve(true));
  const events = new Subject<unknown>();
  let notice: PushNotice;

  beforeEach(() => {
    navigateByUrl.mockClear();
    TestBed.configureTestingModule({ providers: [{ provide: Router, useValue: { navigateByUrl, events } }] });
    notice = TestBed.inject(PushNotice);
  });

  it('opens the notice after the sign-in, once', () => {
    const page = 'notifications/01a29e53-d6f6-7d80-b6c7-47448ca07b82';
    notice.keep(page);
    notice.keep('account');
    notice.begin();
    expect(navigateByUrl).not.toHaveBeenCalled();
    events.next(new NavigationEnd(1, '/', '/'));
    events.next(new NavigationEnd(2, '/account', '/account'));
    expect(navigateByUrl.mock.calls).toEqual([[`/${page}`]]);
    notice.end();
    notice.begin();
    events.next(new NavigationEnd(3, '/', '/'));
    expect(navigateByUrl).toHaveBeenCalledTimes(1);
  });

  it('shows the notice in the shell, and goes to it at once where nobody is signed in', () => {
    notice.begin();
    tap({ type: 'other' });
    expect(notice.tapped()).toBeUndefined();
    tap(push);
    expect(notice.tapped()).toEqual(push);
    expect(navigateByUrl).not.toHaveBeenCalled();
    notice.close();
    expect(notice.tapped()).toBeUndefined();
    notice.end();
    tap(push);
    expect(notice.tapped()).toBeUndefined();
    expect(navigateByUrl).toHaveBeenCalledWith('/notifications/1');
  });
});
