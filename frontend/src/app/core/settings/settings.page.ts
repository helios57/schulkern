import { NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  Signal,
  Type,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import schedulesCss from '../../../styles/schedules.css' with { loader: 'file' };
import commCss from '../../../styles/comm.css' with { loader: 'file' };
import mealsCss from '../../../styles/meals.css' with { loader: 'file' };
import { loadStyles } from '../styles';
import type { SchoolClass } from '../../../gen/schulkern/core/v1/people';
import type { SaveSchoolSettingsRequest, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon, IconName } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import { zurichTime } from '../format/zurich-time';
import { I18n, I18nKey } from '../i18n/i18n';
import { WayBack } from '../way-back';
import { formatPhone, normalizePhone } from '../people/contact';
import { checked, gradePick, value } from '../people/labels';
import { CalendarDraft, CalendarErrors, checkCalendar, draftOf, holidayDates, yearDates, yearLabel } from './calendar';
import {
  MAX_LIST_NAME,
  NameDraft,
  SubjectDraft,
  listKey,
  nameErrors,
  proposePrefix,
  rowNamed,
  subjectErrors,
} from './lists';
import { SaveNote } from './save-note';
import { SettingsApi } from './settings.api';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import { lazyCard } from '../lazy-card';
import { LastChoice } from '../rpc/last-choice';
import { SessionStore } from '../rpc/session.store';
import { DAY_SHORT, gridSummary } from './time-windows';
import { PALETTE, PALETTE_NAMES } from './palette';
import { ApiAccessCard } from './api-access-card';
import { ClassesCard } from './classes-card';
import { GuardianDefaultsCard } from './guardian-defaults-card';
import { LanguagesCard } from './languages-card';
import { RolesCard } from './roles-card';
import { LevelsCard } from './levels-card';
import { SchoolStartCard } from './school-start-card';
import { SigninEffect } from './signin-effect';

type Section = 'school' | 'calendar' | 'signIn' | 'rooms' | 'subjects' | 'sites';

/** The grades the login can start from (HarmoS): 5. to 9. Klasse; 9 is OS 7, the default. */
export const LOGIN_GRADES: readonly number[] = [7, 8, 9, 10, 11];

/** The default login grade (OS 7). */
const OS_START = 9;

/** The longest name and short name the server takes (REQ-CUST-GOV-024). */
export const MAX_NAME = 100;
export const MAX_SHORT_NAME = 40;

/** A form field a refusal of the server points at. */
type FormField = 'name' | 'shortName' | 'phone' | 'privacyUrl' | 'from' | 'to' | 'grade';

interface SchoolDraft {
  name: string;
  shortName: string;
  phone: string;
  privacyUrl: string;
}

interface SchoolErrors {
  name?: I18nKey;
  shortName?: I18nKey;
  phone?: I18nKey;
  privacyUrl?: I18nKey;
}

interface SignInDraft {
  microsoft: boolean;
  google: boolean;
  grade: number;
}

/** A refusal of the server as the form shows it: at its field, at a list's row, or below the form. */
interface ServerError {
  key: I18nKey;
  params?: Readonly<Record<string, string>>;
  field?: FormField;
  /** The row of a list the refusal names. */
  row?: number;
  /** At a subject's prefix rather than its name. */
  prefix?: boolean;
}

/** The pages of the daily features that the settings link to, by feature; '' for core. */
const DAILY_LINKS: readonly {
  feature: string;
  id: string;
  path: string;
  icon: IconName;
  title: I18nKey;
  hint: I18nKey;
}[] = [
  {
    feature: 'bus',
    id: 'settings.bus',
    path: '/settings/bus',
    icon: 'clock',
    title: 'settings.bus.title',
    hint: 'settings.bus.hint',
  },
  {
    feature: 'care',
    id: 'settings.care',
    path: '/settings/care',
    icon: 'home',
    title: 'settings.care.title',
    hint: 'settings.care.hint',
  },
  {
    feature: 'safety',
    id: 'settings.broadcasts',
    path: '/settings/broadcasts',
    icon: 'message',
    title: 'settings.broadcasts.title',
    hint: 'settings.broadcasts.hint',
  },
  {
    feature: 'safety',
    id: 'settings.checkIn',
    path: '/settings/check-in',
    icon: 'check',
    title: 'settings.roll.title',
    hint: 'settings.roll.hint',
  },
  {
    feature: 'safety',
    id: 'settings.missing',
    path: '/settings/missing',
    icon: 'alert',
    title: 'settings.missing.title',
    hint: 'settings.missing.hint',
  },
  {
    feature: '',
    id: 'settings.visits',
    path: '/settings/visits',
    icon: 'people',
    title: 'settings.visits.title',
    hint: 'settings.visits.hint',
  },
  {
    feature: '',
    id: 'settings.chores',
    path: '/settings/chores',
    icon: 'check',
    title: 'settings.chores.title',
    hint: 'settings.chores.hint',
  },
];

/**
 * The school settings (board SettingsSchool, slice 1B.1; UJ-17.S19, S20, S22): the school's name,
 * short name and privacy notice; the school year with its holidays; the sign-in methods and the grade
 * from which students get their own login. Each card is read first and edited after *Bearbeiten*; one
 * card is edited at a time, *Abbrechen* drops the edit, *Speichern* saves that section and says when.
 * Slice 1B.2 adds the rooms, the subjects with their code prefix, the sites with the classes and rooms
 * on each (UJ-17.S50, S51, S62) and the link to the time windows. Slice 2A.1 adds the workload bands while the epochs feature is on (UJ-17.E26). The languages are a card of their own
 * (languages-card.ts, slice 5A.3).
 */
@Component({
  selector: 'sk-settings-page',
  imports: [
    DateDots,
    NgComponentOutlet,
    RouterLink,
    ApiAccessCard,
    Button,
    Chip,
    ClassesCard,
    Field,
    Icon,
    Input,
    GuardianDefaultsCard,
    LanguagesCard,
    RolesCard,
    LevelsCard,
    SchoolStartCard,
    SavedChoice,
    SaveNote,
    SigninEffect,
  ],
  templateUrl: './settings.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SettingsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(SettingsApi);
  private readonly session = inject(SessionStore);
  private readonly events = inject(EventStream);

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly grades = LOGIN_GRADES;
  protected readonly maxName = MAX_NAME;
  protected readonly maxShortName = MAX_SHORT_NAME;
  protected readonly holidayDates = holidayDates;
  protected readonly maxListName = MAX_LIST_NAME;
  protected readonly palette = PALETTE;
  protected readonly paletteName = (n: number) => this.i18n.t(PALETTE_NAMES[n]!);
  /** A colour could not be saved (slice 2A.11). */
  protected readonly colourFailed = signal(false);

  protected readonly settings = this.api.settings;
  protected readonly failed = signal(false);
  protected readonly year = computed(() => yearLabel(this.settings()?.calendar));
  protected readonly yearDates = computed(() => yearDates(this.settings()?.calendar));
  /** Which school year the calendar card shows: the current one, or the one after it (slice 1D.19). */
  private readonly chosenYear = signal<'current' | 'next'>('current');
  /** Between two years, while the next one is in preparation, there is no current one: the card shows the next. */
  protected readonly yearView = computed(() => {
    const s = this.settings();
    return !s?.calendar?.yearId && s?.nextCalendar?.yearId ? 'next' : this.chosenYear();
  });
  /** The calendar the card shows; the current one while no next year exists. */
  protected readonly shownCalendar = computed(() => {
    const s = this.settings();
    return this.yearView() === 'next' && s?.nextCalendar?.yearId ? s.nextCalendar : s?.calendar;
  });
  protected readonly shownYear = computed(() => yearLabel(this.shownCalendar()));
  protected readonly shownDates = computed(() => yearDates(this.shownCalendar()));
  /** The form was opened by *Nächstes Schuljahr anlegen*, not for a school without any year. */
  protected readonly creatingNext = signal(false);
  /** The choice between the two years is offered once a next year exists. */
  protected readonly hasNext = computed(() => !!this.settings()?.nextCalendar?.yearId);
  /** The name of the next school year while the school prepares it, "" for none (slice 11A.2a). */
  protected readonly preparing = computed(() => {
    const next = this.settings()?.nextCalendar;
    return next?.yearId && !next.released ? yearLabel(next) : '';
  });
  protected readonly canCreateNext = computed(() => !!this.settings()?.canCreateNextYear);
  /** The switchable sign-in methods and whether each is on (the sign-in link is always on). */
  protected readonly methods = computed(() => {
    const signIn = this.settings()?.signIn;
    const methods: readonly { key: I18nKey; on: boolean }[] = [
      { key: 'settings.signin.microsoft', on: !!signIn?.microsoft },
      { key: 'settings.signin.google', on: !!signIn?.google },
    ];
    return methods;
  });

  /** The card being edited; null while every card is read. */
  protected readonly editing = signal<Section | null>(null);
  /** The row in use whose bin was clicked: it stays, and the row says why (slice 2A.8). */
  protected readonly blocked = signal<{ list: 'rooms' | 'subjects'; key: number } | null>(null);
  /** The card saved last and when ("08:00"). */
  protected readonly saved = signal<{ section: Section; time: string } | null>(null);
  protected readonly saving = signal(false);
  protected readonly tried = signal(false);
  protected readonly serverError = signal<ServerError | null>(null);
  /** The card whose save was refused because the settings changed meanwhile: it shows the new state. */
  protected readonly stale = signal<Section | null>(null);
  protected readonly reloadFailed = signal(false);
  /** *Speichern* was clicked and an entry of the open card is wrong: said at the button, the entry may be far above. */
  private readonly entryWrong = computed(() => {
    const server = this.serverError();
    if (server && (server.field !== undefined || server.row !== undefined)) return true;
    if (!this.tried()) return false;
    switch (this.editing()) {
      case 'school':
        return Object.keys(this.schoolErrors()).length > 0;
      case 'calendar':
        return !this.calendarCheck().calendar;
      case 'rooms':
        return Object.keys(this.roomErrors()).length > 0;
      case 'subjects': {
        const check = this.subjectCheck();
        return Object.keys(check.name).length > 0 || Object.keys(check.prefix).length > 0;
      }
      case 'sites':
        return Object.keys(this.siteErrors()).length > 0;
      default:
        return false;
    }
  });
  /** One key per opened form: a repeated click or a retry after a lost answer saves once. */
  private key = '';
  /** The settings the form opened with: a save over a newer version of what it edits is refused (ABORTED). */
  private opened: SchoolSettings | null = null;
  /** The site of each class (by ID) when the form of the sites opened. */
  private openedClassSites: Readonly<Record<string, string>> = {};

  protected readonly school = signal<SchoolDraft>({ name: '', shortName: '', phone: '', privacyUrl: '' });
  protected readonly calendar = signal<CalendarDraft>({ yearId: '', from: '', to: '', holidays: [] });
  protected readonly signIn = signal<SignInDraft>({ microsoft: false, google: false, grade: OS_START });
  private nextHoliday = 1;

  protected readonly schoolErrors = computed(() => {
    const d = this.school();
    const e: SchoolErrors = {};
    if (!d.name.trim()) e.name = 'settings.error.name';
    else if (d.name.trim().length > MAX_NAME) e.name = 'settings.error.nameLong';
    if (!d.shortName.trim()) e.shortName = 'settings.error.short';
    else if (d.shortName.trim().length > MAX_SHORT_NAME) e.shortName = 'settings.error.shortLong';
    if (d.phone.trim() && !normalizePhone(d.phone)) e.phone = 'settings.error.phone';
    const url = d.privacyUrl.trim();
    if (url && (!url.startsWith('https://') || url.length <= 'https://'.length || /\s/.test(url)))
      e.privacyUrl = 'settings.error.privacy';
    return e;
  });
  protected readonly rooms = signal<readonly NameDraft[]>([]);
  protected readonly subjects = signal<readonly SubjectDraft[]>([]);
  protected readonly sites = signal<readonly NameDraft[]>([]);
  /** The site chosen for each class and room (by ID) in the sites form. */
  protected readonly classSites = signal<Readonly<Record<string, string>>>({});
  protected readonly roomSites = signal<Readonly<Record<string, string>>>({});
  /** The travel minutes typed for each pair of saved sites (key "smaller ID|larger ID"; slice 2E.9, REQ-CUST-ACAD-050). */
  protected readonly travel = signal<Readonly<Record<string, string>>>({});
  /** The pairs of saved sites, in the order of the sites. */
  protected readonly travelPairs = computed(() => {
    const sites = this.settings()?.sites ?? [];
    return sites.flatMap((a, i) => sites.slice(i + 1).map((b) => ({ a, b, key: travelKey(a.id, b.id) })));
  });
  /** The saved travel time of a pair, 0 for none. */
  protected readonly travelSaved = computed(() => {
    const m = new Map((this.settings()?.siteTravel ?? []).map((t) => [travelKey(t.siteA, t.siteB), t.minutes]));
    return (key: string) => m.get(key) ?? 0;
  });
  /** The classes of the current school year with their sites. */
  protected readonly classes = signal<readonly SchoolClass[]>([]);
  /** Sites are shown from two on (REQ-CUST-GOV-024). */
  protected readonly multiSite = computed(() => (this.settings()?.sites.length ?? 0) >= 2);
  protected readonly siteName = computed(() => {
    const names = new Map((this.settings()?.sites ?? []).map((x) => [x.id, x.name]));
    return (id: string) => names.get(id) ?? '';
  });
  protected readonly roomErrors = computed(() => nameErrors(this.rooms(), this.tried(), 'settings.rooms.duplicate'));
  protected readonly siteErrors = computed(() => nameErrors(this.sites(), this.tried(), 'settings.sites.duplicate'));
  protected readonly subjectCheck = computed(() => subjectErrors(this.subjects(), this.tried()));
  /** The weekly grid in one line for the link to the time windows. */
  protected readonly gridLine = computed(() => {
    const windows = this.settings()?.timeWindows ?? [];
    if (!windows.length) return this.i18n.t('settings.tw.none');
    return gridSummary(
      windows,
      (d) => this.i18n.t(DAY_SHORT[d]!),
      (n, blocks) =>
        blocks.length ? this.i18n.t('settings.tw.line.blocks', { n, blocks: blocks.join(', ') }) : String(n),
    );
  });

  /** *Mittagstisch*, the lunch settings of the feature meals: loaded only when it is on (slice 3A.2; UJ-03.S12; ADR-24). */
  protected readonly mealsPanel = this.cardOf('meals', async () => {
    const [m] = await Promise.all([import('../../features/meals/settings-card'), loadStyles(mealsCss)]);
    return m.MealSettingsCard;
  });

  /** *Wochenstunden* per level, a part of the feature epochs: loaded only when it is on (slice 2D.25; UJ-17.S83; ADR-24). */
  protected readonly bandsPanel = this.cardOf(
    'epochs',
    async () => (await import('../../features/epochs/office/level-bands-panel')).LevelBandsPanel,
  );
  /** *Reflexion*, a part of the feature epochs too (slice 2F.11; UJ-17.S94). */
  protected readonly reflectionPanel = this.cardOf(
    'epochs',
    async () => (await import('../../features/epochs/office/reflection-panel')).ReflectionPanel,
  );
  /** *Erinnerungen an offene Abschlüsse*, the same (slice 2F.10; UJ-17.S91). */
  protected readonly remindersPanel = this.cardOf(
    'epochs',
    async () => (await import('../../features/epochs/office/completion-reminders-panel')).CompletionRemindersPanel,
  );
  /** *Modulabschluss-Übersicht*, the same (slice 9B.52; UJ-17.S215). */
  protected readonly overviewPanel = this.cardOf(
    'epochs',
    async () => (await import('../../features/epochs/office/overview-settings-panel')).OverviewSettingsPanel,
  );
  /** *Gesundheitsangaben*, the settings of the feature health: loaded only when it is on (slice 6A.1; ADR-24). */
  protected readonly healthPanel = this.cardOf(
    'health',
    async () => (await import('../../features/health/settings-panel')).HealthSettingsPanel,
  );

  /** *Halbtage*, a part of the feature schedules: loaded only when it is on (milestone 5B; UJ-02.S30; ADR-24). */
  protected readonly halfDaysCard = this.cardOf('schedules', async () => {
    const [m] = await Promise.all([import('../../features/schedules/half-days-card'), loadStyles(schedulesCss)]);
    return m.HalfDaysCard;
  });

  /** *Kommunikation*, the settings of the feature comm: loaded only when it is on (slice 8A.1; ADR-24). */
  protected readonly commPanel = this.cardOf('comm', async () => {
    const [m] = await Promise.all([import('../../features/comm/settings-card'), loadStyles(commCss)]);
    return m.CommSettingsCard;
  });

  /** *Jahresbericht: Vorlagen*, a part of the feature learning: loaded only when it is on (slice 6B.2; UJ-02.S80; ADR-24). */
  protected readonly yearReportCard = this.cardOf(
    'learning',
    async () => (await import('../../features/learning/year-report-card')).YearReportCard,
  );

  protected readonly calendarCheck = computed(() => checkCalendar(this.calendar()));
  protected readonly calendarErrors = computed<CalendarErrors>(() => this.calendarCheck().errors);

  /** The master data of the daily features (slice 6C.0), each while its feature is on. */
  protected readonly dailyLinks = computed(() =>
    DAILY_LINKS.filter((l) => !l.feature || this.session.features().includes(l.feature)),
  );

  /** The card of a feature: loaded only while it is on. */
  private cardOf(feature: string, load: () => Promise<Type<unknown>>): Signal<Type<unknown> | null> {
    return lazyCard(load, () => this.session.features().includes(feature));
  }

  constructor() {
    inject(WayBack).keep('settings.year', this.chosenYear);
    this.api.load().catch((error: unknown) => {
      console.warn('the settings did not load', error);
      this.failed.set(true);
    });
    // The next year is gone (or none was made): the card shows the current year again.
    effect(() => {
      if (this.settings() && !this.hasNext() && !this.creatingNext()) untracked(() => this.chosenYear.set('current'));
    });
    // The classes and their sites: again whenever the settings change (a site save moves classes) and whenever a class does
    // (the card *Klassen* moves one without a new version of the settings), so *Standorte* opens with the sites of now.
    const live = this.events.of(PEOPLE_EVENT).subscribe(() => void this.loadClasses());
    inject(DestroyRef).onDestroy(() => live.unsubscribe());
    effect(() => {
      if (!this.settings()) return;
      untracked(() => void this.loadClasses());
    });
  }

  private async loadClasses(): Promise<void> {
    try {
      this.classes.set((await this.api.classes()).classes);
    } catch (error) {
      console.warn('the classes did not load', error);
    }
  }

  /** The error at a field: the form's own check once saving was tried, else what the server refused. */
  private fieldError(field: FormField, own: I18nKey | undefined): string | undefined {
    if (this.tried() && own) return this.i18n.t(own);
    const server = this.serverError();
    return server?.field === field ? this.i18n.t(server.key, server.params) : undefined;
  }

  /** The error shown at each field. */
  protected readonly shown = computed<Partial<Record<FormField, string>>>(() => ({
    name: this.fieldError('name', this.schoolErrors().name),
    shortName: this.fieldError('shortName', this.schoolErrors().shortName),
    phone: this.fieldError('phone', this.schoolErrors().phone),
    privacyUrl: this.fieldError('privacyUrl', this.schoolErrors().privacyUrl),
    from: this.fieldError('from', this.calendarErrors().from),
    to: this.fieldError('to', this.calendarErrors().to),
    grade: this.fieldError('grade', undefined),
  }));

  /** A refusal of the server that has no field of its own: below the form. */
  protected readonly formError = computed(() => {
    const server = this.serverError();
    return server && !server.field && server.row === undefined ? server : null;
  });

  /** The error at a row of a list: the form's own check, else the server's refusal of that row. */
  protected rowError(errors: Readonly<Record<number, I18nKey>>, key: number, prefix = false): string | undefined {
    const own = errors[key];
    if (own) return this.i18n.t(own);
    const server = this.serverError();
    return server && server.row === key && !!server.prefix === prefix
      ? this.i18n.t(server.key, server.params)
      : undefined;
  }

  /** "9 · OS 7": the stored number with the school's label of the grade. */
  protected gradeLabel(grade: number): string {
    return gradePick(this.i18n, grade);
  }

  /** Opens the calendar form empty for a new school year after the current one (slice 1D.19). */
  protected createNext(): void {
    this.open('calendar', true);
    this.creatingNext.set(true);
    this.chosenYear.set('next');
  }

  protected setYearView(view: 'current' | 'next'): void {
    if (this.editing() === null) this.chosenYear.set(view);
  }

  protected open(section: Section, create = false): void {
    const s = this.settings();
    if (!s) return;
    this.key = crypto.randomUUID();
    this.tried.set(false);
    this.serverError.set(null);
    this.saved.set(null);
    this.stale.set(null);
    this.reloadFailed.set(false);
    this.opened = s;
    if (section === 'school') {
      this.school.set({
        name: s.school?.name ?? '',
        shortName: s.school?.shortName ?? '',
        phone: formatPhone(s.school?.phone ?? ''),
        privacyUrl: s.school?.privacyUrl ?? '',
      });
    } else if (section === 'calendar') {
      const draft = draftOf(create ? undefined : this.shownCalendar());
      this.nextHoliday = draft.holidays.length + 1;
      this.calendar.set(draft);
    } else if (section === 'signIn') {
      this.signIn.set({
        microsoft: !!s.signIn?.microsoft,
        google: !!s.signIn?.google,
        grade: s.signIn?.loginGrade || OS_START,
      });
    } else if (section === 'rooms') {
      this.rooms.set(s.rooms.map((r) => ({ key: listKey(), id: r.id, name: r.name, inUse: r.inUse, uses: r.uses })));
    } else if (section === 'subjects') {
      this.subjects.set(
        s.subjects.map((x) => ({
          key: listKey(),
          id: x.id,
          name: x.name,
          prefix: x.prefix,
          touched: true,
          inUse: x.inUse,
          uses: x.uses,
        })),
      );
    } else {
      this.sites.set(s.sites.map((x) => ({ key: listKey(), id: x.id, name: x.name, inUse: x.inUse })));
      this.openedClassSites = Object.fromEntries(this.classes().map((c) => [c.id, c.siteId]));
      this.classSites.set(this.openedClassSites);
      this.roomSites.set(Object.fromEntries(s.rooms.map((r) => [r.id, r.siteId])));
      this.travel.set(Object.fromEntries(s.siteTravel.map((t) => [travelKey(t.siteA, t.siteB), String(t.minutes)])));
    }
    this.blocked.set(null);
    this.editing.set(section);
  }

  protected setRoom(key: number, name: string): void {
    this.rooms.update((rows) => rows.map((r) => (r.key === key ? { ...r, name } : r)));
    this.serverError.set(null);
  }

  protected addRoom(): void {
    this.rooms.update((rows) => [...rows, { key: listKey(), id: '', name: '', inUse: false }]);
  }

  /**
   * The bin of a room: an unused one goes at once; one that offerings use stays (integrity) and the
   * row says how many use it, with the way to them (UJ-17.E28).
   */
  protected removeRoom(key: number): void {
    if (this.rooms().some((r) => r.key === key && r.inUse)) {
      this.blocked.set({ list: 'rooms', key });
      return;
    }
    this.blocked.set(null);
    this.rooms.update((rows) => rows.filter((r) => r.key !== key));
  }

  protected setSubject(key: number, patch: { name?: string; prefix?: string }): void {
    this.subjects.update((rows) =>
      rows.map((r) => {
        if (r.key !== key) return r;
        if (patch.prefix !== undefined) return { ...r, prefix: patch.prefix.toUpperCase(), touched: true };
        const name = patch.name ?? r.name;
        return { ...r, name, prefix: r.id || r.touched ? r.prefix : proposePrefix(name) };
      }),
    );
    this.serverError.set(null);
  }

  protected addSubject(): void {
    this.subjects.update((rows) => [
      ...rows,
      { key: listKey(), id: '', name: '', prefix: '', touched: false, inUse: false },
    ]);
  }

  /** The bin of a subject: as for a room, kept while modules use it (UJ-17.E28). */
  protected removeSubject(key: number): void {
    if (this.subjects().some((r) => r.key === key && r.inUse)) {
      this.blocked.set({ list: 'subjects', key });
      return;
    }
    this.blocked.set(null);
    this.subjects.update((rows) => rows.filter((r) => r.key !== key));
  }

  /** The message at a room in use whose bin was clicked: "Werkraum wird von 3 Angeboten genutzt." */
  protected roomBlockedText(row: NameDraft): string {
    return this.blockedText('rooms', row);
  }

  /** The message at a subject in use whose bin was clicked: "Werken wird von 4 Modulen genutzt." */
  protected subjectBlockedText(row: NameDraft): string {
    return this.blockedText('subjects', row);
  }

  private blockedText(list: 'rooms' | 'subjects', row: NameDraft): string {
    const n = row.uses ?? 0;
    const key: I18nKey =
      list === 'rooms'
        ? n === 1
          ? 'settings.rooms.inUseOne'
          : 'settings.rooms.inUseMany'
        : n === 1
          ? 'settings.subjects.inUseOne'
          : 'settings.subjects.inUseMany';
    return this.i18n.t(key, { name: row.name.trim() || row.name, n });
  }

  protected setSite(key: number, name: string): void {
    this.sites.update((rows) => rows.map((r) => (r.key === key ? { ...r, name } : r)));
    this.serverError.set(null);
  }

  /** The colour pick of a subject (1-12, 0 for none): saved at once, the settings follow the answer. */
  protected async setColour(subjectId: string, event: Event): Promise<void> {
    this.colourFailed.set(false);
    const colour = Number(value(event));
    const saved = await this.colours.save(
      subjectId,
      () => this.api.setSubjectColour(subjectId, colour),
      () => this.colourFailed.set(true),
    );
    if (!saved) await this.api.load().catch(() => undefined);
  }
  private readonly colours = new LastChoice();

  protected addSite(): void {
    this.sites.update((rows) => [...rows, { key: listKey(), id: '', name: '', inUse: false }]);
  }

  protected removeSite(key: number): void {
    this.sites.update((rows) => rows.filter((r) => r.key !== key || r.inUse));
  }

  protected placeClass(id: string, site: string): void {
    this.classSites.update((m) => ({ ...m, [id]: site }));
  }

  protected setTravel(key: string, minutes: string): void {
    this.travel.update((m) => ({ ...m, [key]: minutes }));
  }

  protected placeRoom(id: string, site: string): void {
    this.roomSites.update((m) => ({ ...m, [id]: site }));
  }

  protected entryLabel(name: string, fallback: I18nKey): string {
    return name.trim() || this.i18n.t(fallback);
  }

  /** Drops what was typed and opens the form on the new state; without an answer everything stays. */
  protected async reload(section: Section): Promise<void> {
    const creating = this.creatingNext();
    try {
      await this.api.load();
      if (section === 'sites') this.classes.set((await this.api.classes()).classes);
    } catch (error) {
      console.warn('the new settings did not load', error);
      this.reloadFailed.set(true);
      return;
    }
    this.creatingNext.set(creating && this.canCreateNext());
    this.open(section, this.creatingNext());
  }

  protected cancel(): void {
    this.stale.set(null);
    if (this.creatingNext() || !this.hasNext()) this.chosenYear.set('current');
    this.creatingNext.set(false);
    this.editing.set(null);
    this.serverError.set(null);
  }

  protected setSchool(patch: Partial<SchoolDraft>): void {
    this.school.update((d) => ({ ...d, ...patch }));
  }

  protected setCalendar(patch: Partial<CalendarDraft>): void {
    this.calendar.update((d) => ({ ...d, ...patch }));
  }

  protected setHoliday(id: number, patch: Partial<{ name: string; from: string; to: string }>): void {
    this.calendar.update((d) => ({ ...d, holidays: d.holidays.map((h) => (h.id === id ? { ...h, ...patch } : h)) }));
  }

  protected addHoliday(): void {
    const id = this.nextHoliday++;
    this.calendar.update((d) => ({ ...d, holidays: [...d.holidays, { id, name: '', from: '', to: '' }] }));
  }

  protected removeHoliday(id: number): void {
    this.calendar.update((d) => ({ ...d, holidays: d.holidays.filter((h) => h.id !== id) }));
  }

  protected setSignIn(patch: Partial<SignInDraft>): void {
    this.signIn.update((d) => ({ ...d, ...patch }));
  }

  /** "Gespeichert um 10:04" at the card saved last, else empty. */
  protected savedText(section: Section): string {
    const saved = this.saved();
    return saved?.section === section ? this.i18n.t('settings.saved', { time: saved.time }) : '';
  }

  /** What stands at the button of a card when nothing was saved, else empty. */
  protected unsavedText(section: Section): string {
    if (this.editing() !== section) return '';
    if (this.stale() === section)
      return this.i18n.t(this.reloadFailed() ? 'settings.error.reload' : 'settings.error.stale');
    if (this.entryWrong()) return this.i18n.t('settings.error.entry');
    const e = this.formError();
    return e ? this.i18n.t(e.key, e.params) : '';
  }

  /** The refusal is about an entry of the form above the button. */
  protected toEntry(section: Section): boolean {
    return this.editing() === section && this.stale() !== section && this.entryWrong();
  }

  protected phoneText(e164: string | undefined): string {
    return formatPhone(e164 ?? '');
  }

  protected holidayLabel(name: string): string {
    return name.trim() || this.i18n.t('settings.calendar.holiday.new');
  }

  protected save(section: Section): Promise<void> {
    this.tried.set(true);
    this.serverError.set(null);
    if (section === 'school') {
      if (Object.keys(this.schoolErrors()).length > 0) return Promise.resolve();
      const d = this.school();
      return this.send(section, {
        idempotencyKey: this.key,
        section: {
          $case: 'school',
          school: {
            name: d.name.trim(),
            shortName: d.shortName.trim(),
            phone: normalizePhone(d.phone) ?? '',
            privacyUrl: d.privacyUrl.trim(),
          },
        },
      });
    }
    if (section === 'calendar') {
      const calendar = this.calendarCheck().calendar;
      if (!calendar) return Promise.resolve();
      return this.send(section, {
        idempotencyKey: this.key,
        section: { $case: 'calendar', calendar },
      });
    }
    if (section === 'rooms') {
      if (Object.keys(this.roomErrors()).length > 0) return Promise.resolve();
      const rooms = this.rooms().map((r) => ({ id: r.id, name: r.name.trim(), siteId: '', inUse: false, uses: 0 }));
      return this.send(section, {
        idempotencyKey: this.key,
        section: { $case: 'rooms', rooms: { rooms } },
      });
    }
    if (section === 'subjects') {
      const check = this.subjectCheck();
      if (Object.keys(check.name).length > 0 || Object.keys(check.prefix).length > 0) return Promise.resolve();
      const subjects = this.subjects().map((x) => ({
        id: x.id,
        name: x.name.trim(),
        prefix: x.prefix.trim().toUpperCase(),
        inUse: false,
        uses: 0,
        colour: 0,
      }));
      return this.send(section, {
        idempotencyKey: this.key,
        section: { $case: 'subjects', subjects: { subjects } },
      });
    }
    if (section === 'sites') {
      if (Object.keys(this.siteErrors()).length > 0) return Promise.resolve();
      const s = this.settings();
      const saved = new Set((s?.sites ?? []).map((x) => x.id));
      const kept = new Set(this.sites().map((x) => x.id));
      const moved = (chosen: Readonly<Record<string, string>>, current: (id: string) => string) =>
        Object.entries(chosen)
          .filter(([id, site]) => site && saved.has(site) && kept.has(site) && site !== current(id))
          .map(([id, siteId]) => ({ id, siteId, fromSiteId: current(id) }));
      // What this admin moved: against the places the form opened with, not those another admin set meanwhile.
      const classSite = new Map(Object.entries(this.openedClassSites));
      const roomSite = new Map((this.opened?.rooms ?? []).map((r) => [r.id, r.siteId]));
      return this.send(section, {
        idempotencyKey: this.key,
        section: {
          $case: 'sites',
          sites: {
            sites: this.sites().map((x) => ({ id: x.id, name: x.name.trim(), inUse: false })),
            classes: moved(this.classSites(), (id) => classSite.get(id) ?? ''),
            rooms: moved(this.roomSites(), (id) => roomSite.get(id) ?? ''),
            travel: this.travelPairs()
              .filter((p) => kept.has(p.a.id) && kept.has(p.b.id))
              .map((p) => ({ siteA: p.a.id, siteB: p.b.id, minutes: travelMinutes(this.travel()[p.key]) })),
          },
        },
      });
    }
    const d = this.signIn();
    return this.send(section, {
      idempotencyKey: this.key,
      section: { $case: 'signIn', signIn: { microsoft: d.microsoft, google: d.google, loginGrade: d.grade } },
    });
  }

  /** A list refusal that names an entry goes to that entry's row. */
  private atRow(fallback: ServerError, error: unknown): ServerError {
    if (!(error instanceof GrpcError) || error.code !== GrpcStatus.INVALID_ARGUMENT) return fallback;
    const [what, ...rest] = error.message.split(':');
    const found = ROW_ERRORS[what ?? ''];
    if (!found) return fallback;
    const name = rest.join(':');
    const rows: readonly NameDraft[] =
      found.list === 'rooms' ? this.rooms() : found.list === 'subjects' ? this.subjects() : this.sites();
    const prefixRow = found.prefix ? this.subjects().find((x) => x.prefix.toUpperCase() === name) : undefined;
    const row = prefixRow ?? rowNamed(rows, name);
    return row ? { key: found.key, row: row.key, prefix: found.prefix } : { key: found.key };
  }

  private async send(section: Section, request: Omit<SaveSchoolSettingsRequest, 'expectedVersion'>): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.stale.set(null);
    try {
      const created = this.creatingNext();
      const answer = await this.api.save(request, this.opened);
      this.editing.set(null);
      // The new year is in the settings now: show it, then the form no longer counts as creating.
      if (created) this.chosenYear.set('next');
      this.creatingNext.set(false);
      this.saved.set({ section, time: answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '' });
    } catch (error) {
      console.warn('saving the settings failed', error);
      if (error instanceof GrpcError && error.code === GrpcStatus.ABORTED) {
        // Someone changed what this card edits since the form opened (or the school year has ended): the form stays
        // as typed, and *Neuen Stand laden* opens it on the new state.
        this.reloadFailed.set(false);
        this.stale.set(section);
      } else {
        this.serverError.set(this.atRow(serverErrorOf(error), error));
      }
    } finally {
      this.saving.set(false);
    }
  }
}

/** The list refusals that name an entry ("room_duplicate:Atelier"): the message and where it goes. */
const ROW_ERRORS: Readonly<Record<string, { key: I18nKey; list: 'rooms' | 'subjects' | 'sites'; prefix?: boolean }>> = {
  room_duplicate: { key: 'settings.rooms.duplicate', list: 'rooms' },
  subject_duplicate: { key: 'settings.subjects.duplicate', list: 'subjects' },
  subject_prefix: { key: 'settings.subjects.prefixFormat', list: 'subjects', prefix: true },
  subject_prefix_duplicate: { key: 'settings.subjects.prefixTaken', list: 'subjects', prefix: true },
  subject_prefix_fixed: { key: 'settings.subjects.prefixFixed', list: 'subjects', prefix: true },
  site_duplicate: { key: 'settings.sites.duplicate', list: 'sites' },
  site_in_use: { key: 'settings.sites.inUse', list: 'sites' },
  room_in_use: { key: 'settings.rooms.inUse', list: 'rooms' },
  subject_in_use: { key: 'settings.subjects.inUse', list: 'subjects' },
};

/** What the form says to a refusal of the server, by the field it names (INVALID_ARGUMENT). */
const FIELD_ERRORS: Readonly<Record<string, ServerError>> = {
  // The form refuses an empty name itself; the server's refusal is then the length or a control character.
  name: { key: 'settings.error.nameLong', field: 'name' },
  short_name: { key: 'settings.error.shortLong', field: 'shortName' },
  phone: { key: 'settings.error.phone', field: 'phone' },
  privacy_url: { key: 'settings.error.privacy', field: 'privacyUrl' },
  first_day: { key: 'settings.error.yearOverlap', field: 'from' },
  last_overlap: { key: 'settings.error.lastOverlap', field: 'to' },
  next_year_exists: { key: 'settings.error.nextExists' },
  // The form checks the order itself; the server's refusal is then a last school day before today.
  last_day: { key: 'settings.error.lastPast', field: 'to' },
  login_grade: { key: 'settings.error.grade', field: 'grade' },
  holiday: { key: 'settings.error.holiday' },
};

/** The field the server named, the demo's domain, or that it did not answer. */
export function serverErrorOf(error: unknown): ServerError {
  if (error instanceof GrpcError && error.message === 'someone_else') return { key: 'settings.error.someoneElse' };
  if (error instanceof GrpcError && error.code === GrpcStatus.INVALID_ARGUMENT) {
    return FIELD_ERRORS[error.message] ?? { key: 'settings.error.save' };
  }
  if (
    error instanceof GrpcError &&
    error.code === GrpcStatus.FAILED_PRECONDITION &&
    error.message.startsWith('link_domain:')
  ) {
    return {
      key: 'settings.error.linkDomain',
      params: { domain: error.message.slice('link_domain:'.length) },
      field: 'privacyUrl',
    };
  }
  if (
    error instanceof GrpcError &&
    error.code === GrpcStatus.FAILED_PRECONDITION &&
    error.message.startsWith('year_in_use:')
  ) {
    const names = error.message.slice('year_in_use:'.length).split('|').join(', ');
    return { key: 'settings.error.yearInUse', params: { names } };
  }
  return { key: 'settings.error.save' };
}

/** The key of a pair of sites: the smaller ID first, as the server orders it. */
function travelKey(a: string, b: string): string {
  return a < b ? `${a}|${b}` : `${b}|${a}`;
}

/** The minutes typed for a pair: a whole number from 0 to 600, anything else is 0 (no travel time). */
function travelMinutes(text: string | undefined): number {
  const n = Math.round(Number(text));
  return Number.isFinite(n) ? Math.min(Math.max(n, 0), 600) : 0;
}
