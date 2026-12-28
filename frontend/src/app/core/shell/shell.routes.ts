import { inject } from '@angular/core';
import { Router, Routes } from '@angular/router';
import accountCss from '../../../styles/account.css' with { loader: 'file' };
import familyCss from '../../../styles/family.css' with { loader: 'file' };
import menuCss from '../../../styles/menu.css' with { loader: 'file' };
import { accountDictionary } from '../account/account.i18n';
import {
  careStart,
  auditOnly,
  familyChangesOnly,
  familyOnly,
  listReaders,
  officeOnly,
  officeOrTeacher,
  officeStart,
  pickupOnly,
  staffWeekOnly,
  teacherOnly,
} from '../people/office';
import { familyDictionary } from '../family/family.i18n';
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
      styles: () => loadStyles(menuCss),
      me: async () => {
        const session = inject(SessionStore);
        const stream = inject(EventStream);
        const router = inject(Router);
        const i18n = inject(I18n);
        const demo = inject(School).testing()?.demo;
        // The texts of the requests (slice 2D.4): the dashboard, the coach's and the teacher's pages show them.
        const [known] = await Promise.all([session.ready(), i18n.register('requests', requestsDictionary)]);
        if (!known) return router.createUrlTree([demo ? '/demo' : '/login']);
        stream.start();
        return true;
      },
    },
    children: [
      // The office starts on its Übersicht, the first entry of its menu (board Dashboard, UJ-13.S1);
      // everyone else on the start page (board Home).
      { path: '', pathMatch: 'full', canMatch: [officeStart], redirectTo: 'overview' },
      ...startRoutes(),
      // The care staff start on the list of who may collect whom (slice 9B.2, board Guardians).
      { path: '', pathMatch: 'full', canMatch: [careStart], redirectTo: 'pickup' },
      {
        path: '',
        pathMatch: 'full',
        resolve: {
          family: () => inject(I18n).register('family', familyDictionary),
          styles: () => loadStyles(familyCss),
        },
        loadComponent: () => import('./start.page').then((m) => m.StartPage),
      },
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
      // The announced visits (slice 7B.8, board Visits): every teacher, the care staff and the office.
      {
        path: 'visits',
        canMatch: [listReaders],
        loadChildren: () => import('../visits/visits.routes').then((m) => withEnd(m.visitsRoutes)),
      },
      // The chores (issue 520, board ChoreList): a family's own, and the lists of the team.
      {
        path: 'chores/mine',
        canMatch: [familyOnly],
        loadChildren: () => import('../chores/chores.routes').then((m) => withEnd(m.myChoresRoutes)),
      },
      {
        path: 'chores',
        canMatch: [listReaders],
        loadChildren: () => import('../chores/chores.routes').then((m) => withEnd(m.choresRoutes)),
      },
      // Who may collect which child (slice 9B.2): the care staff and the office.
      {
        path: 'pickup',
        canMatch: [pickupOnly],
        loadChildren: () => import('../family/family.routes').then((m) => m.pickupRoutes),
      },
      // The contracts to check after a change in a family (slice 9B.2): finance and the school admin.
      {
        path: 'family-changes',
        canMatch: [familyChangesOnly],
        loadChildren: () => import('../family/family.routes').then((m) => m.familyChangeRoutes),
      },
      // The next school year in preparation (slice 11A.2a): only for the office's view.
      {
        path: 'school-year',
        canMatch: [officeOnly],
        loadChildren: () => import('../school-year/school-year.routes').then((m) => withEnd(m.schoolYearRoutes)),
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
      // The form of the families (slice 9B.18): a guardian's children, and the changes that the office checks.
      {
        path: 'family-form',
        loadChildren: () => import('../family-form/form.routes').then((m) => withEnd(m.formRoutes)),
      },
      // What a family allows (slice 9B.20, board Permissions): a guardian, a student, and the office from paper.
      {
        path: 'permissions',
        loadChildren: () => import('../permissions/permissions.routes').then((m) => withEnd(m.permissionsRoutes)),
      },
      // The documents of the school (slice 9B.47): a guardian's children, one child for the staff, and what is missing.
      {
        path: 'papers',
        loadChildren: () => import('../documents/documents.routes').then((m) => withEnd(m.documentsRoutes)),
      },
      // The letters of the school (slice 9B.49): the trial children and the letters of one child for the office, and those of a guardian.
      {
        path: 'letters',
        loadChildren: () => import('../letters/letters.routes').then((m) => withEnd(m.lettersRoutes)),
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
      // The own week in the staff plan (slice 7B.2, board StaffPlan): everybody who works at the school.
      {
        path: 'my-staff-week',
        canMatch: [staffWeekOnly],
        loadChildren: () => import('../staff/staff.routes').then((m) => withEnd(m.myStaffRoutes)),
      },
      // The own account (slice 1C.2: /account/appearance).
      { path: 'account', loadChildren: () => import('../account/account.routes').then((m) => m.accountRoutes) },
      ...featureRoutes(),
    ],
  },
];
