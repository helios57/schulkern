import {
  ChangeDetectionStrategy,
  Component,
  ComponentRef,
  DestroyRef,
  ElementRef,
  ViewContainerRef,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { NavigationEnd, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { ConnectionState } from 'nggorpc';
import feedbackCss from '../../../styles/feedback.css' with { loader: 'file' };
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { AuthService } from '../auth/auth.service';
import { FeedbackRoute } from '../feedback/feedback-route';
import { I18n, I18nKey } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { School } from '../school';
import { loadStyles } from '../styles';
import { officeView } from '../people/office';
import { NotificationStore } from '../notifications/notifications.store';
import { numericDate } from '../people/labels';
import { StepUp } from '../auth/step-up';
import { StepUpSheet } from './step-up.sheet';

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
  imports: [RouterOutlet, RouterLink, SchoolLogo, RouterLinkActive, Icon, Button, Chip, StepUpSheet],
  templateUrl: './shell.html',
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
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly menu = viewChild<ElementRef<HTMLDetailsElement>>('menu');
  private readonly document = inject(DOCUMENT);
  /** The header of a printout (REQ-TECH-RPC-013): shown only by the print stylesheet. */
  private readonly printHead = viewChild<ElementRef<HTMLElement>>('printHead');

  /** The scrolling content: the document does not scroll, only .sk-main does. */
  private readonly main = viewChild<ElementRef<HTMLElement>>('main');
  private path: string | null = null;

  constructor() {
    // A new page starts at the top of the content and takes the keyboard focus (so the arrow and page
    // keys scroll it, also after a reload or a deep link: the first navigation counts); a change of query parameters only (search, filters) keeps scroll and focus, and a
    // list that needs its place restores .sk-main.scrollTop itself (FRONTEND-AND-UX).
    const navigated = this.router.events.subscribe((event) => {
      if (!(event instanceof NavigationEnd)) return;
      const path = event.urlAfterRedirects.split(/[?#]/)[0];
      if (path === this.path) return;
      this.path = path;
      const main = this.main()?.nativeElement;
      main?.scrollTo(0, 0);
      // Focus the content unless a page has taken focus inside it already; the link just clicked in the
      // sidebar (or the body after a reload) is not scrollable, so the keys would reach nothing.
      if (main && !main.contains(this.document.activeElement)) main.focus({ preventScroll: true });
    });
    inject(DestroyRef).onDestroy(() => navigated.unsubscribe());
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

  /** "Personen · Spiel-Schule · 11.01.2027": the page's heading, the school, today (WhoAmI). */
  private writePrintHead(): void {
    const head = this.printHead()?.nativeElement;
    if (!head) return;
    const title = this.document.querySelector('.sk-main h1')?.textContent?.trim() ?? '';
    head.textContent = [title, this.school.name(), numericDate(this.session.me()?.today)]
      .filter((p) => p !== '')
      .join(' · ');
  }

  protected readonly leaving = signal(false);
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
  /** A student's or a guardian's view has *Module*: the week planner (slice 2B.1). */
  protected readonly planner = computed(
    () => this.session.view() === Role.ROLE_STUDENT_OS || this.session.view() === Role.ROLE_GUARDIAN,
  );
  /** A teacher's view has *Module* while epochs is on: her own modules and the catalog (slice 2A.2). */
  protected readonly teacher = computed(() => this.session.view() === Role.ROLE_TEACHER);
  /** *Post* while the comm feature is on (slice 8A.1): the families, teachers and the office. */
  protected readonly post = computed(
    () => this.session.features().includes('comm') && (this.planner() || this.teacher() || this.office()),
  );
  /** The DPO's view has the audit trail in its menu (slice 1B.3); the school admin's reaches it from the settings. */
  protected readonly dpo = computed(() => this.session.view() === Role.ROLE_DPO_AUDITOR);
  /** The socket is down and being restored: the system banner says so (live region). */
  protected readonly lost = computed(() => this.session.connection.state() === ConnectionState.Reconnecting);
  /** Outside production every page has the Feedback button (ADR-25); production has no feedback. */
  protected readonly feedback = computed(() => {
    const env = this.session.me()?.env;
    return !!env && env !== 'production';
  });
  /** The route the open feedback sheet was opened on; null while it is closed. */
  protected readonly sheet = signal<string | null>(null);

  private readonly feedbackRoute = inject(FeedbackRoute);
  private readonly sheetHost = viewChild('sheetHost', { read: ViewContainerRef });
  private sheetRef: ComponentRef<unknown> | null = null;

  /** Opens the sheet: its code, store and texts load only now (a lazy chunk). */
  protected async openFeedback(): Promise<void> {
    const route = this.feedbackRoute.current() ?? this.router.url;
    this.sheet.set(route);
    const [{ FeedbackSheet }] = await Promise.all([import('../feedback/feedback.sheet'), loadStyles(feedbackCss)]);
    const host = this.sheetHost();
    if (!host || this.sheet() !== route || this.sheetRef) return;
    const ref = host.createComponent(FeedbackSheet);
    ref.setInput('route', route);
    ref.instance.closed.subscribe(() => this.closeFeedback());
    this.sheetRef = ref;
  }

  protected closeFeedback(): void {
    this.sheetRef?.destroy();
    this.sheetRef = null;
    this.sheet.set(null);
  }

  protected label(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected choose(role: Role): void {
    this.session.choose(role);
    this.closeMenu();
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
  protected async signOut(): Promise<void> {
    if (this.leaving()) return;
    this.leaving.set(true);
    try {
      await this.auth.signOut();
    } catch (error) {
      // The server did not answer: the page forgets the person anyway, and the login page says where they stand.
      console.warn('Signing out did not reach the server', error);
    } finally {
      await this.router.navigateByUrl(this.school.testing()?.demo ? '/demo' : '/login');
      this.leaving.set(false);
    }
  }
}
