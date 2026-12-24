import { inject } from '@angular/core';
import { Router, Routes } from '@angular/router';
import accountCss from '../../../styles/account.css' with { loader: 'file' };
import { accountDictionary } from '../account/account.i18n';
import { auditOnly, listReaders, officeOnly, officeOrTeacher, officeStart, teacherOnly } from '../people/office';
import { adminOnly } from '../settings/admin';
import { NotificationStore } from '../notifications/notifications.store';
import { EventStream } from '../rpc/events';
import { I18n } from '../i18n/i18n';
import { RequestsApi } from '../requests/requests.api';
import { requestsDictionary } from '../requests/requests.i18n';
import { CalendarApi } from '../account/calendar.api';
import { provideRpc } from '../rpc/rpc';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { loadStyles } from '../styles';
import { featureRoutes, startRoutes, withEnd } from './features';
import { OfflineReady } from './offline-ready';
import { Shell } from './shell';
import { StartPage } from './start.page';

/**
 * The signed-in area (slice K3), loaded only after the session check (app.routes.ts). It brings
 * the RPC client: one socket per browser, a ticket per connection. The shell renders once WhoAmI
 * has answered over the socket; without an answer the login page opens. Then the live stream of
 * the person's events opens (slice K4); the features' stores take their events from it. The enabled
 * features' routes load lazily under /<name> (features.ts, slice K7).
 */
export const shellRoutes: Routes = [
  {
    path: '',
    component: Shell,
    providers: [provideRpc(), SessionStore, EventStream, NotificationStore, RequestsApi, CalendarApi, OfflineReady],
    resolve: {
      me: async () => {
        const session = inject(SessionStore);
        const stream = inject(EventStream);
        const router = inject(Router);
        const i18n = inject(I18n);
        const demo = inject(School).testing()?.demo;
        if (!(await session.start())) return router.createUrlTree([demo ? '/demo' : '/login']);
        stream.start();
        // The texts of the requests (slice 2D.4): the dashboard, the coach's and the teacher's pages show them.
        await i18n.register('requests', requestsDictionary);
        return true;
      },
    },
    children: [
      // The office starts on its Übersicht, the first entry of its menu (board Dashboard, UJ-13.S1);
      // everyone else on the start page (board Home).
      { path: '', pathMatch: 'full', canMatch: [officeStart], redirectTo: 'overview' },
      ...startRoutes(),
      { path: '', component: StartPage, pathMatch: 'full' },
      // The office's core area (slice 1A.1): only for the secretary's and the school admin's view.
      {
        path: 'overview',
        canMatch: [officeOnly],
        loadChildren: () => import('../people/people.routes').then((m) => m.overviewRoutes),
      },
      {
        path: 'people',
        canMatch: [officeOnly],
        loadChildren: () => import('../people/people.routes').then((m) => m.peopleRoutes),
      },
      // The lists of the children (slices 9B.5 to 9B.7): every teacher's and the office's; the coach list also the care staff's.
      {
        path: 'lists',
        canMatch: [listReaders],
        loadChildren: () => import('../lists/lists.routes').then((m) => withEnd(m.listsRoutes)),
      },
      // A student's page for a teacher, read-only (slice 2D.16, board PersonDetail): only for the teacher's view.
      {
        path: 'student',
        canMatch: [teacherOnly],
        loadChildren: () => import('../people/people.routes').then((m) => withEnd(m.studentReadRoutes)),
      },
      // The school settings (slice 1B.1): only for the school admin's view.
      {
        path: 'settings',
        canMatch: [adminOnly],
        loadChildren: () => import('../settings/settings.routes').then((m) => m.settingsRoutes),
      },
      // The audit trail (slice 1B.3): only for the school admin's and the DPO's view.
      {
        path: 'audit',
        canMatch: [auditOnly],
        loadChildren: () => import('../people/people.routes').then((m) => m.auditRoutes),
      },
      // The requests to the owners of soft rules (slice 2D.4, board Requests): the school admin decides all, a teacher and the
      // secretary those to their own rules (an event they wrote, slice 8A.1; days that are over in an absence, slice 6C.1).
      {
        path: 'requests',
        canMatch: [officeOrTeacher],
        loadChildren: () => import('../requests/requests.routes').then((m) => m.requestsRoutes),
      },
      // The dates of the school year (issue 447, boards Dates, DateKinds, DateLetters): everyone signed in, each those that concern her.
      { path: 'dates', loadChildren: () => import('../dates/dates.routes').then((m) => withEnd(m.datesRoutes)) },
      // The notification list of everyone signed in (slice 1A.9, board Notifications).
      {
        path: 'notifications',
        loadChildren: () => import('../notifications/notifications.routes').then((m) => m.notificationRoutes),
      },
      // The documentation of the JSON API (slice 1D.21, board ApiDocs): everyone signed in; the server serves its data
      // to a session or a key only.
      {
        path: 'api/docs',
        resolve: {
          texts: () => inject(I18n).register('account', accountDictionary),
          styles: () => loadStyles(accountCss),
        },
        loadComponent: () => import('../account/api-docs.page').then((m) => m.ApiDocsPage),
      },
      // The own account (slice 1C.2: /account/appearance).
      { path: 'account', loadChildren: () => import('../account/account.routes').then((m) => m.accountRoutes) },
      ...featureRoutes(),
    ],
  },
];
