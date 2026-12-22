import { inject } from '@angular/core';
import { Router, Routes } from '@angular/router';
import accountCss from '../../../styles/account.css' with { loader: 'file' };
import settingsCss from '../../../styles/settings.css' with { loader: 'file' };
import { accountDictionary } from '../account/account.i18n';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { provideRpc } from '../rpc/rpc';
import { SessionStore } from '../rpc/session.store';
import { loadStyles } from '../styles';
import { OFFLINE_READY, OfflineReady } from '../shell/offline-ready';
import { shellDictionary } from '../shell/shell.i18n';
import { DeviceFrame } from './device.frame';
import { devicesDictionary } from './devices.i18n';

const texts = () => inject(I18n).register('devices', devicesDictionary);

/** /device: the device shows its code (slice 3A.5). */
export const devicePairingRoutes: Routes = [
  {
    path: '',
    resolve: { texts, styles: () => loadStyles(settingsCss) },
    loadComponent: () => import('./device.page').then((m) => m.DevicePage),
  },
];

/**
 * The view of a paired device (slice 3A.5): the server allows it the calls of this view and nothing else. "kitchen" is the first view;
 * a feature that brings another one adds its route here.
 */
export const deviceRoutes: Routes = [
  {
    path: '',
    component: DeviceFrame,
    providers: [provideRpc(true), SessionStore, EventStream, OfflineReady],
    resolve: {
      texts,
      // The pages outside the shell load the sheets of their classes themselves; Darstellung is a page of the account.
      styles: () => loadStyles(accountCss, settingsCss),
      shell: () => inject(I18n).register('shell', shellDictionary),
      me: async () => {
        const session = inject(SessionStore);
        const stream = inject(EventStream);
        const router = inject(Router);
        const known = await session.start();
        if (!known && session.refused()) return router.parseUrl('/device?ended=1');
        // Without an answer the tablet stays paired; the frame says so and tries again.
        if (known) stream.start();
        return true;
      },
    },
    children: [
      {
        path: 'appearance',
        data: OFFLINE_READY,
        resolve: { account: () => inject(I18n).register('account', accountDictionary) },
        loadComponent: () => import('../account/appearance.page').then((m) => m.AppearancePage),
      },
      {
        path: '',
        data: OFFLINE_READY,
        loadChildren: () => import('../../features/meals/meals.routes').then((m) => m.tabletRoutes),
      },
      { path: '**', redirectTo: '' },
    ],
  },
];
