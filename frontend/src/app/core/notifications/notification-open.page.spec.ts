import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { Notification } from '../../../gen/schulkern/account/v1/account';
import { shellDictionary } from '../shell/shell.i18n';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { SessionStore } from '../rpc/session.store';
import { NotificationOpenPage } from './notification-open.page';
import { notificationsDictionary } from './notifications.i18n';
import { NotificationStore } from './notifications.store';

// UJ-11.E14: the page of a notice that is older than the list the page has loaded.
describe('the page of a notice', () => {
  it('asks again whenever the list is read again, and empties itself when she may no longer see it', async () => {
    const reads = signal(1);
    let may = true;
    let asked = 0;
    const entry = Notification.fromPartial({
      id: 'old',
      what: 'Coach von Elin: A → B',
      button: 'Zum Start',
      link: '/',
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'old' })) } },
        { provide: NavigationNote, useValue: {} },
        { provide: SessionStore, useValue: { me: () => undefined, roles: () => [] } },
        {
          provide: NotificationStore,
          useValue: {
            reads,
            items: signal([Notification.fromPartial({ id: 'another' })]),
            open: () => {
              asked++;
              return may ? Promise.resolve(entry) : Promise.reject(new Error('NOT_FOUND'));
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
    expect(el.textContent).toContain('Elin');
    expect(asked).toBe(1);
    reads.update((n) => n + 1);
    await fixture.whenStable();
    expect([asked, el.textContent!.includes('Elin')]).toEqual([2, true]);
    may = false;
    reads.update((n) => n + 1);
    await fixture.whenStable();
    expect(el.querySelector('[data-e2e="notifications.notFound"]')).not.toBeNull();
    expect(el.textContent).not.toContain('Elin');
  });
});
