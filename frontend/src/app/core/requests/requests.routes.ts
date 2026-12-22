import { Routes } from '@angular/router';
import requestsCss from '../../../styles/requests.css' with { loader: 'file' };
import { loadStyles } from '../styles';

/** The school admin's requests under /requests (board Requests, slice 2D.4). */
export const requestsRoutes: Routes = [
  {
    path: '',
    resolve: { styles: () => loadStyles(requestsCss) },
    loadComponent: () => import('./requests.page').then((m) => m.RequestsPage),
  },
];
