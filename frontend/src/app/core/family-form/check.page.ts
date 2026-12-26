import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import {
  FamilyFormCheck,
  type FamilyFormGuardian,
  type FamilyFormOpen,
  type GetFamilyFormCheckResponse,
} from '../../../gen/schulkern/core/v1/family_form';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { BackLink } from '../back-link';
import { focusAfterRender } from '../focus';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { PeopleSearch } from '../lists/people-search';
import { PlaceChoice, PlaceFilter, shownChoice } from '../lists/place-filter';
import { ListSearch } from '../lists/search';
import { numericDate, parseDate, value, zurichDay } from '../people/labels';
import { saveFile } from '../save-file';
import { WayBack } from '../way-back';
import { FormApi, refused } from './form.api';

/** What the school admin types about the check. */
interface Draft {
  readonly check: FamilyFormCheck;
  readonly deadline: string;
  readonly remind: string;
  readonly entry: string;
  readonly touched: boolean;
  readonly key: string;
}

/** «7, 0» as days; undefined when it is something else. */
export function remindDays(typed: string): number[] | undefined {
  const parts = typed
    .split(/[,;\s]+/)
    .map((p) => p.trim())
    .filter(Boolean);
  const days = [...new Set(parts.map((p) => (/^\d{1,2}$/.test(p) ? Number(p) : -1)))];
  return days.length <= 5 && days.every((d) => d >= 0 && d <= 60) ? days : undefined;
}

/**
 * *Prüfung und Rücklauf* (boards FormCheck, FormCheckPhone; slice 9B.42; REQ-CUST-GOV-081, -082; UJ-17.S190 to S192, E190): the school admin starts the
 * yearly check with a deadline; the office sees who has not confirmed, reminds, prints the sheet and enters what came back on paper. Live.
 */
