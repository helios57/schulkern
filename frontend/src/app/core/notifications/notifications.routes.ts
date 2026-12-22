import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import notificationsCss from '../../../styles/notifications.css' with { loader: 'file' };
import { I18n } from '../i18n/i18n';
import { loadStyles } from '../styles';
import { notificationsDictionary } from './notifications.i18n';

const texts = {
  texts: () => inject(I18n).register('notifications', notificationsDictionary),
  styles: () => loadStyles(notificationsCss),
};

/** The notification list (slice 1A.9, board Notifications) and the address of one entry. */
export const notificationRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    resolve: texts,
    loadComponent: () => import('./notifications.page').then((m) => m.NotificationsPage),
  },
  {
    path: ':id',
    resolve: texts,
    loadComponent: () => import('./notification-open.page').then((m) => m.NotificationOpenPage),
  },
];
