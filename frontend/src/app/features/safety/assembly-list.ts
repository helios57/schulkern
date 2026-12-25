import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import {
  EvacuationGroup,
  EvacuationKind,
  EvacuationPerson,
  EvacuationState,
} from '../../../gen/schulkern/safety/v1/evacuation';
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

/**
 * The list of a running alarm (board AssemblyPoint; UJ-09.S84 to S86, S90, S92, E83, E87, E88, E90): whoever is missing first, a tap per person, what stands
 * beside a name. It needs no connection and no session: everything goes through the desk, which sends it when there is a network.
 */
@Component({
  selector: 'sk-assembly-list',
  imports: [Button, Field, Icon, Input],
  templateUrl: './assembly-list.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AssemblyList {
  protected readonly i18n = inject(I18n);
  protected readonly desk = inject(AlarmDesk);
  protected readonly value = value;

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
  /** Everybody has an answer, and somebody knows who was expected. */
  protected readonly allThere = computed(
    () =>
      this.numbers() && !this.view().answer.unknown && this.open() === 0 && this.unsettled() === 0 && this.there() > 0,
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
    return this.all()
      .filter((p) => !level || p.levelId === level)
      .map((p) => ({ p, id: p.id, name: p.name, meta: metaText(this.i18n, p) }));
  });
  private readonly is = (state: EvacuationState) => this.shown().filter((x) => x.p.state === state);
  protected readonly missing = computed(() =>
    this.shown()
      .filter((x) => missing(x.p))
      .map((x) => ({ ...x, named: x.p.state === S.EVACUATION_STATE_MISSING })),
  );
  protected readonly present = computed(() => this.is(S.EVACUATION_STATE_PRESENT));
  protected readonly gone = computed(() => this.is(S.EVACUATION_STATE_NOT_HERE));
  /** The groups below the missing, whom nobody waits for: they are in no number until somebody says that they are missed. */
  protected readonly beside = computed(() => {
    const open = this.shown().filter((x) => x.p.state === S.EVACUATION_STATE_OPEN);
    const { comingFrom } = this.view().answer;
    const t = this.i18n;
    return [
      { id: 'left', group: G.EVACUATION_GROUP_JUST_LEFT, name: t.t('attendance.left'), text: t.t('alarm.left.text') },
      {
        id: 'coming',
        group: G.EVACUATION_GROUP_ABOUT_TO_COME,
        name: t.t('attendance.coming'),
        text: comingFrom ? t.t('alarm.coming.text', { time: comingFrom }) : t.t('alarm.beside.text'),
      },
      { id: 'away', group: G.EVACUATION_GROUP_AWAY, name: t.t('attendance.away'), text: t.t('alarm.beside.text') },
    ]
      .map((g) => ({ ...g, people: open.filter((x) => x.p.group === g.group) }))
      .filter((g) => g.people.length > 0);
  });

  private say(p: EvacuationPerson, state: EvacuationState): void {
    if (!this.quiet()) void this.desk.tick(this.view().alarm.id, p.id, state);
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

  /** Somebody who counts has the people before her, so the ticks stay; anybody else starts an emergency, which opens everybody again. */
  protected turn(): void {
    this.asking.set(false);
    if (this.view().answer.counting) void this.desk.turn(this.view().alarm.id);
    else this.restart.emit(EvacuationKind.EVACUATION_KIND_EMERGENCY);
  }
}
