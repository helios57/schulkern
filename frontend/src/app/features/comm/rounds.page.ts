import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import {
  ConferenceBlock,
  ConferenceRound,
  ConferenceRow,
  ConferenceStatus,
  ConferenceView,
  GetConferenceRoundResponse,
} from '../../../gen/schulkern/comm/v1/conference_rounds';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { numericDate, value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { parseTime } from './draft';
import { PostTabs } from './post-tabs';
import { RoundChild } from './round-child';
import { STATUSES, roundRefusal, rowGroups, statusKey, statusTone } from './round-labels';
import { RoundsApi } from './rounds.api';

const EVERYTHING: ConferenceView = {
  roundId: '',
  byPerson: false,
  siteId: '',
  levelId: '',
  userId: '',
  status: ConferenceStatus.CONFERENCE_STATUS_UNSPECIFIED,
};

/** The same conference: of the child, and with separate ones of the same parent. */
const same = (a: ConferenceRow, b: ConferenceRow) =>
  a.studentId === b.studentId && a.guardianNames.join() === b.guardianNames.join();

/**
 * The list of a round of conferences for the school (board ConferenceRounds; UJ-04.S91, S94, E92): by team or by person, narrowed by site, level,
 * person and status, which is kept for the next visit. Whoever is in a team blocks the times she is not there; the office opens the slots.
 */
@Component({
  selector: 'sk-rounds-page',
  imports: [Button, Chip, Field, Icon, Input, LeaveQuestion, PeopleSearch, PostTabs, RoundChild, RouterLink],
  providers: [Leave],
  templateUrl: './rounds.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RoundsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RoundsApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly day = numericDate;
  protected readonly statusKey = statusKey;
  protected readonly statusTone = statusTone;
  protected readonly STATUSES = STATUSES;

  /** The round of the address; empty for the one she looked at last, or the next one. */
  private readonly address = toSignal(inject(ActivatedRoute).paramMap);

  protected readonly care = computed(() => this.session.view() === Role.ROLE_CARE_STAFF);
  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly rounds = signal<readonly ConferenceRound[] | undefined>(undefined);
  protected readonly data = signal<GetConferenceRoundResponse | undefined>(undefined);
  protected readonly choice = signal<ConferenceView>(EVERYTHING);
  protected readonly failed = signal(false);
  protected readonly error = signal('');
  protected readonly note = signal('');
  protected readonly busy = signal(false);
  protected readonly opening = signal(false);
  protected readonly edited = signal<ConferenceRow | undefined>(undefined);
  /** The row of the open sheet is not in the list any more, for example because her parents come apart now. */
  protected readonly lost = signal(false);

  /** The time to block, as typed; the names of the children whose conference would end. */
  protected readonly who = signal('');
  protected readonly blockDay = signal(0);
  protected readonly from = signal('');
  protected readonly to = signal('');
  protected readonly hit = signal<readonly string[]>([]);

  protected readonly current = computed(() => {
    const all = this.rounds() ?? [];
    return all.find((r) => r.roundId === this.choice().roundId) ?? all[0];
  });
  protected readonly days = computed(() => {
    const out = new Map((this.data()?.round?.groups ?? []).map((g) => [numericDate(g.day), g.day]));
    return [...out].map(([name, date]) => ({ name, date }));
  });
  /** Everybody of the teams, by name. */
  protected readonly people = computed(() => {
    const out = new Map((this.data()?.rows ?? []).flatMap((r) => r.team.map((m) => [m.userId, m.name] as const)));
    return [...out].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
  });
  protected readonly levels = computed(() => this.there((r) => r.levelId, this.data()?.levels ?? []));
  protected readonly sites = computed(() => this.there((r) => r.siteId, this.data()?.sites ?? []));
  /** What was chosen as far as this round has it: another round can have other people and levels. */
  protected readonly narrowed = computed<ConferenceView>(() => {
    const c = this.choice();
    const known = (all: readonly { id: string }[], id: string) => (all.some((x) => x.id === id) ? id : '');
    return {
      ...c,
      siteId: known(this.sites(), c.siteId),
      levelId: known(this.levels(), c.levelId),
      userId: known(this.people(), c.userId),
    };
  });
  /** What the choice leaves, before the search. */
  protected readonly chosen = computed(() => {
    const c = this.narrowed();
    return (this.data()?.rows ?? []).filter(
      (r) =>
        (!c.siteId || r.siteId === c.siteId) &&
        (!c.levelId || r.levelId === c.levelId) &&
        (!c.userId || r.team.some((m) => m.userId === c.userId)) &&
        (!c.status || r.status === c.status),
    );
  });
  protected readonly search = new ListSearch();
  protected readonly shown = computed(() =>
    this.search.find(this.chosen(), (r) => [r.studentName, ...r.guardianNames]),
  );
  protected readonly groups = computed(() => rowGroups(this.shown(), this.choice().byPerson, this.narrowed().userId));
  private readonly invitable = computed(() => {
    const kids = new Map((this.data()?.rows ?? []).map((r) => [r.studentId, r]));
    return [...kids.values()].filter((r) => r.status !== ConferenceStatus.CONFERENCE_STATUS_NOT_INVITED);
  });
  protected readonly invited = computed(() => this.invitable().filter((r) => r.team.length > 0).length);
  protected readonly without = computed(() => this.invitable().length - this.invited());

  constructor() {
    let latest = 0;
    let opened: string | undefined;
    effect(() => {
      this.api.changes();
      const view = this.session.view();
      const address = this.address()?.get('id') ?? '';
      const picked = this.choice().roundId;
      const call = ++latest;
      const first = opened !== address;
      untracked(async () => {
        await this.load(view, first ? address : picked, first, () => call === latest);
        if (call === latest) opened = address;
      });
    });
  }

  private async load(view: Role, id: string, first: boolean, current: () => boolean): Promise<void> {
    try {
      const { rounds, kept } = await this.api.rounds(view);
      if (!current()) return;
      // The address names a round, else the one she looked at last, else the next one.
      const wanted = id || (first ? (kept?.roundId ?? '') : '');
      const round = rounds.find((r) => r.roundId === wanted) ?? rounds[0];
      const data = round && (await this.api.round(round.roundId, view));
      if (!current()) return;
      const before = this.data()?.round?.roundId;
      this.rounds.set(rounds);
      this.data.set(data);
      this.failed.set(false);
      if (first) this.choice.set({ ...(kept ?? EVERYTHING), roundId: round?.roundId ?? '' });
      const open = this.edited();
      // Her parents may come apart meanwhile, or the row is gone: what is typed in the sheet stays, and saving says what has changed.
      if (open) {
        const row = data?.rows.find((r) => same(r, open));
        this.lost.set(!row);
        this.edited.set(row ?? (round?.roundId === before ? open : undefined));
      }
    } catch (error) {
      console.warn('the rounds did not load', error);
      if (current()) this.failed.set(true);
    }
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private there<T extends { id: string }>(of: (r: ConferenceRow) => string, all: readonly T[]): readonly T[] {
    const ids = new Set((this.data()?.rows ?? []).map(of));
    return all.filter((x) => ids.has(x.id));
  }

  protected edit(row: ConferenceRow): void {
    this.lost.set(false);
    this.edited.set(row);
  }

  protected pick(change: Partial<ConferenceView>): void {
    const choice = { ...this.choice(), ...change };
    if (change.roundId !== undefined) {
      this.data.set(undefined);
      this.note.set('');
      this.error.set('');
    }
    this.choice.set(choice);
    this.api.keep(choice).catch((error: unknown) => console.warn('the choice was not kept', error));
  }

  protected when(r: ConferenceRow): string {
    return r.startsAt ? `${numericDate(r.day)}, ${r.startsAt}–${r.endsAt}` : '';
  }

  protected teamOf(r: ConferenceRow): string {
    return r.team.map((m) => m.name).join(', ');
  }

  protected blockText(b: ConferenceBlock): string {
    const name = this.people().find((p) => p.id === b.userId)?.name ?? '';
    return this.i18n.t('rounds.block.row', { name, day: numericDate(b.day), from: b.startsAt, to: b.endsAt });
  }

  protected open(): Promise<void> {
    const round = this.data()!.round!;
    return this.send(async () => {
      const n = await this.api.open(round.roundId, round.version);
      this.opening.set(false);
      this.note.set(this.i18n.t('rounds.open.done', { n }));
    });
  }

  protected block(accept: boolean): Promise<void> {
    const [startsAt, endsAt] = [parseTime(this.from()), parseTime(this.to())];
    if (!startsAt || !endsAt || startsAt >= endsAt) {
      this.error.set(this.i18n.t('rounds.error.times'));
      return Promise.resolve();
    }
    return this.send(async () => {
      const names = await this.api.block({
        roundId: this.data()!.round!.roundId,
        userId: this.who(),
        day: this.days()[this.blockDay()]?.date,
        startsAt,
        endsAt,
        accept,
      });
      this.hit.set(names);
      if (names.length > 0) return;
      this.from.set('');
      this.to.set('');
    });
  }

  protected free(b: ConferenceBlock): Promise<void> {
    return this.send(() => this.api.unblock(b.blockId));
  }

  protected pdf(): Promise<void> {
    const { byPerson, levelId, siteId, userId, status } = this.narrowed();
    const request = { roundId: this.data()!.round!.roundId, view: this.session.view() };
    return this.send(async () => {
      const search = this.search.printed(this.shown().map((r) => r.studentId));
      const file = await this.api.pdf({ ...request, byPerson, levelId, siteId, userId, status, search });
      saveFile(this.document, { ...file, contentType: 'application/pdf' });
    });
  }

  private async send(call: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.note.set('');
    try {
      await call();
    } catch (error) {
      this.error.set(roundRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
