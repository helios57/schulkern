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
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { GrpcError } from 'nggorpc';
import {
  EvacuationAnswer,
  EvacuationGroup,
  EvacuationKind,
  EvacuationPerson,
  EvacuationState,
  EvacuationWho,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AlarmApi } from './alarm.api';
import { AlarmDesk } from './alarm-desk';
import { AssemblyList } from './assembly-list';
import { REFUSED, alarmText, fullText, missingText, sum } from './assembly-text';
import { countWho, missing, unsettled } from './stand';

/** How many people the search of *Jemand ist zusätzlich da* shows. */
const FOUND = 20;

/**
 * An alarm at the assembly point (board AssemblyPoint; UJ-09.S84 to S86, S92, E83, E87, E88, E90, E91): its list while it runs, who is there in addition,
 * the questions of the end, and what is left to say once it has ended.
 */
@Component({
  selector: 'sk-assembly-page',
  imports: [AssemblyList, BackLink, Button, Field, Icon, Input, RouterLink],
  templateUrl: './assembly.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AssemblyPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(AlarmApi);
  protected readonly desk = inject(AlarmDesk);
  private readonly router = inject(Router);
  private readonly session = inject(SessionStore);
  protected readonly value = value;

  /** The alarm, or the start that this device made without a network. */
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    requireSync: true,
  });

  protected readonly view = computed(() => this.desk.view(this.id()));
  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly failed = signal(false);
  protected readonly gone = signal(false);
  protected readonly mode = signal<'list' | 'add' | 'end'>('list');

  constructor() {
    this.desk.attach(this.api);
    effect(() => {
      this.api.changes();
      this.desk.connected();
      const id = this.id();
      this.desk.shown.set(id);
      if (id) untracked(() => void this.load(id));
    });
    // A start of this device has reached the school: its address is the one of the alarm.
    effect(() => {
      const known = this.desk.idOf(this.id());
      if (known !== this.id()) void this.router.navigate(['/attendance/assembly', known], { replaceUrl: true });
    });
    // Its list goes from the device with the end; the page still shows what the school says.
    let over = '';
    effect(() => {
      const alarm = this.view()?.alarm;
      if (alarm?.end && over !== alarm.id) {
        over = alarm.id;
        this.mode.set('list');
      }
    });
    inject(DestroyRef).onDestroy(() => {
      this.desk.shown.set('');
      if (over) void this.desk.forget(over);
    });
  }

  private async load(id: string): Promise<void> {
    if (!this.desk.connected() || this.desk.view(id)?.local) return;
    try {
      await this.desk.read(id);
      this.failed.set(false);
    } catch (error) {
      console.warn('the alarm did not load', error);
      if (error instanceof GrpcError && error.message === 'evacuation') this.gone.set(true);
      else this.failed.set(true);
    }
  }

  /** A new start: at the same site, or an emergency at once while the drill runs. */
  protected async restart(kind: EvacuationKind): Promise<void> {
    const site = this.view()?.alarm.site?.id ?? '';
    if (kind === EvacuationKind.EVACUATION_KIND_UNSPECIFIED) {
      await this.router.navigate(['/attendance/assembly'], { queryParams: site ? { site } : {} });
      return;
    }
    try {
      const got = await this.desk.start(kind, site);
      if (got && this.desk.idOf(got.id) === this.view()?.alarm.id) await this.desk.read(got.id);
      else if (got) await this.router.navigate(['/attendance/assembly', got.id], { replaceUrl: true });
      else this.failed.set(true);
    } catch (error) {
      console.warn('the emergency did not start', error);
      this.failed.set(true);
    }
  }

  // *Jemand ist zusätzlich da*.
  protected readonly typed = signal('');
  protected readonly first = signal('');
  protected readonly last = signal('');
  protected readonly found = computed(() => {
    const words = this.typed().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (words.length === 0) return [];
    const there = new Set(
      this.view()
        ?.people.filter((p) => p.state === EvacuationState.EVACUATION_STATE_PRESENT)
        .map((p) => p.id),
    );
    return (this.desk.lists()?.people ?? [])
      .filter((p) => !there.has(p.id) && words.every((w) => p.fullName.toLocaleLowerCase().includes(w)))
      .slice(0, FOUND)
      .map((p) => ({ p, name: p.name, meta: [p.className || p.level, p.site].filter(Boolean).join(', ') }));
  });

  protected async openAdd(): Promise<void> {
    this.typed.set('');
    this.first.set('');
    this.last.set('');
    this.mode.set('add');
    if (!this.desk.connected()) return;
    try {
      await this.desk.keepLists(await this.api.lists(this.view()?.alarm.site?.id ?? ''));
    } catch (error) {
      console.warn('the people of the school did not load', error);
    }
  }

  protected isThere(p: EvacuationPerson): void {
    this.mode.set('list');
    void this.desk.tick(this.id(), p.id, EvacuationState.EVACUATION_STATE_PRESENT);
  }

  protected guestIsThere(): void {
    const visitor = { first: this.first().trim(), last: this.last().trim() };
    if (!visitor.first) return;
    this.mode.set('list');
    void this.desk.tick(this.id(), crypto.randomUUID(), EvacuationState.EVACUATION_STATE_PRESENT, visitor);
  }

  // The end.
  protected readonly told = signal('');
  protected readonly wrong = signal('');
  protected readonly ending = signal(false);
  /** Who was asked about and has gone home, or had not come yet. */
  protected readonly settled = signal<ReadonlySet<string>>(new Set());
  protected readonly missing = computed(() => {
    const list = (this.view()?.people ?? []).filter(missing);
    return {
      people: list.map((p) => ({ id: p.id, text: fullText(this.i18n, p) })),
      text: list.length > 0 ? missingText(this.i18n, countWho(list)) : '',
      children: countWho(list).children > 0,
    };
  });
  protected readonly questions = computed(() => {
    const open = (this.view()?.people ?? []).filter(unsettled);
    const of = (group: EvacuationGroup, id: 'home' | 'notYet') => {
      const list = open.filter((p) => p.group === group);
      return { id, ids: list.map((p) => p.id), n: list.length, names: list.map((p) => p.name).join(', ') };
    };
    return [
      of(EvacuationGroup.EVACUATION_GROUP_JUST_LEFT, 'home'),
      of(EvacuationGroup.EVACUATION_GROUP_ABOUT_TO_COME, 'notYet'),
    ].filter((q) => q.n > 0 && !q.ids.every((id) => this.settled().has(id)));
  });

  protected openEnd(): void {
    this.wrong.set('');
    this.told.set('');
    this.settled.set(new Set());
    this.mode.set('end');
  }

  protected settle(ids: readonly string[]): void {
    this.settled.update((all) => new Set([...all, ...ids]));
  }

  protected async finish(): Promise<void> {
    const view = this.view();
    if (!view || this.ending()) return;
    // Something of this device is not there yet, or the list is not of now: she would end it on what she does not see.
    if (!view.current) return this.wrong.set(this.i18n.t('alarm.end.off'));
    if (this.missing().people.length > 0 && !this.told().trim())
      return this.wrong.set(this.i18n.t('alarm.end.told.error'));
    this.ending.set(true);
    this.wrong.set('');
    try {
      await this.api.end({
        evacuationId: view.alarm.id,
        told: this.told().trim(),
        missingIds: this.missing().people.map((p) => p.id),
        unsettledIds: view.people.filter(unsettled).map((p) => p.id),
      });
      await this.desk.read(view.alarm.id);
      this.mode.set('list');
    } catch (error) {
      console.warn('the alarm did not end', error);
      const why = error instanceof GrpcError ? error.message : '';
      this.wrong.set(this.i18n.t(REFUSED[why] ?? 'alarm.error.other'));
      void this.desk.read(view.alarm.id).catch(() => undefined);
    } finally {
      this.ending.set(false);
    }
  }

  // After the end.
  protected readonly ended = computed(() => {
    const view = this.view();
    const end = view?.alarm.end;
    if (!view || !end) return undefined;
    const n = end.missing;
    const still = view.people.filter((p) => missing(p) && p.answer === EvacuationAnswer.EVACUATION_ANSWER_UNSPECIFIED);
    return {
      title: this.i18n.t(end.notEnded ? 'alarm.ended.nobody' : 'alarm.ended', {
        alarm: alarmText(this.i18n, view.alarm),
      }),
      over: this.i18n.t('alarm.ended.times', { from: view.alarm.since, until: end.clock }),
      notEnded: end.notEnded,
      told: end.told,
      missing: sum(n) > 0 ? missingText(this.i18n, n!) : '',
      allThere: !!n && sum(n) === 0 && !view.answer.unknown && !end.notEnded,
      still: view.answer.noNumbers
        ? []
        : still.map((p) => ({
            id: p.id,
            text: fullText(this.i18n, p),
            child: p.who === EvacuationWho.EVACUATION_WHO_CHILD,
            late: p.late
              ? this.i18n.t(
                  p.late.state === EvacuationState.EVACUATION_STATE_PRESENT ? 'alarm.late' : 'alarm.late.left',
                  {
                    time: p.late.clock,
                    name: p.late.by,
                  },
                )
              : '',
          })),
      mayAnswer: view.answer.mayAnswer,
    };
  });

  protected readonly Answer = EvacuationAnswer;
  protected async answer(personId: string, what = EvacuationAnswer.EVACUATION_ANSWER_FOUND): Promise<void> {
    this.wrong.set('');
    try {
      await this.api.answer(this.id(), personId, what);
      await this.desk.read(this.id());
    } catch (error) {
      console.warn('the answer was not stored', error);
      this.wrong.set(this.i18n.t('alarm.error.other'));
    }
  }
}
