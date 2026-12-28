import {
  ChangeDetectionStrategy,
  Component,
  ComponentRef,
  DestroyRef,
  ElementRef,
  Injector,
  Type,
  ViewContainerRef,
  afterNextRender,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { DOCUMENT, NgComponentOutlet } from '@angular/common';
import {
  ActivatedRoute,
  NavigationEnd,
  NavigationError,
  Router,
  RouterLink,
  RouterLinkActive,
  RouterOutlet,
} from '@angular/router';
import assemblyCss from '../../../styles/assembly.css' with { loader: 'file' };
import feedbackCss from '../../../styles/feedback.css' with { loader: 'file' };
import menuCss from '../../../styles/menu.css' with { loader: 'file' };
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon, IconName } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { PushDevice } from '../account/push-device';
import { PushNotice } from '../account/push-notice';
import { AuthService } from '../auth/auth.service';
import { FeedbackRoute } from '../feedback/feedback-route';
import type { FeedbackSheet } from '../feedback/feedback.sheet';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { lazyCard } from '../lazy-card';
import { loadStyles } from '../styles';
import { ViewChosen, mealStaffView, officeView, staffMealView } from '../people/office';
import { NotificationStore } from '../notifications/notifications.store';
import { numericDate } from '../people/labels';
import { mealExportOn } from './features';
import { OfflineReady } from './offline-ready';
import { dailyEntry, dailyTabs } from './daily';
import { StepUp } from '../auth/step-up';
import { loadStepUp, stepUpAhead } from './step-up.routes';
import { NavigationNote } from '../navigation-note';
import { NotOpened, OtherAccount } from '../not-opened';
import { SessionEnd } from '../session-end';
import { Unsaved } from '../unsaved';
import { BackLink } from '../back-link';
import { WayBack } from '../way-back';

/** The label of each role (role switcher, account menu). */
export const ROLE_KEYS: Readonly<Record<Role, I18nKey | undefined>> = {
  [Role.ROLE_UNSPECIFIED]: undefined,
  [Role.UNRECOGNIZED]: undefined,
  [Role.ROLE_GUARDIAN]: 'shell.role.GUARDIAN',
  [Role.ROLE_STUDENT_OS]: 'shell.role.STUDENT_OS',
  [Role.ROLE_TEACHER]: 'shell.role.TEACHER',
  [Role.ROLE_SECRETARY]: 'shell.role.SECRETARY',
  [Role.ROLE_KITCHEN_STAFF]: 'shell.role.KITCHEN_STAFF',
  [Role.ROLE_CARE_STAFF]: 'shell.role.CARE_STAFF',
  [Role.ROLE_BUS_DRIVER]: 'shell.role.BUS_DRIVER',
  [Role.ROLE_FINANCE_ADMIN]: 'shell.role.FINANCE_ADMIN',
  [Role.ROLE_SCHOOL_ADMIN]: 'shell.role.SCHOOL_ADMIN',
  [Role.ROLE_DPO_AUDITOR]: 'shell.role.DPO_AUDITOR',
};

/** One entry of the navigation; its short label stands in the bottom bar of the phone where the full one does not fit. */
interface NavEntry {
  readonly id: string;
  readonly link: string;
  readonly icon: IconName;
  readonly label: I18nKey;
  readonly short?: I18nKey;
  /** Current only on this very address, not on the pages below it. */
  readonly exact?: boolean;
  /** Other areas whose pages belong to this entry. */
  readonly also?: readonly string[];
}

/** Who counts at the assembly point, and the parents of a child who is missing (authz.ActionEvacuation, ActionMissingCase). */
const ALARMED: readonly Role[] = [
  Role.ROLE_GUARDIAN,
  Role.ROLE_TEACHER,
  Role.ROLE_CARE_STAFF,
  Role.ROLE_SECRETARY,
  Role.ROLE_SCHOOL_ADMIN,
];

/** The places of the bottom bar on the phone; with more entries the fifth is *Mehr* (design/AUTHORING §4). */
const BAR_PLACES = 5;

