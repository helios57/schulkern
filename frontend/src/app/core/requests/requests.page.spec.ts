import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { expect, it } from 'vitest';
import { OverrideRequest, OverrideStatus } from '../../../gen/schulkern/core/v1/override';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { RequestsApi } from './requests.api';
import { requestsDictionary } from './requests.i18n';
import { RequestsPage } from './requests.page';

// The list beside the detail (from 720 px on): the reason typed for one person's request must never stand under the next one's.
it('starts the reason anew when another request is chosen', async () => {
  const request = (id: string) =>
    OverrideRequest.fromPartial({
      id,
      status: OverrideStatus.OVERRIDE_STATUS_PENDING,
      studentName: id,
      decidable: true,
    });
  const decided: { id: string; reason: string }[] = [];
  const api = {
    changes: signal(0),
    list: () => Promise.resolve([request('lara'), request('mael')]),
    decide: (_key: string, id: string, _approve: boolean, reason: string) => {
      decided.push({ id, reason });
      return Promise.resolve(undefined);
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: RequestsApi, useValue: api },
      { provide: SessionStore, useValue: { features: () => [] } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('requests', requestsDictionary);
  const fixture = TestBed.createComponent(RequestsPage);
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  const reason = () => el.querySelector<HTMLTextAreaElement>('[data-e2e="request.reason"]')!;
  const row = async (n: number) => {
    el.querySelectorAll<HTMLElement>('[data-e2e="requests.row"]')[n]!.click();
    await settle();
  };
  await row(0);
  reason().value = 'Lara braucht den Platz.';
  reason().dispatchEvent(new Event('input'));
  await settle();
  await row(1);
  expect(reason().value).toBe('');
  el.querySelector<HTMLElement>('[data-e2e="request.approve"]')!.click();
  await settle();
  expect(decided).toEqual([]);
});
