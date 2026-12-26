import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { ListSchoolDatesResponse, SchoolPlace } from '../../../gen/schulkern/core/v1/dates';
import {
  KeptYearPart,
  YearPart,
  YearPartAudience,
  YearPartChange,
  YearPartFeedback,
} from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { checked, numericDate, parseDate, value, zurichDateTime } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { SaveNote } from '../settings/save-note';
import { StaleSave } from '../settings/stale';
import { DatesApi } from './dates.api';
import { YearPartApi } from './parts.api';
import { PlacePicker } from './place-picker';
import { StaffPicker } from './staff-picker';
import { CHILD_PARTS, PartText, partLine, partText } from './part-texts';
import { MAX_LINE, holdsFor, order } from './words';

/** The form of the release. */
interface Form {
  readonly audience: YearPartAudience;
  readonly places: readonly SchoolPlace[];
  readonly userIds: readonly string[];
  readonly deadline: string;
  readonly finish: boolean;
}

/**
 * *Termine fürs Team*, *Coaches fürs Team* and *Klassen fürs Team* (board DatesPreview; REQ-CUST-GOV-079, -080, -085; UJ-07.S37 to S44): the school admin
 * gives a part of the next school year to the team before the year is released, tells it the collected changes when it suits her, and reads who has
 * confirmed and what came back. The address says which part; without one it is the dates.
 */
