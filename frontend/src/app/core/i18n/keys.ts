// The keys that exist. The compiler derives them from the de-CH dictionaries (type-only imports:
// nothing of this file reaches the bundle), so `ng build` fails on a key no dictionary holds.
// One line per dictionary; ci/check-locales.mjs fails when a dictionary of src/i18n/de-CH is missing.
import type account from '../../../i18n/de-CH/account.json';
import type auth from '../../../i18n/de-CH/auth.json';
import type childlists from '../../../i18n/de-CH/childlists.json';
import type comm from '../../../i18n/de-CH/comm.json';
import type dates from '../../../i18n/de-CH/dates.json';
import type documents from '../../../i18n/de-CH/documents.json';
import type devices from '../../../i18n/de-CH/devices.json';
import type absences from '../../../i18n/de-CH/absences.json';
import type bus from '../../../i18n/de-CH/bus.json';
import type care from '../../../i18n/de-CH/care.json';
import type epochs from '../../../i18n/de-CH/epochs.json';
import type family from '../../../i18n/de-CH/family.json';
import type form from '../../../i18n/de-CH/form.json';
import type feedback from '../../../i18n/de-CH/feedback.json';
import type health from '../../../i18n/de-CH/health.json';
import type lists from '../../../i18n/de-CH/lists.json';
import type logins from '../../../i18n/de-CH/logins.json';
import type meals from '../../../i18n/de-CH/meals.json';
import type learning from '../../../i18n/de-CH/learning.json';
import type modules from '../../../i18n/de-CH/modules.json';
import type calendar from '../../../i18n/de-CH/calendar.json';
import type notifications from '../../../i18n/de-CH/notifications.json';
import type plan from '../../../i18n/de-CH/plan.json';
import type permissions from '../../../i18n/de-CH/permissions.json';
import type people from '../../../i18n/de-CH/people.json';
import type reflection from '../../../i18n/de-CH/reflection.json';
import type reports from '../../../i18n/de-CH/reports.json';
import type rounds from '../../../i18n/de-CH/rounds.json';
import type requests from '../../../i18n/de-CH/requests.json';
import type schoolyear from '../../../i18n/de-CH/schoolyear.json';
import type schedules from '../../../i18n/de-CH/schedules.json';
import type visits from '../../../i18n/de-CH/visits.json';
import type weekplans from '../../../i18n/de-CH/weekplans.json';
import type missing from '../../../i18n/de-CH/missing.json';
import type roll from '../../../i18n/de-CH/roll.json';
import type alarm from '../../../i18n/de-CH/alarm.json';
import type attendance from '../../../i18n/de-CH/attendance.json';
import type safety from '../../../i18n/de-CH/safety.json';
import type search from '../../../i18n/de-CH/search.json';
import type settings from '../../../i18n/de-CH/settings.json';
import type shell from '../../../i18n/de-CH/shell.json';
import type staff from '../../../i18n/de-CH/staff.json';
import type stepUp from '../../../i18n/de-CH/stepUp.json';
import type survey from '../../../i18n/de-CH/survey.json';

interface Dictionaries {
  account: typeof account;
  auth: typeof auth;
  childlists: typeof childlists;
  comm: typeof comm;
  dates: typeof dates;
  devices: typeof devices;
  documents: typeof documents;
  absences: typeof absences;
  bus: typeof bus;
  care: typeof care;
  epochs: typeof epochs;
  family: typeof family;
  form: typeof form;
  feedback: typeof feedback;
  health: typeof health;
  lists: typeof lists;
  logins: typeof logins;
  meals: typeof meals;
  learning: typeof learning;
  modules: typeof modules;
  calendar: typeof calendar;
  notifications: typeof notifications;
  people: typeof people;
  permissions: typeof permissions;
  plan: typeof plan;
  reflection: typeof reflection;
  reports: typeof reports;
  requests: typeof requests;
  rounds: typeof rounds;
  schedules: typeof schedules;
  visits: typeof visits;
  weekplans: typeof weekplans;
  alarm: typeof alarm;
  missing: typeof missing;
  roll: typeof roll;
  attendance: typeof attendance;
  safety: typeof safety;
  schoolyear: typeof schoolyear;
  search: typeof search;
  settings: typeof settings;
  shell: typeof shell;
  staff: typeof staff;
  stepUp: typeof stepUp;
  survey: typeof survey;
}

/** "<feature>.<key>" for every key of every de-CH dictionary, e.g. "shell.nav.start". */
export type I18nKey = {
  [Feature in keyof Dictionaries]: `${Feature}.${keyof Dictionaries[Feature] & string}`;
}[keyof Dictionaries];
