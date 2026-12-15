import { Routes } from '@angular/router';

/** The school admin's requests under /requests (board Requests, slice 2D.4). */
export const requestsRoutes: Routes = [
  { path: '', loadComponent: () => import('./requests.page').then((m) => m.RequestsPage) },
];