@Component({
  selector: 'sk-form-check',
  imports: [BackLink, Button, Chip, DateDots, Field, Icon, Input, LeaveQuestion, PeopleSearch, PlaceFilter, RouterLink],
  providers: [Leave],
  templateUrl: './check.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormCheckPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(FormApi);
  private readonly stepUp = inject(StepUp);
  private readonly leave = inject(Leave);
  private readonly document = inject(DOCUMENT);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly value = value;

  protected readonly data = signal<GetFamilyFormCheckResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly ending = signal(false);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly problem = signal('');
  protected readonly done = signal('');
  protected readonly told = signal('');
  protected readonly listProblem = signal('');
  protected readonly search = new ListSearch();
  protected readonly choice = signal<PlaceChoice>({ siteId: '', levelId: '' });
  private remindKey = { ids: '', key: '' };
  private latest = 0;

  protected readonly running = computed(() => !!this.data()?.check && !this.data()?.check?.endedAt);
  /** Where the check stands, line by line. */
  protected readonly lines = computed(() => {
    const data = this.data();
    const c = data?.check;
    if (!data) return [];
    if (!c) return [this.i18n.t('form.check.never')];
    const entry = this.i18n.t('form.check.entry', { n: c.entryDays });
    if (c.endedAt) return [this.i18n.t('form.check.ended', { date: zurichDay(c.endedAt) }), entry];
    const days = c.remindDays.map((n) =>
      n > 1 ? this.i18n.t('form.check.day.n', { n }) : this.i18n.t(n === 1 ? 'form.check.day.1' : 'form.check.day.0'),
    );
    return [
      this.i18n.t('form.check.running', { date: zurichDay(c.startedAt), name: c.startedByName }),
      days.length > 0
        ? this.i18n.t('form.check.reminds', { days: days.join(', ') })
        : this.i18n.t('form.check.reminds.none'),
      entry,
    ];
  });
  protected readonly head = computed(() => {
    const data = this.data();
    return data?.check && this.running()
      ? [
          this.i18n.t('form.check.until', { date: numericDate(data.check.deadline) }),
          this.i18n.t('form.check.count', { done: data.confirmed, all: data.asked }),
        ]
      : [];
  });

  protected readonly open = computed(() => this.data()?.open ?? []);
  private readonly here = computed(() => {
    const c = shownChoice(this.choice(), this.data()?.sites ?? [], this.data()?.levels ?? [], this.open());
    return this.open().filter((o) => (!c.siteId || o.siteId === c.siteId) && (!c.levelId || o.levelId === c.levelId));
  });
  protected readonly of = computed(() => this.here().length);
  protected readonly rows = computed(() =>
    this.search
      .find(this.here(), (o) => [o.firstName, o.lastName, o.className, ...o.guardians.map((g) => g.name)])
      .map((o) => ({
        child: o,
        name: `${o.firstName} ${o.lastName}`,
        meta: [
          o.className,
          this.i18n.t('form.open.until', { date: numericDate(o.deadline) }),
          o.remindedAt ? this.i18n.t('form.open.reminded', { date: zurichDay(o.remindedAt) }) : '',
        ]
          .filter(Boolean)
          .join(' · '),
      })),
  );

  protected readonly deadlineError = computed(() =>
    this.tried() && !parseDate(this.draft()?.deadline ?? '') ? this.i18n.t('form.check.deadline.wrong') : undefined,
  );
  protected readonly remindError = computed(() =>
    this.tried() && !remindDays(this.draft()?.remind ?? '') ? this.i18n.t('form.check.remind.wrong') : undefined,
  );
  protected readonly entryError = computed(() => {
    const n = /^\d{1,2}$/.test(this.draft()?.entry.trim() ?? '') ? Number(this.draft()!.entry) : 0;
    return this.tried() && (n < 1 || n > 90) ? this.i18n.t('form.check.entryDays.wrong') : undefined;
  });

  constructor() {
    const back = inject(WayBack);
    back.keep('search', this.search.text);
    back.keep('place', this.choice);
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({ dirty: () => this.draft()?.touched ?? false, discard: () => this.draft.set(undefined) });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.check();
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the check did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }

  /** Opens the form for a new check, filled in as the last one was, or for the one that runs. */
  protected edit(): void {
    const last = this.data()?.check;
    const now = this.running() ? last : undefined;
    this.say();
    this.ending.set(false);
    this.tried.set(false);
    this.draft.set({
      check: FamilyFormCheck.fromPartial({ id: now?.id ?? '', rowVersion: now?.rowVersion ?? 0n }),
      deadline: now ? numericDate(now.deadline) : '',
      remind: (last?.remindDays ?? [7, 0]).join(', '),
      entry: `${last?.entryDays ?? 14}`,
      touched: false,
      key: crypto.randomUUID(),
    });
    this.focus('[data-e2e="check.deadline"]');
  }

  protected type(change: Partial<Pick<Draft, 'deadline' | 'remind' | 'entry'>>): void {
    this.draft.update((d) => d && { ...d, ...change, touched: true, key: crypto.randomUUID() });
  }

  protected cancel(): void {
    this.draft.set(undefined);
    this.ending.set(false);
    this.say();
    this.focus('[data-e2e="check.edit"]');
  }

  protected askEnd(): void {
    this.say();
    this.ending.set(true);
    this.focus('[data-e2e="check.end.yes"]');
  }

  protected async save(): Promise<void> {
    const d = this.draft();
    if (!d || this.busy()) return;
    this.tried.set(true);
    if (this.deadlineError() || this.remindError() || this.entryError()) return;
    const check = {
      ...d.check,
      deadline: parseDate(d.deadline),
      remindDays: remindDays(d.remind)!,
      entryDays: Number(d.entry),
    };
    const out = await this.send(() => this.api.saveCheck(d.key, check, false));
    if (!out) return;
    // What was typed while it was being saved stays in the form.
    if (this.draft()?.key === d.key) this.draft.set(undefined);
    this.tried.set(false);
    const n = out.guardians;
    if (!d.check.id) this.done.set(this.i18n.t('form.check.started', { n }));
    else this.done.set(n > 0 ? this.i18n.t('form.check.saved.told', { n }) : this.i18n.t('form.check.saved'));
    await this.load();
  }

  protected async end(): Promise<void> {
    const check = this.data()?.check;
    if (!check || this.busy()) return;
    if (!(await this.send(() => this.api.saveCheck(crypto.randomUUID(), check, true)))) return;
    this.ending.set(false);
    this.done.set(this.i18n.t('form.check.over'));
    await this.load();
  }

  private async send<T>(command: () => Promise<T>): Promise<T | undefined> {
    this.busy.set(true);
    this.say();
    try {
      return await command();
    } catch (error) {
      console.warn('the check was not saved', error);
      if (refused(error, GrpcStatus.INVALID_ARGUMENT, 'deadline'))
        this.problem.set(this.i18n.t('form.check.deadline.wrong'));
      else if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'open')) {
        await this.load();
        this.problem.set(this.i18n.t('form.check.already'));
      } else if (refused(error, GrpcStatus.ABORTED) || refused(error, GrpcStatus.NOT_FOUND)) {
        await this.load();
        const now = this.data()?.check;
        // What she typed stays and goes over what somebody else saved, once she has seen it.
        this.draft.update(
          (d) => d && now && { ...d, check: { ...d.check, id: now.endedAt ? '' : now.id, rowVersion: now.rowVersion } },
        );
        this.ending.set(false);
        this.problem.set(this.i18n.t('form.check.stale'));
      } else this.problem.set(this.i18n.t('form.check.failed'));
      return undefined;
    } finally {
      this.busy.set(false);
    }
  }

  /** Reminds the families of these children: one, or everybody the list shows. */
  protected async remind(children: readonly FamilyFormOpen[]): Promise<void> {
    if (this.busy() || children.length === 0) return;
    const ids = children.map((c) => c.studentId);
    if (this.remindKey.ids !== ids.join()) this.remindKey = { ids: ids.join(), key: crypto.randomUUID() };
    this.busy.set(true);
    this.told.set('');
    this.listProblem.set('');
    try {
      const out = await this.api.remind(this.remindKey.key, ids);
      this.remindKey = { ids: '', key: '' };
      const say = (n: number, one: 'form.open.reminded.one' | 'form.open.unreached.one') =>
        n === 0
          ? ''
          : n === 1
            ? this.i18n.t(one)
            : this.i18n.t(one === 'form.open.reminded.one' ? 'form.open.reminded.done' : 'form.open.unreached', { n });
      this.told.set(
        [say(out.children, 'form.open.reminded.one'), say(out.unreached, 'form.open.unreached.one')]
          .filter(Boolean)
          .join(' '),
      );
      await this.load();
    } catch (error) {
      console.warn('nobody was reminded', error);
      this.listProblem.set(this.i18n.t('form.check.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected all(): FamilyFormOpen[] {
    return this.rows().map((r) => r.child);
  }

  protected async print(child: FamilyFormOpen, guardian: FamilyFormGuardian): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.listProblem.set('');
    try {
      const paper = () => this.api.paper(child.studentId, guardian.userId);
      saveFile(this.document, await this.stepUp.run(paper, 'form.open.stepUp'));
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('a form was not printed', error);
      this.listProblem.set(this.i18n.t('form.print.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  private say(): void {
    this.problem.set('');
    this.done.set('');
  }

  private focus(what: string): void {
    focusAfterRender(this.injector, this.host, what);
  }
}
