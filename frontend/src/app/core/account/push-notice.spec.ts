import { TestBed } from '@angular/core/testing';
import { NavigationEnd, Router } from '@angular/router';
import { NavigationNote } from '../navigation-note';
import { Subject } from 'rxjs';
import { PushNotice } from './push-notice';

// A push that is tapped while the portal is open (slice 8A.5): the page never moves under a half-written form.
describe('PushNotice', () => {
  const push = { type: 'push', title: 'Neue Nachricht', url: '/notifications/1' };
  const tap = (data: unknown) => navigator.serviceWorker.dispatchEvent(new MessageEvent('message', { data }));

  const goTo = vi.fn(() => Promise.resolve(true));
  const events = new Subject<unknown>();
  let notice: PushNotice;

  beforeEach(() => {
    goTo.mockClear();
    TestBed.configureTestingModule({
      providers: [
        { provide: Router, useValue: { events } },
        { provide: NavigationNote, useValue: { goTo } },
      ],
    });
    notice = TestBed.inject(PushNotice);
  });

  it('opens the notice after the sign-in, once', () => {
    const page = 'notifications/01a29e53-d6f6-7d80-b6c7-47448ca07b82';
    notice.keep(page);
    notice.keep('account');
    notice.begin();
    expect(goTo).not.toHaveBeenCalled();
    events.next(new NavigationEnd(1, '/', '/'));
    events.next(new NavigationEnd(2, '/account', '/account'));
    expect(goTo.mock.calls).toEqual([[`/${page}`]]);
    notice.end();
    notice.begin();
    events.next(new NavigationEnd(3, '/', '/'));
    expect(goTo).toHaveBeenCalledTimes(1);
  });

  it('shows the notice in the shell, and goes to it at once where nobody is signed in', () => {
    notice.begin();
    tap({ type: 'other' });
    expect(notice.tapped()).toBeUndefined();
    tap(push);
    expect(notice.tapped()).toEqual(push);
    expect(goTo).not.toHaveBeenCalled();
    notice.close();
    expect(notice.tapped()).toBeUndefined();
    notice.end();
    tap(push);
    expect(notice.tapped()).toBeUndefined();
    expect(goTo).toHaveBeenCalledWith('/notifications/1');
  });
});
