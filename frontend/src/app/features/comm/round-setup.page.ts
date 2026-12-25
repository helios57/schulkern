import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ConferenceDate,
  ConferenceGroup,
  ConferencePlan,
  ConferenceRound,
  ListConferencePlansResponse,
} from '../../../gen/schulkern/comm/v1/conference_rounds';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { LANGUAGES, checked, numericDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import {
  GroupDraft,
  RoundDraft,
  daysBefore,
  newGroup,
  planDraft,
  readDraft,
  roundDraft,
  roundFrom,
  wholeNumber,
  workOut,
} from './round-draft';
import { roundRefusal } from './round-labels';
import { RoundsApi } from './rounds.api';

/**
 * *Runden und Vorlagen* (board ConferenceRounds, the setup; UJ-04.S90): the templates of the school, one set of times and rules per level and
 * site, and the rounds made from them. The office alone.
 */
@Component({
  selector: 'sk-round-setup-page',
  imports: [Button, Chip, DateDots, Field, Icon, Input, LeaveQuestion, RouterLink],
  providers: [Leave],
  templateUrl: './round-setup.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RoundSetupPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RoundsApi);
  private readonly session = inject(SessionStore);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly day = numericDate;
  protected readonly LANGUAGES = LANGUAGES;

  protected readonly data = signal<ListConferencePlansResponse | undefined>(undefined);
  protected readonly rounds = signal<readonly ConferenceRound[]>([]);
  protected readonly draft = signal<RoundDraft | undefined>(undefined);
  /** The form as it was opened: as long as the draft is still this one, nothing is lost with it. */
  private readonly opened = signal<RoundDraft | undefined>(undefined);
  /** The fields of *Zeiten berechnen*, by group. */
  protected readonly sums = signal<Record<number, { first: string; pause: string; count: string }>>({});
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly note = signal('');

  protected readonly title = computed(() => {
    const d = this.draft();
    if (!d) return '';
    const plan = d.id ? 'rounds.plans.edit' : 'rounds.plans.new';
    return this.i18n.t(d.what === 'plan' ? plan : d.id ? 'rounds.rounds.edit' : 'rounds.rounds.new');
  });

  constructor() {
    inject(DestroyRef).onDestroy(
      this.leave.watch({ dirty: () => this.draft() !== this.opened(), discard: () => this.close() }),
    );
    let latest = 0;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() => void this.load(() => call === latest));
    });
  }

  private async load(current: () => boolean = () => true): Promise<void> {
    try {
      const [plans, list] = await Promise.all([this.api.plans(), this.api.rounds(this.session.view())]);
      if (!current()) return;
      this.data.set(plans);
      this.rounds.set(list.rounds);
      this.failed.set(false);
    } catch (error) {
      console.warn('the templates did not load', error);
      if (current()) this.failed.set(true);
    }
  }

  /** The text of the program that holds while the school has none of its own, by language and rule. */
  protected builtin(g: GroupDraft, language: number): string {
    return this.data()?.defaultTexts[language * 3 + (g.forAll ? 0 : 2)] ?? '';
  }

  protected newPlan(): void {
    this.show(planDraft());
  }

  protected editPlan(p: ConferencePlan): void {
    this.show(planDraft(p));
  }

  protected use(p: ConferencePlan): void {
    this.show(roundFrom(p));
  }

  protected editRound(r: ConferenceRound): void {
    this.show(roundDraft(r));
  }

  private show(d: RoundDraft | undefined): void {
    this.draft.set(d);
    this.opened.set(d);
    this.sums.set({});
    this.error.set('');
    this.note.set('');
  }

  protected close(): void {
    this.show(undefined);
  }

  protected async back(): Promise<void> {
    if (await this.leave.mayLeave()) this.close();
  }

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  protected name(name: string): void {
    this.draft.update((d) => d && { ...d, name });
  }

  protected set(at: number, change: Partial<GroupDraft>): void {
    this.draft.update((d) => d && { ...d, groups: d.groups.map((g, i) => (i === at ? { ...g, ...change } : g)) });
  }

  /** Another date brings its deadline along: so many days before as the template says. */
  protected pickDate(at: number, id: string): void {
    const date = this.data()!.dates.find((d) => d.dateId === id);
    const days = wholeNumber(this.draft()!.groups[at]!.deadlineDays);
    this.set(at, {
      dateId: id,
      ...(date?.day && days > 0 ? { deadline: numericDate(daysBefore(date.day, days)) } : {}),
    });
  }

  protected text(at: number, language: number, text: string): void {
    const texts = this.draft()!.groups[at]!.texts.map((t, i) => (i === language ? text : t));
    this.set(at, { texts });
  }

  protected add(): void {
    this.draft.update((d) => d && { ...d, groups: [...d.groups, newGroup()] });
  }

  protected remove(at: number): void {
    this.draft.update((d) => d && { ...d, groups: d.groups.filter((_, i) => i !== at) });
    this.sums.set({});
  }

  protected sum(at: number): { first: string; pause: string; count: string } {
    return this.sums()[at] ?? { first: '08:00', pause: '5', count: '12' };
  }

  protected setSum(at: number, change: Partial<{ first: string; pause: string; count: string }>): void {
    this.sums.update((s) => ({ ...s, [at]: { ...this.sum(at), ...change } }));
  }

  protected work(at: number): void {
    const s = this.sum(at);
    const minutes = wholeNumber(this.draft()!.groups[at]!.minutes);
    const starts = workOut(s.first, minutes, wholeNumber(s.pause), wholeNumber(s.count));
    this.error.set(starts ? '' : this.i18n.t('rounds.error.starts'));
    if (starts) this.set(at, { starts });
  }

  protected groupName(g: Pick<GroupDraft, 'levelId' | 'siteId'>): string {
    const d = this.data();
    const names = [d?.levels.find((l) => l.id === g.levelId)?.name, d?.sites.find((s) => s.id === g.siteId)?.name];
    return names.filter((n) => n).join(' · ') || this.i18n.t('rounds.groups.all');
  }

  protected planLine(p: ConferencePlan): string {
    return p.groups.map((g) => this.groupName(g)).join(', ');
  }

  protected roundLine(r: ConferenceRound): string {
    return r.groups.map((g) => `${g.name || this.i18n.t('rounds.groups.all')}: ${numericDate(g.day)}`).join(', ');
  }

  protected dateText(d: ConferenceDate): string {
    return [numericDate(d.day), d.title, d.places].filter((t) => t).join(' · ');
  }

  protected known(id: string): boolean {
    return !id || !!this.data()?.dates.some((d) => d.dateId === id);
  }

  protected save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft()!;
    const { groups, error } = readDraft(d);
    if (error) {
      this.error.set(this.i18n.t(error));
      return Promise.resolve();
    }
    return this.send(async () => {
      if (d.what === 'plan') return this.savePlan(d, groups);
      const round = { roundId: d.id, version: d.version, name: d.name.trim(), open: d.open, groups };
      const { kept } = await this.api.saveRound(round);
      this.close();
      this.note.set(this.i18n.t(kept > 0 ? 'rounds.rounds.kept' : 'rounds.saved', { n: kept }));
    });
  }

  private async savePlan(d: RoundDraft, groups: ConferenceGroup[]): Promise<void> {
    const settings = groups.map((g) => g.settings!);
    await this.api.savePlan({ planId: d.id, version: d.version, name: d.name.trim(), groups: settings });
    this.close();
    this.note.set(this.i18n.t('rounds.saved'));
  }

  protected discard(): Promise<void> {
    const d = this.draft()!;
    return this.send(async () => {
      if (d.what === 'plan') await this.api.removePlan(d.id, d.version);
      else await this.api.removeRound(d.id, d.version);
      this.close();
    });
  }

  private async send(call: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await call();
      await this.load();
    } catch (error) {
      this.error.set(roundRefusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
