import { Routes } from '@angular/router';
import { StartPage } from './core/shell/start.page';

// Each later area is a lazy route tree (FRONTEND-AND-UX §1); the start page is the empty shell of slice K1.
export const routes: Routes = [
  { path: '', component: StartPage, pathMatch: 'full' },
  { path: '**', redirectTo: '' },
];