@Component({
  selector: 'sk-part-page',
  imports: [
    BackLink,
    Button,
    Chip,
    DateDots,
    Field,
    Icon,
    Input,
    LeaveQuestion,
    PeopleSearch,
    PlacePicker,
    RouterLink,
    SaveNote,
    StaffPicker,
  ],
  providers: [Leave, YearPartApi],
  templateUrl: './part.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PartPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(YearPartApi);
  private readonly dates = inject(DatesApi);
  private readonly session = inject(SessionStore);
  private readonly leave = inject(Leave);
  private readonly address = inject(ActivatedRoute).snapshot;
  protected readonly yearId = this.address.queryParamMap.get('year') ?? '';
  protected readonly part: YearPart =
    CHILD_PARTS[this.address.paramMap.get('part') as keyof typeof CHILD_PARTS] ?? YearPart.YEAR_PART_DATES;
  protected readonly ofDates = this.part === YearPart.YEAR_PART_DATES;
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly day = numericDate;
  protected readonly at = zurichDateTime;
  protected readonly maxLine = MAX_LINE;
  protected readonly audiences: readonly { id: YearPartAudience; key: I18nKey; e2e: string }[] = [
    { id: YearPartAudience.YEAR_PART_AUDIENCE_TEAM, key: 'dates.preview.team', e2e: 'preview.team' },
    { id: YearPartAudience.YEAR_PART_AUDIENCE_PLACES, key: 'dates.preview.places', e2e: 'preview.places' },
    { id: YearPartAudience.YEAR_PART_AUDIENCE_PERSONS, key: 'dates.preview.persons', e2e: 'preview.persons' },
  ];

  protected readonly state = signal<ListSchoolDatesResponse | null>(null);
  protected readonly kept = signal<KeptYearPart | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly form = signal<Form | undefined>(undefined);
  private opened = '';
  /** The version the form was opened with. */
  private version = 0n;
  protected readonly tried = signal(false);
  /** The lines of the notice as she changed them, by the state of the change. */
  protected readonly lines = signal<Readonly<Record<string, string>>>({});
  protected readonly message = signal('');
  protected readonly taking = signal(false);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  private readonly problem = signal('');
  protected readonly stale = new StaleSave();
  protected readonly notSaved = computed(() => {
    const stale = this.stale.text();
    return stale ? this.i18n.t(stale) : this.problem();
  });

  /** Who can have the part: whoever reads such a list of a year that runs. */
  protected readonly staff = computed(() => {
    const may = new Map(this.kept()?.eligible.map((p) => [p.userId, p.places]));
    return (this.state()?.staff ?? []).flatMap((p) => {
      const works = may.get(p.userId);
      return works ? [{ ...p, works }] : [];
    });
  });
  protected readonly year = computed(() => this.state()?.years.find((y) => y.id === this.yearId));
  protected readonly placesMode = computed(() => this.form()?.audience === YearPartAudience.YEAR_PART_AUDIENCE_PLACES);
  protected readonly personsMode = computed(
    () => this.form()?.audience === YearPartAudience.YEAR_PART_AUDIENCE_PERSONS,
  );
  /** Who has the dates with what the form says, by name. */
  protected readonly names = computed(() => {
    const [f, staff] = [this.form(), this.staff()];
    if (!f) return [];
    const has = (p: (typeof staff)[number]) =>
      this.personsMode()
        ? f.userIds.includes(p.userId)
        : !this.placesMode() || (p.works.length > 0 && f.places.some((x) => holdsFor(p.works, x)));
    return staff.filter(has).map((p) => p.name);
  });
  protected readonly noOne = computed(
    () =>
      (this.placesMode() && this.form()!.places.length === 0) ||
      (this.personsMode() && this.form()!.userIds.length === 0),
  );
  protected readonly badDeadline = computed(() => {
    const text = this.form()?.deadline.trim();
    const held = this.kept()?.deadline;
    if (!text || (held && text === numericDate(held))) return false;
    const day = parseDate(text);
    return !day || order(day) < order(this.session.me()?.today);
  });
  protected readonly search = new ListSearch();
  private readonly found = computed(() => this.search.find(this.kept()?.readers ?? [], (r) => [r.name]));
  protected readonly open = computed(() => this.found().filter((r) => r.open || r.changed > 0));
  protected readonly done = computed(() => this.found().filter((r) => !r.open && r.changed === 0));
  protected readonly confirmed = computed(
    () => this.kept()?.readers.filter((r) => !r.open && r.changed === 0).length ?? 0,
  );

  constructor() {
    this.api.part = this.part;
    this.leave.watch({
      dirty: () => JSON.stringify(this.form()) !== this.opened && this.form() !== undefined,
      discard: () => this.form.set(undefined),
    });
    this.leave.watch({
      dirty: () => this.message().trim() !== '' || Object.keys(this.lines()).length > 0,
      discard: () => this.clearNews(),
    });
    effect(() => {
      this.dates.changes();
      this.api.changes();
      untracked(() => void this.load().catch(() => this.failed.set(true)));
    });
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  private latest = 0;
  private async load(): Promise<void> {
    const call = ++this.latest;
    const [state, answer] = await Promise.all([this.dates.list(this.yearId), this.api.get(this.yearId)]);
    if (call !== this.latest) return;
    this.state.set(state);
    this.kept.set(answer.kept);
    this.failed.set(false);
    if (!answer.kept?.released && !this.form() && this.year()?.inPreparation) this.fill();
  }

  protected edit(): void {
    this.quiet();
    this.fill();
  }

  /** Opens the form with what holds; for the first release with the whole team. What was said about the last click stays. */
  private fill(): void {
    const k = this.kept();
    const form: Form = {
      audience: k?.audience || YearPartAudience.YEAR_PART_AUDIENCE_TEAM,
      places: k?.places ?? [],
      userIds: k?.userIds ?? [],
      deadline: k?.deadline ? numericDate(k.deadline) : '',
      finish: true,
    };
    this.tried.set(false);
    this.version = k?.rowVersion ?? 0n;
    this.opened = JSON.stringify(form);
    this.form.set(form);
  }

  protected set(change: Partial<Form>): void {
    this.form.update((f) => f && { ...f, ...change });
  }

  protected save(): Promise<void> | void {
    const f = this.form()!;
    this.tried.set(true);
    if (this.noOne() || this.badDeadline()) return;
    return this.act(async () => {
      const { told, finished } = await this.api.save({
        yearId: this.yearId,
        rowVersion: this.version,
        audience: f.audience,
        places: this.placesMode() ? [...f.places] : [],
        userIds: this.personsMode() ? [...f.userIds] : [],
        deadline: parseDate(f.deadline),
        finishDrafts: f.finish && (this.kept()?.finishable ?? 0) > 0,
      });
      // What she typed meanwhile stays, on what is saved now.
      if (this.form() === f) this.form.set(undefined);
      else this.version = (await this.api.get(this.yearId)).kept?.rowVersion ?? 0n;
      this.saved.set(
        [
          this.i18n.t('dates.preview.saved'),
          finished &&
            this.i18n.t(finished === 1 ? 'dates.preview.finished.one' : 'dates.preview.finished.many', { n: finished }),
          this.told(told),
        ]
          .filter(Boolean)
          .join(' '),
      );
    });
  }

  protected withdraw(): Promise<void> {
    return this.act(async () => {
      const told = await this.api.withdraw(this.yearId, this.kept()!.rowVersion);
      this.taking.set(false);
      this.saved.set([this.i18n.t('dates.preview.withdrawn'), this.told(told)].filter(Boolean).join(' '));
    });
  }

  protected text(text: PartText): I18nKey {
    return partText(this.part, text);
  }

  protected line(c: YearPartChange): string {
    return this.lines()[c.state] ?? partLine(this.i18n, this.part, c, this.state()!);
  }

  /** A line stays one line of the notice. */
  protected type(c: YearPartChange, text: string): void {
    this.lines.update((l) => ({ ...l, [c.state]: text.replace(/\s*\n\s*/g, ' ') }));
  }

  private clearNews(): void {
    this.lines.set({});
    this.message.set('');
  }

  /** A change whose line she emptied: it is said, because the change goes on waiting until it is told. */
  protected empty(c: YearPartChange): boolean {
    return !this.line(c).trim();
  }

  protected send(): Promise<void> | void {
    if (this.kept()!.changes.some((c) => this.empty(c))) return;
    return this.act(async () => {
      const lines = this.kept()!.changes.map((c) => ({ state: c.state, text: this.line(c).trim() }));
      const message = this.message();
      const told = await this.api.send(this.yearId, message, lines);
      // The lines are told; a message she typed on meanwhile stays.
      this.lines.set({});
      if (this.message() === message) this.message.set('');
      this.saved.set([this.i18n.t('dates.preview.sent'), this.told(told)].filter(Boolean).join(' '));
    });
  }

  protected settle(f: YearPartFeedback): Promise<void> {
    return this.act(() => this.api.settle(f.id, !f.settled));
  }

  private told(n: number): string {
    return n === 0 ? '' : this.i18n.t(n === 1 ? 'dates.told.one' : 'dates.told.many', { n });
  }

  protected quiet(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.clear();
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.quiet();
    try {
      await run();
      await this.load();
    } catch (error) {
      console.warn('the part was not changed', error);
      if (this.stale.refused(error)) return;
      const released =
        error instanceof GrpcError &&
        error.code === GrpcStatus.FAILED_PRECONDITION &&
        error.message === 'year_released';
      this.problem.set(this.i18n.t(released ? 'dates.preview.over' : 'dates.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  /** Reads what somebody else changed; an open form starts again from it, the typed lines of changes that are still there stay. */
  protected async reload(): Promise<void> {
    await this.stale.reload(() => this.load());
    if (!this.stale.is() && this.form()) this.edit();
  }
}
