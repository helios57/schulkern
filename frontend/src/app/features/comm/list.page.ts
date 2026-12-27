import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { map } from 'rxjs';
import {
  AnnouncementKind,
  AnnouncementRow,
  AnnouncementState,
  ListAnnouncementsResponse,
  RegistrationState,
} from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { WayBack } from '../../core/way-back';
import { numericDate, zurichDay } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { CONSENT, audienceName, kindName } from './labels';
import { PostTabs } from './post-tabs';

/** How many announcements a list shows more at a time. */
const PAGE = 50;

/**
 * *Mitteilungen der Schule* (board Announcements; UJ-04.S1): a family reads what reached its children, with *Zu erledigen* for the open
 * answers; whoever writes sees her own ones with their counters, drafts first, and those of others.
 */
@Component({
  selector: 'sk-announcements-page',
  imports: [Button, Chip, Icon, RouterLink, PostTabs],
  templateUrl: './list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AnnouncementsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly session = inject(SessionStore);

  protected readonly data = signal<ListAnnouncementsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** *Zu erledigen* lives in the address, so *back* keeps it. */
  protected readonly todoOnly = toSignal(this.route.queryParamMap.pipe(map((q) => q.has('todo'))), {
    initialValue: false,
  });
  /** Everything that waits for an answer, also what is not on the page any more. */
  protected readonly todo = computed(() => this.data()?.toDo ?? []);
  protected readonly received = computed(() => (this.todoOnly() ? this.todo() : (this.data()?.received ?? [])));
  protected readonly zurichDay = zurichDay;
  /** How many announcements each list holds; *Mehr laden* makes it longer. */
  private readonly limit = signal(PAGE);
  protected readonly loading = signal(false);

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('announcements.limit', this.limit);
    let latest = 0;
    effect(() => {
      this.api.changes();
      const [view, limit] = [this.session.view(), this.limit()];
      const call = ++latest;
      untracked(() =>
        this.api.list(view, limit).then(
          (data) => {
            if (call !== latest) return;
            this.data.set(data);
            this.failed.set(false);
            this.loading.set(false);
          },
          () => {
            if (call !== latest) return;
            this.failed.set(true);
            this.loading.set(false);
          },
        ),
      );
    });
  }

  protected more(): void {
    this.loading.set(true);
    this.limit.update((n) => n + PAGE);
  }

  protected show(todo: boolean): void {
    void this.router.navigate([], { queryParams: todo ? { todo: 1 } : {}, replaceUrl: true });
  }

  protected draft(r: AnnouncementRow): boolean {
    return r.state === AnnouncementState.ANNOUNCEMENT_STATE_DRAFT;
  }

  private consent(r: AnnouncementRow): boolean {
    return r.kind === AnnouncementKind.ANNOUNCEMENT_KIND_CONSENT;
  }

  protected cancelled(r: AnnouncementRow): boolean {
    return r.state === AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED;
  }

  /** "Anlass · Leo", or for staff "Anlass am 06.10.2026 · 3./4. Klasse". */
  protected meta(r: AnnouncementRow): string {
    const event = r.kind === AnnouncementKind.ANNOUNCEMENT_KIND_EVENT;
    if (r.children.length > 0)
      return `${kindName(this.i18n, r.kind)} · ${r.children.map((c) => c.firstName).join(', ')}`;
    const kind = event ? this.i18n.t('comm.list.eventOn', { day: numericDate(r.day) }) : kindName(this.i18n, r.kind);
    return `${kind} · ${audienceName(this.i18n, r.audience!.kind, r.audienceNames, r.authorName)}`;
  }

  protected when(r: AnnouncementRow): string {
    const day = zurichDay(r.at);
    return this.i18n.t(this.draft(r) ? 'comm.list.changedOn' : 'comm.list.publishedOn', { day });
  }

  protected due(r: AnnouncementRow): string {
    if (!r.toDo) return '';
    const asks = this.consent(r) || r.kind === AnnouncementKind.ANNOUNCEMENT_KIND_REQUEST;
    const key = asks ? 'comm.consents.open' : 'comm.list.due';
    return this.i18n.t(key, { day: numericDate(r.registerUntil) });
  }

  /** The answers the family gave: "Nora ist angemeldet". */
  protected answers(r: AnnouncementRow): { text: string; waits: boolean }[] {
    return r.children.flatMap((c): { text: string; waits: boolean }[] => {
      if (this.consent(r))
        return c.state === RegistrationState.REGISTRATION_STATE_OPEN
          ? []
          : [{ text: `${c.firstName}: ${this.i18n.t(CONSENT[c.state]!.key)}`, waits: false }];
      if (c.state === RegistrationState.REGISTRATION_STATE_REGISTERED)
        return [{ text: this.i18n.t('comm.list.registered', { name: c.firstName }), waits: false }];
      if (c.state === RegistrationState.REGISTRATION_STATE_REQUESTED)
        return [{ text: this.i18n.t('comm.list.requested', { name: c.firstName }), waits: true }];
      return [];
    });
  }

  /** "7 / 9 Kinder angemeldet" for an event with a registration, else "1 / 3 Haushalten gelesen". */
  protected counter(r: AnnouncementRow): string {
    if (this.consent(r)) return this.i18n.t('comm.consent.count', { n: r.registered, of: r.students });
    if (r.registerUntil) return this.i18n.t('comm.list.count', { n: r.registered, of: r.students });
    return this.i18n.t('comm.read.count', { n: r.householdsRead, of: r.households });
  }

  protected requests(n: number): string {
    return this.i18n.t(n === 1 ? 'comm.list.requests.one' : 'comm.list.requests.many', { n });
  }

  protected link(r: AnnouncementRow): string[] {
    return this.draft(r) ? ['/post/announcements', r.id, 'edit'] : ['/post/announcements', r.id];
  }
}