/**
 * The signed-in shell (design/README §5, boards Home and every signed-in board): the brand with the
 * school's name and the account menu (name, role, the role switcher for a person with several roles,
 * sign-out), the navigation (bottom bar < 700 px, icon rail, sidebar ≥ 1024 px with the person at
 * its foot) and the system banner for the connection. Its data is WhoAmI (SessionStore). The
 * navigation holds the destinations that exist: Start for everyone but the office, whose core
 * navigation is *Übersicht*, *Personen* and, for the school admin, *Einstellungen* (board
 * Dashboard, UJ-13.S1); the features' entries come with their slices. The bell beside the account
 * menu counts the unread notices live and opens the notification list (slice 1A.9).
 */
@Component({
  selector: 'sk-shell',
  imports: [
    BackLink,
    NgComponentOutlet,
    NotOpened,
    RouterOutlet,
    RouterLink,
    SchoolLogo,
    RouterLinkActive,
    Icon,
    Button,
    Chip,
    OtherAccount,
  ],
  providers: [PushDevice],
  templateUrl: './shell.html',
  host: { '(document:keydown.escape)': 'escapeMore()', '(document:click)': 'clickedOutside($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Shell {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  protected readonly session = inject(SessionStore);
  /** The notification list: the bell's unread count, live (slice 1A.9). */
  protected readonly notices = inject(NotificationStore);
  /** The step-up prompt of a sensitive action (slice 1C.3, board Totp "Step-up"). */
  protected readonly stepUp = inject(StepUp);
  /** Its sheet, loaded ahead (stepUpAhead). When it does not come, the action ends as if she had cancelled it, and the page says why. */
  protected readonly stepUpSheet = lazyCard(
    () => {
      this.navigation.partAsked();
      return loadStepUp(this.i18n);
    },
    () => this.stepUp.prompt() !== null,
    (error) => {
      this.stepUp.prompt()?.cancelled();
      this.navigation.partFailed(error);
    },
  );
  /** A push that was tapped while the portal is open (slice 8A.5). */
  protected readonly pushed = inject(PushNotice);
  private readonly push = inject(PushDevice);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly menu = viewChild<ElementRef<HTMLDetailsElement>>('menu');
  private readonly document = inject(DOCUMENT);
  /** The header of a printout (REQ-TECH-RPC-013): shown only by the print stylesheet. */
  private readonly printHead = viewChild<ElementRef<HTMLElement>>('printHead');

  /** The scrolling content: the document does not scroll, only .sk-main does. */
  private readonly main = viewChild<ElementRef<HTMLElement>>('main');
  private path: string | null = null;
  private readonly bar = viewChild<ElementRef<HTMLElement>>('bar');
  private readonly unsaved = inject(Unsaved);
  /** When her session has ended, nothing of hers stands here any more, whether or not the sign-in page can be loaded. */
  protected readonly sessionEnd = inject(SessionEnd);
  private readonly navigation = inject(NavigationNote);
  private readonly ready = inject(OfflineReady);
  /** The pages of the signed-in area. */
  private readonly pages = inject(ActivatedRoute).routeConfig?.children ?? [];
  private readonly moreButton = viewChild<ElementRef<HTMLButtonElement>>('moreButton');
  protected readonly wayBack = inject(WayBack);
  /** The handle of the menu comes after the frame (issue 504). */
  protected readonly menuWidth = lazyCard(async () => {
    const [{ MenuWidth }] = await Promise.all([import('./menu-width'), loadStyles(menuCss)]);
    return MenuWidth;
  });
  /** The address of the open page without its query, for *Mehr*. */
  private readonly address = signal('');

  constructor() {
    // The sheet of the feedback stands in its place as soon as its code is there.
    effect(() => {
      const type = this.sheetCard();
      const host = this.sheetHost();
      if (type && host) untracked(() => this.showSheet(host, type));
    });
    const injector = inject(Injector);
    this.pushed.begin();
    inject(DestroyRef).onDestroy(() => this.pushed.end());
    // The pushes of this device go on under the session of today.
    void this.push.renew().catch((error: unknown) => console.warn('the pushes were not renewed', error));
    // A new page starts at the top of the content and takes the keyboard focus (so the arrow and page
    // keys scroll it, also after a reload or a deep link: the first navigation counts); a change of query parameters only (search, filters) keeps scroll and focus, and a
    // page she comes back to is where she left it (core/way-back.ts).
    inject(DestroyRef).onDestroy(
      this.wayBack.begin(
        () => this.main()?.nativeElement,
        () => this.session.view(),
      ),
    );
    const navigated = this.router.events.subscribe((event) => {
      if (!(event instanceof NavigationEnd)) return;
      // The sign-in page too: whoever signs out without a network gets to it.
      void this.ready.load([stepUpAhead, ...this.pages, ...this.router.config]);
      const address = event.urlAfterRedirects.split(/[?#]/)[0];
      this.address.set(address);
      // The start page of another view is another page at the same address (UJ-11.S5).
      const path = `${this.session.view()} ${address}`;
      if (path === this.path) return;
      this.path = path;
      this.more.set(false);
      // At the first navigation the frame is not drawn yet: its content stands under a condition (sessionEnd).
      if (this.main()) this.land();
      else afterNextRender({ mixedReadWrite: () => this.land() }, { injector });
    });
    inject(DestroyRef).onDestroy(() => navigated.unsubscribe());
    // Another view, chosen in the menu or by a link that belongs to it, is said aloud; the first one is not news.
    let shown: Role | null = null;
    effect(() => {
      const view = this.session.view();
      if (view === Role.ROLE_UNSPECIFIED) return;
      if (shown !== null && shown !== view) untracked(() => this.viewNote.set(this.label(view)));
      shown = view;
    });
    // The header is written the moment the page goes to print (the browser's print, or print media
    // as a test renders it): the screen's title, the school's name and today on the server's clock.
    const view = this.document.defaultView;
    if (!view) return;
    const write = () => this.writePrintHead();
    const print = view.matchMedia('print');
    print.addEventListener('change', write);
    view.addEventListener('beforeprint', write);
    inject(DestroyRef).onDestroy(() => {
      print.removeEventListener('change', write);
      view.removeEventListener('beforeprint', write);
    });
  }

  /** "Personen · Spiel-Schule · 11.01.2027 · Suche: «keller», 2 von 55": the page's heading, the school, today (WhoAmI), the search of its list. */
  private writePrintHead(): void {
    const head = this.printHead()?.nativeElement;
    if (!head) return;
    const title = this.document.querySelector('.sk-main h1')?.textContent?.trim() ?? '';
    const searches = this.document.querySelectorAll<HTMLElement>('.sk-main [data-print]');
    head.textContent = [
      title,
      this.school.name(),
      numericDate(this.session.me()?.today),
      ...[...searches].map((e) => e.dataset['print']!),
    ]
      .filter((p) => p !== '')
      .join(' · ');
  }

  protected readonly leaving = signal(false);
  /** The view just switched to, for a screen reader; empty before the first switch. */
  protected readonly viewNote = signal('');
  protected readonly initials = computed(() => {
    const me = this.session.me();
    return me ? (me.firstName.charAt(0) + me.lastName.charAt(0)).toUpperCase() : '';
  });
  protected readonly bellLabel = computed(() => {
    const n = this.notices.unread();
    return n === 0
      ? this.i18n.t('shell.bell.allRead')
      : this.i18n.t(n === 1 ? 'shell.bell.unread.one' : 'shell.bell.unread.many', { count: n });
  });
  protected readonly roleLabel = computed(() => this.label(this.session.view()));
  /** The office's view (secretary, school admin) has the dashboard and the people (slice 1A.1). */
  protected readonly office = computed(() => officeView(this.session.view()));
  /** The school admin's view has the settings (slice 1B.1). */
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  /** The epochs feature is on: the school admin's and the teacher's menus have *Module* (slices 2A.1, 2A.2). */
  protected readonly modules = computed(() => this.session.features().includes('epochs'));
  /** The feature learning is on: whoever writes in reports, teachers and the care staff a template names, has *Berichte* (slice 6B.2); the office has them on its overview. */
  protected readonly reports = computed(
    () =>
      (this.teacher() || this.session.view() === Role.ROLE_CARE_STAFF) &&
      this.session.features().includes('learning') &&
      this.session.yearReports(),
  );
  /** The feature health is on: a teacher's menu has *Notfallkarten*, the DPO's *Zugriffe* (slice 6A.1). */
  protected readonly health = computed(() => this.session.features().includes('health'));
  /** The feature learning is on: a family's view has *Dokumente*, the finished reports (slice 6B.3). */
  protected readonly documents = computed(() => this.planner() && this.session.features().includes('learning'));
  /** A student's or a guardian's view has *Module*: the week planner (slice 2B.1). */
  protected readonly planner = computed(
    () => this.session.view() === Role.ROLE_STUDENT_OS || this.session.view() === Role.ROLE_GUARDIAN,
  );
  /** A teacher's view has *Module* while epochs is on: her own modules and the catalog (slice 2A.2). */
  protected readonly teacher = computed(() => this.session.view() === Role.ROLE_TEACHER);
  /** *Post* while the comm feature is on (slice 8A.1): the families, teachers, the office, finance for the messages (8A.3), and the care for the conferences. */
  protected readonly post = computed(
    () =>
      this.session.features().includes('comm') &&
      (this.planner() ||
        this.teacher() ||
        this.office() ||
        [Role.ROLE_FINANCE_ADMIN, Role.ROLE_CARE_STAFF].includes(this.session.view())),
  );
  /** *Mittagstisch* while the meals feature is on (slice 3A.1): a teacher, finance, the office, and a guardian unless it is a tab of *Alltag*. */
  protected readonly meals = computed(
    () =>
      this.session.features().includes('meals') &&
      ((this.session.view() === Role.ROLE_GUARDIAN && !this.daily()) ||
        this.teacher() ||
        mealStaffView(this.session.view())),
  );
  /** *Mein Essen* in the account menu (slice 3A.4): the kitchen, the bus and the care, whose menus have no *Mittagstisch*. */
  protected readonly ownMeal = computed(
    () => this.session.features().includes('meals') && !this.meals() && staffMealView(this.session.view()),
  );
  /** *Meine Dokumente* in the account menu (slice 9B.48): everybody who works at the school. */
  protected readonly ownPapers = computed(() => this.ownWeek() || this.session.view() === Role.ROLE_DPO_AUDITOR);
  /** *Mein Einsatz* in the account menu (slice 7B.2): everybody who works at the school. */
  protected readonly ownWeek = computed(() => staffMealView(this.session.view()));
  /** *Exporte*: the office's of the modules (slice 2E.1), and the lunch lines for the office and finance (slice 3A.6). */
  protected readonly exports = computed(
    () =>
      (this.office() && this.modules()) ||
      (mealStaffView(this.session.view()) && mealExportOn(this.session.features())),
  );
  /** The kitchen's view starts on its list while the meals feature is on (slice 3A.1). */
  protected readonly kitchen = computed(
    () => this.session.features().includes('meals') && this.session.view() === Role.ROLE_KITCHEN_STAFF,
  );
  /** *Alltag* or *Präsenz*: the pages of the daily features under one entry (design/AUTHORING §4; slice 6C.0). */
  private readonly daily = computed(() =>
    dailyEntry(this.session.view(), this.session.features(), this.session.chores()),
  );
  /** The care staff's view starts on who may collect whom (slice 9B.2). */
  protected readonly care = computed(() => this.session.view() === Role.ROLE_CARE_STAFF);
  /** *Familienänderungen* of finance (slice 9B.2): while a feature sends invoices. */
  protected readonly familyChanges = computed(
    () => this.session.view() === Role.ROLE_FINANCE_ADMIN && this.session.features().includes('finance'),
  );
  /** The DPO's view has the audit trail in its menu (slice 1B.3); the school admin's reaches it from the settings. */
  protected readonly dpo = computed(() => this.session.view() === Role.ROLE_DPO_AUDITOR);
  /** *Zugangsdaten* while the logins feature is on (issue 398): the families, teachers and the office; the DPO reads the log. */
  protected readonly logins = computed(
    () =>
      this.session.features().includes('logins') && (this.planner() || this.teacher() || this.office() || this.dpo()),
  );
  /** *Wochenplan* (issue 518): the server says who makes, reads or has one; the secretary, finance, the kitchen and the bus never do. */
  protected readonly weekTasks = computed(
    () => this.session.weekPlans() && (this.planner() || this.teacher() || this.admin() || this.care()),
  );
  /** What the view can open, in the order of the menu (design/AUTHORING §4); a feature adds its entry here. */
  private readonly menuEntries = computed<NavEntry[]>(() => {
    const daily = this.daily();
    const sheet = dailyTabs(this.session.view(), this.session.features()).find((t) => t.id === 'daysheet');
    const all: (NavEntry | false)[] = [
      this.kitchen() && { id: 'kitchen', link: '/kitchen', icon: 'meal', label: 'shell.nav.kitchen', exact: true },
      this.kitchen() && { id: 'menu', link: '/kitchen/menu', icon: 'calendar', label: 'shell.nav.menu' },
      this.kitchen() && { id: 'lunch', link: '/lunch', icon: 'people', label: 'shell.daily.lunch' },
      this.care() && { id: 'pickup', link: '/pickup', icon: 'people', label: 'shell.nav.pickup' },
      !this.kitchen() &&
        !this.care() &&
        !this.office() && { id: 'start', link: '/', icon: 'home', label: 'shell.nav.start', exact: true },
      // The second place: in an emergency it is never behind *Mehr*.
      this.teacher() &&
        this.health() && {
          id: 'emergency',
          link: '/health/cards',
          icon: 'alert',
          label: 'shell.nav.emergency',
          short: 'shell.nav.emergency.short',
        },
      this.office() && { id: 'overview', link: '/overview', icon: 'overview', label: 'shell.nav.overview' },
      this.office() && {
        id: 'people',
        link: '/people',
        also: ['/lists', '/family-form', '/papers', '/letters'],
        icon: 'people',
        label: 'shell.nav.people',
      },
      (this.office() || this.teacher()) &&
        this.modules() && { id: 'modules', link: '/modules', icon: 'calendar', label: 'shell.nav.modules' },
      this.meals() && {
        id: 'meals',
        link: '/meals',
        icon: 'meal',
        label: 'shell.nav.meals',
        short: 'shell.nav.meals.short',
      },
      this.exports() && { id: 'exports', link: '/exports', icon: 'download', label: 'shell.nav.exports' },
      daily !== undefined && {
        id: 'daily',
        link: daily.path,
        icon: 'clock',
        label: daily.label,
        also: dailyTabs(this.session.view(), this.session.features(), this.session.chores()).map((t) => t.path),
      },
      !daily &&
        sheet !== undefined && {
          id: 'daysheet',
          link: sheet.path,
          also: ['/visits', '/chores'],
          icon: 'calendar',
          label: 'shell.nav.daysheet',
          short: 'shell.nav.daysheet.short',
        },
      this.office() &&
        this.modules() && {
          id: 'weekPlans',
          link: '/coachees/overview',
          icon: 'calendar',
          label: 'shell.nav.weekPlans',
        },
      this.teacher() &&
        this.modules() && { id: 'coachees', link: '/coachees', icon: 'people', label: 'shell.nav.coachees' },
      // The telephone list and the class list: without a feature they are in the bar of the phone, behind *Coachees* otherwise.
      this.teacher() && {
        id: 'lists',
        link: '/lists/phones',
        also: ['/lists'],
        icon: 'people',
        label: 'shell.nav.people',
      },
      this.session.view() === Role.ROLE_CARE_STAFF && {
        id: 'lists',
        link: '/lists/coaches',
        also: ['/lists'],
        icon: 'people',
        label: 'shell.nav.people',
      },
      this.teacher() &&
        this.modules() && {
          id: 'enrolments',
          link: '/modules/enrolments',
          icon: 'file',
          label: 'shell.nav.enrolments',
          short: 'shell.nav.enrolments.short',
        },
      this.reports() && { id: 'reports', link: '/year-reports', icon: 'edit', label: 'shell.nav.reports' },
      this.planner() && this.modules() && { id: 'plan', link: '/plan', icon: 'calendar', label: 'shell.nav.modules' },
      this.weekTasks() && { id: 'weekTasks', link: '/week-plans', icon: 'check', label: 'shell.nav.weekTasks' },
      this.documents() && { id: 'documents', link: '/documents', icon: 'file', label: 'shell.nav.documents' },
      this.post() && { id: 'post', link: '/post', icon: 'mail', label: 'shell.nav.post' },
      this.familyChanges() && {
        id: 'familyChanges',
        link: '/family-changes',
        icon: 'people',
        label: 'shell.nav.familyChanges',
      },
      // The dates of the school year: everybody has some.
      { id: 'dates', link: '/dates', icon: 'calendar', label: 'shell.nav.dates' },
      this.logins() && {
        id: 'logins',
        link: this.dpo() ? '/logins/log' : '/logins',
        icon: 'key',
        label: 'shell.nav.logins',
        short: 'shell.nav.logins.short',
      },
      this.admin() && {
        id: 'settings',
        link: '/settings',
        icon: 'settings',
        label: 'shell.nav.settings',
        short: 'shell.nav.settings.short',
      },
      this.dpo() &&
        this.health() && { id: 'access', link: '/health/access', icon: 'shield', label: 'shell.nav.access' },
      this.dpo() && { id: 'audit', link: '/audit', icon: 'file', label: 'shell.nav.audit' },
    ];
    return all.filter((e) => e !== false);
  });
  /** The bar and, with more than five entries, what *Mehr* holds from the fifth on. Rail and sidebar show both in one row. */
  protected readonly entries = computed(() => {
    const all = this.menuEntries();
    const n = all.length > BAR_PLACES ? BAR_PLACES - 1 : all.length;
    return { bar: all.slice(0, n), more: all.slice(n) };
  });
  /** The panel of *Mehr* is open. */
  protected readonly more = signal(false);
  protected readonly moreCurrent = computed(() => this.entries().more.some((e) => this.here(e)));

  /**
   * The one entry the open page belongs to: the one whose address, or whose second area, is the closest above it. *Einschreibungen*
   * (`/modules/enrolments`) lies below *Module* and marks only itself (issue 431).
   */
  private readonly current = computed(() => {
    const page = this.address();
    let best: { id: string; length: number } | undefined;
    for (const e of this.menuEntries()) {
      for (const area of [e.link, ...(e.also ?? [])]) {
        const at = page === area || (!e.exact && page.startsWith(area + '/'));
        if (at && area.length > (best?.length ?? 0)) best = { id: e.id, length: area.length };
      }
    }
    return best?.id;
  });

  protected here(entry: NavEntry): boolean {
    return entry.id === this.current();
  }

  /**
   * A new page: from its top, and with the focus in the content unless the page has taken it inside already. The link just clicked in the sidebar (or
   * the body after a reload) is not scrollable, so the keys would reach nothing.
   */
  private land(): void {
    const main = this.main()?.nativeElement;
    if (main) this.wayBack.land(main);
    if (main && !main.contains(this.document.activeElement)) main.focus({ preventScroll: true });
  }

  protected escapeMore(): void {
    if (!this.more()) return;
    this.more.set(false);
    this.moreButton()?.nativeElement.focus();
  }

  protected clickedOutside(event: Event): void {
    if (this.more() && !this.bar()?.nativeElement.contains(event.target as Node)) this.more.set(false);
  }

  /** The socket is down and being restored: the system banner says so (live region). */
  protected readonly lost = this.session.lost;
  /** Outside production every page has the Feedback button (ADR-25); production has no feedback. */
  protected readonly feedback = computed(() => {
    const env = this.session.me()?.env;
    return !!env && env !== 'production';
  });
  /** The route the open feedback sheet was opened on; null while it is closed. */
  protected readonly sheet = signal<string | null>(null);

  private readonly feedbackRoute = inject(FeedbackRoute);
  private readonly sheetHost = viewChild('sheetHost', { read: ViewContainerRef });
  /** The sheet stands there: only then the page behind it is out of reach. Until its code has come, the page and the bar of an alarm stay usable. */
  protected readonly sheetOpen = signal(false);
  private sheetRef: ComponentRef<unknown> | null = null;

  /**
   * What the office entered for the children of a guardian stands above her page until she confirms it (slice 9B.8): a part of the feature comm,
   * loaded for her view while it is on.
   */
  protected readonly phoneHint = lazyCard(
    async () => (await import('../../features/comm/phone-hint')).PhoneHint,
    () => this.session.view() === Role.ROLE_GUARDIAN && this.session.features().includes('comm'),
  );

  /**
   * The red bar of the alarms (slice 7B.4), a part of the feature safety: an alarm and a missing child stand on every page of whoever has to act, in whatever
   * view she is.
   */
  protected readonly alarmStrip = lazyCard(
    async () => {
      const [{ AlarmStrip }] = await Promise.all([
        import('../../features/safety/alarm-strip'),
        loadStyles(assemblyCss),
      ]);
      return AlarmStrip;
    },
    () => this.session.features().includes('safety') && this.session.roles().some((r) => ALARMED.includes(r)),
  );

  /** The code, store and texts of the feedback load only when it is opened. */
  private readonly sheetCard = lazyCard(
    async () => {
      const [{ FeedbackSheet }] = await Promise.all([import('../feedback/feedback.sheet'), loadStyles(feedbackCss)]);
      return FeedbackSheet;
    },
    () => this.sheet() !== null,
  );

  protected openFeedback(): void {
    // The page of now, also when the sheet comes only with the connection.
    this.sheet.set(this.feedbackRoute.current() ?? this.router.url);
  }

  private showSheet(host: ViewContainerRef, type: Type<FeedbackSheet>): void {
    if (this.sheetRef) return;
    const ref = host.createComponent(type);
    ref.setInput('route', this.sheet());
    ref.instance.closed.subscribe(() => this.closeFeedback());
    this.sheetRef = ref;
    this.sheetOpen.set(true);
  }

  protected closeFeedback(): void {
    this.sheetRef?.destroy();
    this.sheetRef = null;
    this.sheetOpen.set(false);
    this.sheet.set(null);
  }

  protected label(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  /**
   * Another view of the person: the page at the same address may be another one there (*Mittagstisch* of a teacher and of a guardian), or
   * none, then the start page follows. The router matches the address again, without its query, which names what the former view chose.
   * Typed text that is not saved is asked for first.
   */
  protected async choose(role: Role): Promise<void> {
    this.closeMenu();
    if (role === this.session.view()) return;
    const address = this.router.url.split(/[?#]/)[0]!;
    try {
      // First the page, then the question: what is typed is not given up for a page that does not open.
      await this.ready.loadPage(this.pages, address, role);
    } catch (error) {
      return this.navigation.failed(new NavigationError(0, address, error));
    }
    // She has gone on to another page meanwhile: nothing takes her back to this one.
    if (this.router.url.split(/[?#]/)[0] !== address || !(await this.unsaved.mayLeave())) return;
    const info: ViewChosen = { viewBefore: this.session.view() };
    this.session.choose(role);
    await this.router.navigateByUrl(address, { onSameUrlNavigation: 'reload', info });
  }

  protected closeMenu(): void {
    this.menu()?.nativeElement.removeAttribute('open');
  }

  /** Demo instance: ends the demo session and returns to the demo start page (UJ-13.S11). */
  protected switchRole(): Promise<void> {
    return this.signOut();
  }

  /**
   * Ends the session; the server closes the socket of every tab with 1008. A demo instance returns to
   * its demo start page, every other installation to the login page.
   */
  protected async toSignIn(): Promise<void> {
    await this.navigation.goTo(this.school.testing()?.demo ? '/demo' : '/login');
  }

  protected async signOut(): Promise<void> {
    // The page may ask about typed text: the menu would stand over the question.
    this.closeMenu();
    if (this.leaving() || !(await this.unsaved.mayLeave()) || !(await this.sessionEnd.mayLose())) return;
    // At once, before the request: also without a network nothing of hers stays.
    await this.sessionEnd.end();
    this.leaving.set(true);
    try {
      void this.push.signedOut();
      // Whatever becomes of the request, she is out of this page.
      if (await this.auth.signOut().catch(() => false)) this.document.location.assign('/');
      else await this.toSignIn();
    } finally {
      this.leaving.set(false);
    }
  }
}
