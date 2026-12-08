import { Routes } from '@angular/router';

/** The notification list (slice 1A.9, board Notifications) and the address of one entry. */
export const notificationRoutes: Routes = [
  { path: '', pathMatch: 'full', loadComponent: () => import('./notifications.page').then((m) => m.NotificationsPage) },
  { path: ':id', loadComponent: () => import('./notification-open.page').then((m) => m.NotificationOpenPage) },
];
