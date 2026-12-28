import { DOCUMENT, DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { MultiTabRpcClient } from 'nggorpc/multi-tab';
import { injectConnection } from 'nggorpc/signals';
import { filter, firstValueFrom, map } from 'rxjs';
import { I18n } from '../i18n/i18n';
import { AuthService } from '../auth/auth.service';
import { AppearanceChanged } from '../../../gen/schulkern/account/v1/account';
import { SchoolSettingsChanged } from '../../../gen/schulkern/core/v1/settings';
import { SchoolThemeChanged } from '../../../gen/schulkern/core/v1/theme';
import { Role, SessionServiceDefinition, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { Appearance } from '../appearance/appearance';
import { fromWire } from '../appearance/wire';
import { School, setOwnGradeLabels } from '../school';
import { startFiles } from '../shell/start-page';
import { keepStart, loadStart } from '../start-files';
import { EventStream } from './events';
import { socketUrl } from './rpc';
import { watchSharedTablet } from './shared-tablet';
import { PageOwner } from '../page-owner';
import { SessionEnd } from '../session-end';

/** How long start() waits for the shared socket to leave auth_failed after asking it to reconnect. */
export const RECONNECT_WAIT_MS = 10_000;

/** How long a socket that looks alive has for an answer once the network is back: what the client gives the answer to its ping. */
export const PROBE_MS = 5000;

/** The live change of the person's appearance and language (AccountService.SetAppearance). */
export const APPEARANCE_CHANGED = 'schulkern.account.v1.AppearanceChanged';

/** The live change of the school's settings (SettingsService.SaveSchoolSettings, scope school, slice 1B.1). */
export const SETTINGS_CHANGED = 'schulkern.core.v1.SchoolSettingsChanged';

/** The live change of a template of the year reports: it can name care staff (slice 6B.7). */
const YEAR_REPORT_TEMPLATE = 'schulkern.learning.v1.YearReportTemplateChanged';
/** The name of the *Modulform Blockzeit* may have changed (feature epochs). */
const EPOCH_NAMES = 'schulkern.epochs.v1.TimetableSettingsChanged';

/** The live change of the school theme (SettingsService.SetTheme, scope school, slice 5A.1). */
export const THEME_CHANGED = 'schulkern.core.v1.SchoolThemeChanged';

/**
 * Who is signed in, as the server says over the socket (SessionService.WhoAmI): name, roles,
 * features, today on the server's clock, appearance. The shell builds its menus from it. Provided
 * with the signed-in shell's routes, next to the RPC client.
 */
@Injectable()
export class SessionStore {
  private readonly client = inject(NG_GO_RPC_CLIENT);
  private readonly transport = this.client.createTransport();
  /** The same client where the tabs share it: it knows which of them holds the socket. */
  private readonly tabs = inject(MultiTabRpcClient, { optional: true });
  private readonly document = inject(DOCUMENT);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  private readonly location = this.document.location;
  private readonly school = inject(School);
  private readonly appearance = inject(Appearance);
  private readonly i18n = inject(I18n);

  /** The connection state of the shared socket (connecting, connected, reconnecting, auth_failed …). */
  readonly connection = injectConnection(this.client);
  /**
   * False from the moment the device says that it has no network, long before the client gives its silent socket up, until the socket has
   * answered again or a new one is opened.
   */
  private readonly reached = signal(true);
  private looks = 0;
  /** The navigation in which WhoAmI has answered last. */
  private asked: number | undefined;
  /** The connection is gone: what the page shows is what it last heard, and what it sends waits. */
  readonly lost = computed(() => !this.reached() || this.client.connectionState() === ConnectionState.Reconnecting);
  /** Whether a call goes out now; while it is false it would wait and go out later. */
  readonly connected = computed(() => this.reached() && this.client.connectionState() === ConnectionState.Connected);
  /** The answer of WhoAmI; null until it arrived. */
  readonly me = signal<WhoAmIResponse | null>(null);
  /** The role whose view is shown, for a person with several (the role switcher). */
  private readonly chosen = signal<Role | null>(null);

  readonly roles = computed(() => this.me()?.roles ?? []);
  /** The features enabled on the server (SCHULKERN_FEATURES); their routes load lazily (features.ts). */
  readonly features = computed(() => this.me()?.features ?? []);
  /** She writes in year reports (slice 6B.7): a teacher, or care staff whom a template names. */
  readonly yearReports = computed(() => this.me()?.yearReports === true);
  /** She makes, reads or has week plans (issue 518). */
  readonly weekPlans = computed(() => this.me()?.weekPlans === true);
  /** She, or a child whose level shows them to her, has chores (issue 520). */
  readonly chores = computed(() => this.me()?.chores === true);
  readonly view = computed(() => {
    const chosen = this.chosen();
    return chosen !== null && this.roles().includes(chosen) ? chosen : firstView(this.roles());
  });
  readonly name = computed(() => {
    const me = this.me();
    return me ? `${me.firstName} ${me.lastName}` : '';
  });

  /** Set for a person on a shared tablet: signing her out loads the page anew. */
  private readonly leaveTablet = watchSharedTablet();
  private readonly sessionEnd = inject(SessionEnd);
  private readonly owner = inject(PageOwner);
  /** The server took the browser for nobody; false when WhoAmI just did not answer. */
  readonly refused = () => this.client.connectionState() === ConnectionState.AuthFailed;

  constructor() {
    // A revoked session (1008) or a refused ticket: every tab leaves for the login page (the demo
    // start page on a demo instance).
    const failures = this.client.authFailure$.subscribe(() => {
      // What waits stays for a person, who may sign in again here (a role that changed during an alarm), never for a tablet that was revoked.
      const reason = this.me()?.device ? 'left' : 'ended';
      // A paired tablet that was revoked shows a new code (UJ-11.S6).
      // The login page is the one that says what waits.
      const demo = this.school.testing()?.demo && this.sessionEnd.waiting() === 0;
      const start = this.me()?.device ? '/device?ended=1' : demo ? '/demo' : '/login';
      this.me.set(null);
      this.appearance.release();
      setOwnGradeLabels([]);
      void this.sessionEnd.end(reason);
      // The login page says why she is there, unless she signed out herself (UJ-11.E4).
      const ended = !this.auth.signingOut;
      this.auth.signingOut = false;
      if (this.leaveTablet) this.leaveTablet();
      else void this.router.navigateByUrl(start, { state: { ended } });
    });
    // The person changed her appearance or language on another device (or in another tab): this one
    // follows live (UJ-11.S8, S13).
    // After a gap the stream cannot replay, WhoAmI tells the current choice.
    const stream = inject(EventStream, { optional: true });
    const changes = stream?.of(APPEARANCE_CHANGED).subscribe((event) => {
      const change = AppearanceChanged.decode(event.payload);
      void this.appearance.adopt(fromWire(change.appearance, change.locale), event.rowVersion);
    });
    // The school was renamed: the header of every open client follows live (UJ-17.S19).
    const school = stream?.of(SETTINGS_CHANGED).subscribe((event) => {
      const settings = SchoolSettingsChanged.decode(event.payload).settings;
      if (settings?.school) this.school.apply(settings.school);
      this.school.applyLanguages(settings?.languages?.offered, settings?.languages?.defaultLanguage);
      // The own grade labels follow live (UJ-17.S74).
      if (settings) setOwnGradeLabels(settings.gradeLabels);
      if (settings) this.i18n.setRoleNames(settings.roleNames);
    });
    // The school theme changed: every open client restyles live (UJ-11.S7).
    const theme = stream?.of(THEME_CHANGED).subscribe((event) => {
      this.school.applyTheme(Number(event.rowVersion), SchoolThemeChanged.decode(event.payload).hasLogo);
    });
    const snapshots = stream?.snapshots.subscribe(() => {
      void this.refresh();
      void this.school.load();
    });
    // A child of hers was linked or unlinked: she may have the view of a guardian now, or none any more.
    const kids = stream?.of(CHILDREN_CHANGED).subscribe(() => void this.refresh());
    const kindNames = stream?.of(EPOCH_NAMES).subscribe(() => void this.refresh());
    // A template of the year reports names care staff, or does not any more: *Berichte* in the menu.
    const named = stream?.of(YEAR_REPORT_TEMPLATE).subscribe(() => {
      if (this.view() === Role.ROLE_CARE_STAFF) void this.refresh();
    });
    // The device has its network back, or wakes from standby: a socket that is being restored does not wait for its next attempt, which can be
    // half a minute away, and one that looks alive has to prove it.
    const document = this.document;
    const view = document.defaultView;
    const offline = () => this.reached.set(false);
    const online = () => void this.look();
    const visible = () => {
      if (document.visibilityState === 'visible') void this.look();
    };
    this.reached.set(view?.navigator.onLine !== false);
    // A new connection is one, whatever the device says.
    let before = this.client.connectionState();
    const states = this.client.connectionState$.subscribe((state) => {
      if (state === ConnectionState.Connected && before !== state) this.reached.set(true);
      before = state;
    });
    view?.addEventListener('offline', offline);
    view?.addEventListener('online', online);
    document.addEventListener('visibilitychange', visible);
    inject(DestroyRef).onDestroy(() => {
      view?.removeEventListener('offline', offline);
      view?.removeEventListener('online', online);
      document.removeEventListener('visibilitychange', visible);
      this.looks++;
      states.unsubscribe();
      failures.unsubscribe();
      changes?.unsubscribe();
      school?.unsubscribe();
      theme?.unsubscribe();
      snapshots?.unsubscribe();
      kids?.unsubscribe();
      kindNames?.unsubscribe();
      named?.unsubscribe();
    });
  }

  /**
   * Looks after the connection. A socket that answers is kept, with every call that is on its way, and beats what the device says about its
   * network. One that says nothing is opened anew; a tab that does not hold it asks the one that does. While it is being restored only the
   * tab that holds it hurries: another one may wake up late, with an old picture of a socket that is long in use again.
   */
  private async look(): Promise<void> {
    const look = ++this.looks;
    const connected = this.client.connectionState() === ConnectionState.Connected;
    const answered = connected && (await this.answers());
    if (look !== this.looks) return; // the network went or came again meanwhile
    if (answered) return this.reached.set(true);
    const role = this.tabs?.role();
    const state = this.client.connectionState();
    if (state === ConnectionState.Connected) {
      this.reached.set(false);
      this.client.reconnect();
    } else if (state === ConnectionState.Reconnecting && role !== 'follower' && role !== 'pending') {
      this.client.reconnect();
    }
  }

  /** False when nothing comes back over the socket in the time the client gives its own ping. A refusal is an answer too. */
  private answers(): Promise<boolean> {
    const session = SessionServiceDefinition;
    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        call.unsubscribe();
        resolve(false);
      }, PROBE_MS);
      const heard = () => {
        clearTimeout(timer);
        resolve(true);
      };
      const call = this.transport.request(session, session.methods.whoAmI, {}).subscribe({ next: heard, error: heard });
    });
  }

  /**
   * Switches to the view of another of the person's roles: which menus and pages this tab shows, never what the server
   * allows. The tab keeps it over a reload.
   */
  choose(role: Role): void {
    this.chosen.set(role);
    keepView(this.me()?.userId ?? '', role);
    keepStart(startFiles(role, this.features()));
  }

  /** Asks WhoAmI again: who she is now, with the appearance it reports, if newer than the one held. */
  async refresh(): Promise<void> {
    try {
      const me = await firstValueFrom(
        this.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
      if (this.owner.signOutDue || this.sessionEnd.ended) return;
      await this.owner.mine(me.userId);
      await this.appearance.adopt(fromWire(me.appearance, me.locale), me.appearanceVersion);
      setOwnGradeLabels(me.gradeLabels);
      this.i18n.setRoleNames(me.roleNames);
      this.i18n.setStudyTimeName(me.studyTimeName);
      const view = this.view();
      const roles = this.roles();
      this.me.set(me);
      if (roles.length === me.roles.length && roles.every((r) => me.roles.includes(r))) return;
      // The socket still has the roles of its ticket: a new one brings those of today. A view that is gone leaves its page.
      this.client.reconnect();
      if (view !== this.view()) await this.router.navigateByUrl('/', { onSameUrlNavigation: 'reload' });
    } catch (error) {
      console.warn('WhoAmI did not answer', error);
    }
  }

  /** Asks who is signed in, unless a guard of the same navigation has just done it: one question less before the first page. */
  async ready(): Promise<boolean> {
    const navigation = this.router.currentNavigation()?.id;
    return (navigation !== undefined && navigation === this.asked && this.me() !== null) || this.start();
  }

  /**
   * Opens the socket (also the way out of auth_failed after a new sign-in) and asks WhoAmI.
   * Resolves false when the server does not answer with a session. For another person than before it loads the page anew and never resolves.
   */
  async start(): Promise<boolean> {
    const over = this.sessionEnd.ended;
    const state = this.client.connectionState();
    if (
      state !== ConnectionState.Connected &&
      state !== ConnectionState.Connecting &&
      state !== ConnectionState.Reconnecting
    ) {
      this.client.connect(socketUrl(this.location));
    }
    let me = await this.whoAmI();
    if (me === null && this.client.connectionState() === ConnectionState.AuthFailed) {
      // A tab that follows another tab's socket after a new sign-in: that socket failed with the
      // session before (another tab took over the leadership and found no session), and stays in
      // auth_failed until asked. Ask once, wait until it left auth_failed, and ask WhoAmI again.
      // A leader that never answers (gone without a word) leaves the tab on auth_failed: after
      // RECONNECT_WAIT_MS it gives up, and the shell sends it to the login page.
      this.client.reconnect();
      // A plain timer is enough for one wait; it is stopped as soon as the state moved.
      let timeout: ReturnType<typeof setTimeout> | undefined;
      const moved = await Promise.race([
        firstValueFrom(
          this.client.connectionState$.pipe(
            filter((s) => s !== ConnectionState.AuthFailed),
            map(() => true),
          ),
        ),
        new Promise<boolean>((resolve) => (timeout = setTimeout(() => resolve(false), RECONNECT_WAIT_MS))),
      ]);
      clearTimeout(timeout);
      me = moved ? await this.whoAmI() : null;
    }
    if (me === null) {
      this.me.set(null);
      setOwnGradeLabels([]);
      return false;
    }
    // She signed out while the question was on its way: the answer is about a session that is over.
    if (this.owner.signOutDue || (this.sessionEnd.ended && !over)) return false;
    // Another person in the same tab: her page is loaded anew, so nothing the one before her typed, read or asked for is left in it.
    await this.owner.mine(me.userId);
    this.owner.claim(me.userId);
    this.auth.signingOut = false;
    // The person's appearance and language apply before the shell renders; WhoAmI is the
    // authority at the start, whoever was signed in on this device before.
    this.appearance.release();
    await this.appearance.adopt(fromWire(me.appearance, me.locale), me.appearanceVersion);
    setOwnGradeLabels(me.gradeLabels);
    this.i18n.setRoleNames(me.roleNames);
    this.i18n.setStudyTimeName(me.studyTimeName);
    this.chosen.set(keptView(me.userId));
    this.me.set(me);
    const navigation = this.router.currentNavigation();
    this.asked = navigation?.id;
    // The next page load begins with the files of her start page; this one asks for them now.
    const start = me.device ? null : startFiles(this.view(), me.features);
    keepStart(start);
    if (start && navigation?.extractedUrl.toString() === '/') loadStart(start, this.i18n.locale());
    return true;
  }

  /** WhoAmI over the shared socket; null when it does not answer. */
  private async whoAmI(): Promise<WhoAmIResponse | null> {
    try {
      return await firstValueFrom(
        this.transport.request(SessionServiceDefinition, SessionServiceDefinition.methods.whoAmI, {}),
      );
    } catch (error) {
      console.warn('WhoAmI did not answer', error);
      return null;
    }
  }
}

/** The view a person starts in: her work at the school first, then her own children or her own plan. */
export function firstView(roles: readonly Role[]): Role {
  return roles.find((r) => r !== Role.ROLE_GUARDIAN && r !== Role.ROLE_STUDENT_OS) ?? roles[0] ?? Role.ROLE_UNSPECIFIED;
}

/** The live event of a guardian's children (scope user:<id>): a link was made, changed or removed. */
const CHILDREN_CHANGED = 'schulkern.core.v1.ChildrenChanged';

/** Where a tab keeps the view its person chose, by her account: another person on this device starts in her own. */
const VIEW_KEY = 'schulkern.view';

function keepView(userId: string, role: Role): void {
  try {
    sessionStorage.setItem(VIEW_KEY, `${userId}:${role}`);
  } catch {
    // Without storage the view lasts until the page is loaded again.
  }
}

function keptView(userId: string): Role | null {
  try {
    const [who, role] = (sessionStorage.getItem(VIEW_KEY) ?? '').split(':');
    return who === userId && role ? (Number(role) as Role) : null;
  } catch {
    return null;
  }
}
