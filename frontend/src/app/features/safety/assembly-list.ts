import { NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import {
  EvacuationGroup,
  EvacuationKind,
  EvacuationPerson,
  EvacuationState,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AlarmDesk, AlarmView } from './alarm-desk';
import { REFUSED, emergency, metaText, sinceText, sum, whoText } from './assembly-text';
import { countWho, missing, unsettled } from './stand';

const G = EvacuationGroup;
const S = EvacuationState;

/** How long the rows keep their places after a tap. */
const HELD_MS = 1000;
/** How long a row takes no tap after it has moved or was tapped. */
const REST_MS = 500;

/** From the top of the page down. */
const PLACES = ['missing', 'left', 'coming', 'away', 'there', 'gone'] as const;
type Place = (typeof PLACES)[number];

interface Row {
  readonly p: EvacuationPerson;
  readonly id: string;
  readonly name: string;
  readonly meta: string;
  readonly place: Place;
}

function placeOf(p: EvacuationPerson): Place {
  if (missing(p)) return 'missing';
  if (p.state === S.EVACUATION_STATE_PRESENT) return 'there';
  if (p.state === S.EVACUATION_STATE_NOT_HERE) return 'gone';
  if (p.group === G.EVACUATION_GROUP_JUST_LEFT) return 'left';
  return p.group === G.EVACUATION_GROUP_ABOUT_TO_COME ? 'coming' : 'away';
}

/**
 * The list of a running alarm (board AssemblyPoint; UJ-09.S84 to S86, S90, S92, E83, E87, E88, E90): whoever is missing first, a tap per person, what stands
 * beside a name. It needs no connection and no session: everything goes through the desk, which sends it when there is a network.
 */
@Component({
  selector: 'sk-assembly-list',
  imports: [Button, Field, Icon, Input, NgTemplateOutlet, PeopleSearch],
  templateUrl: './assembly-list.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AssemblyList {
  protected readonly i18n = inject(I18n);
  protected readonly desk = inject(AlarmDesk);
  protected readonly value = value;
  protected readonly search = new ListSearch();

  readonly view = input.required<AlarmView>();
  /** Whether what needs the school (ending it, somebody who is there in addition) can be reached from here. */
  readonly signedIn = input(true);
  readonly add = output();
  readonly end = output();
  /** An emergency has to be started, because she has not counted. */
  readonly restart = output<EvacuationKind>();

  protected readonly levelId = signal('');
  /** The question before a drill becomes an emergency stands open. */
  protected readonly asking = signal(false);

  protected readonly emergency = computed(() => emergency(this.view().alarm));
  protected readonly head = computed(() => sinceText(this.i18n, this.view().alarm));
  protected readonly quiet = computed(() => this.view().alarm.quiet);
  protected readonly numbers = computed(() => !this.view().answer.noNumbers);
  private readonly all = computed(() => this.view().people);
  protected readonly missingCount = computed(() => countWho(this.all().filter(missing)));
  protected readonly open = computed(() => sum(this.missingCount()));
  protected readonly split = computed(() => whoText(this.i18n, this.missingCount()));
  protected readonly unsettled = computed(() => this.all().filter(unsettled).length);
  protected readonly there = computed(() => this.all().filter((p) => p.state === S.EVACUATION_STATE_PRESENT).length);
  protected readonly notHere = computed(() => this.all().filter((p) => p.state === S.EVACUATION_STATE_NOT_HERE).length);
  /** Everybody has an answer, and somebody knows who was expected; never on a list that can be of earlier. */
  protected readonly allThere = computed(
    () =>
      this.view().current &&
      this.numbers() &&
      !this.view().answer.unknown &&
      this.open() === 0 &&
      this.unsettled() === 0 &&
      this.there() > 0,
  );
  protected readonly refused = computed(() => {
    const why = this.desk.refused();
    return why ? this.i18n.t(REFUSED[why] ?? 'alarm.error.other') : '';
  });

  protected readonly levels = computed(() => {
    const used = new Set(this.all().map((p) => p.levelId));
    return this.view().answer.levels.filter((l) => used.has(l.id));
  });
  private readonly shown = computed(() => {
    const level = this.levels().some((l) => l.id === this.levelId()) ? this.levelId() : '';
    return this.search
      .find(
        this.all().filter((p) => !level || p.levelId === level),
        (p) => [p.name, p.fullName, p.className],
      )
      .map((p): Row => ({ p, id: p.id, name: p.name, meta: metaText(this.i18n, p), place: placeOf(p) }));
  });
  /** The number of the missing above stays whole, whatever is searched for: nobody shall think that all are there (REQ-CUST-GOV-078). */
  protected readonly found = computed(() => this.shown().length);
  protected readonly searched = computed(() => {
    const level = this.levels().some((l) => l.id === this.levelId()) ? this.levelId() : '';
    return this.numbers() ? this.all().filter((p) => !level || p.levelId === level).length : undefined;
  });
  /** Where everybody stood when she tapped last: the rows keep their places for a moment, so the next tap meets whom she aims at. */
  private readonly held = signal<ReadonlyMap<string, Place> | undefined>(undefined);
  private release: ReturnType<typeof setTimeout> | undefined;
  /** The rows by the place where they are drawn. */
  private readonly drawn = computed(() => {
    const held = this.held();
    const rows = this.shown();
    if (!held) return rows;
    const at = new Map([...held.keys()].map((id, n) => [id, n]));
    return rows
      .map((x) => ({ ...x, place: held.get(x.id) ?? x.place }))
      .sort((a, b) => (at.get(a.id) ?? at.size) - (at.get(b.id) ?? at.size));
  });
  private readonly in = (place: Place) => this.drawn().filter((x) => x.place === place);
  protected readonly missing = computed(() => this.in('missing'));
  protected readonly present = computed(() => this.in('there'));
  protected readonly gone = computed(() => this.in('gone'));
  /** The groups below the missing, whom nobody waits for: they are in no number until somebody says that they are missed. */
  protected readonly beside = computed(() => {
    const { comingFrom } = this.view().answer;
    const t = this.i18n;
    return [
      { id: 'left' as const, name: t.t('attendance.left'), text: t.t('alarm.left.text') },
      {
        id: 'coming' as const,
        name: t.t('attendance.coming'),
        text: comingFrom ? t.t('alarm.coming.text', { time: comingFrom }) : t.t('alarm.beside.text'),
      },
      { id: 'away' as const, name: t.t('attendance.away'), text: t.t('alarm.beside.text') },
    ]
      .map((g) => ({ ...g, people: this.in(g.id) }))
      .filter((g) => g.people.length > 0);
  });

  /** The rows that have just come to where they are, or were just tapped: a finger on its way there meant another one, or it is a double tap. */
  private readonly moving = signal<ReadonlySet<string>>(new Set());
  private readonly timers = new Set<ReturnType<typeof setTimeout>>();
  private before: readonly string[] = [];

  constructor() {
    effect(() => {
      // Whatever comes or goes above the list moves every row.
      const { local, answer } = this.view();
      const above = [
        this.numbers() && this.allThere(),
        answer.unknown,
        this.emergency(),
        local,
        answer.reopened,
        this.levels().length > 1,
        this.desk.tooLate(),
        this.desk.connected(),
        this.quiet(),
        this.unsettled() > 0,
        this.refused() !== '',
        this.asking(),
      ].join();
      const order = PLACES.flatMap((place) => this.in(place).map((x) => `${above}${place} ${x.id}`));
      const { before } = this;
      this.before = order;
      const moved = order.filter((x, n) => before.length > 0 && before[n] !== x).map((x) => x.split(' ')[1]!);
      if (moved.length > 0) untracked(() => this.rest(moved));
    });
    inject(DestroyRef).onDestroy(() => {
      clearTimeout(this.release);
      this.timers.forEach((t) => clearTimeout(t));
    });
  }

  private rest(ids: readonly string[]): void {
    this.moving.update((all) => new Set([...all, ...ids]));
    const timer = setTimeout(() => {
      this.timers.delete(timer);
      this.moving.update((all) => new Set([...all].filter((id) => !ids.includes(id))));
    }, REST_MS);
    this.timers.add(timer);
  }

  protected readonly rests = (id: string): boolean => this.moving().has(id);
  protected readonly isPresent = (p: EvacuationPerson) => p.state === S.EVACUATION_STATE_PRESENT;
  protected readonly isOpen = (p: EvacuationPerson) => p.state === S.EVACUATION_STATE_OPEN;

  private say(p: EvacuationPerson, state: EvacuationState): void {
    if (this.quiet() || this.rests(p.id)) return;
    if (!this.held()) this.held.set(new Map(this.drawn().map((x) => [x.id, x.place])));
    clearTimeout(this.release);
    this.release = setTimeout(() => this.held.set(undefined), HELD_MS);
    this.rest([p.id]);
    void this.desk.tick(this.view().alarm.id, p.id, state);
  }
  protected isThere(p: EvacuationPerson): void {
    this.say(p, S.EVACUATION_STATE_PRESENT);
  }
  protected isMissing(p: EvacuationPerson): void {
    this.say(p, S.EVACUATION_STATE_MISSING);
  }
  protected isNotHere(p: EvacuationPerson): void {
    this.say(p, S.EVACUATION_STATE_NOT_HERE);
  }
  protected takeBack(p: EvacuationPerson): void {
    this.say(p, S.EVACUATION_STATE_OPEN);
  }

  /** Why the alarm cannot be ended now; empty when it can. */
  protected readonly endOff = computed(() => {
    if (!this.desk.connected()) return this.i18n.t('alarm.end.off.network');
    if (this.desk.waiting() > 0) return this.i18n.t('alarm.end.off.waiting');
    return this.view().current ? '' : this.i18n.t('alarm.end.off');
  });

  /** Somebody who counts has the people before her, so the ticks stay; anybody else starts an emergency, which opens everybody again. */
  protected turn(): void {
    this.asking.set(false);
    if (this.view().answer.counting) void this.desk.turn(this.view().alarm.id);
    else this.restart.emit(EvacuationKind.EVACUATION_KIND_EMERGENCY);
  }
}
