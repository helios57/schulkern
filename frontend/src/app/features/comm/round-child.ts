import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  OnInit,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ConferencePerson,
  ConferenceRound,
  ConferenceRow,
  ConferenceStatus,
  ConferenceTime,
} from '../../../gen/schulkern/comm/v1/conference_rounds';
import { ConferenceWarning } from '../../../gen/schulkern/comm/v1/conferences';
import { I18n } from '../../core/i18n/i18n';
import { Leave, TypedForm } from '../../core/leave';
import { checked, numericDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { roundRefusal, statusKey, statusTone } from './round-labels';
import { RoundsApi } from './rounds.api';

/**
 * How the conference of one child is held (board ConferenceRounds, the sheet; UJ-04.S91, S93, S94): the team, separate conferences, whether she is
 * invited, the internal remark, and in an open round her slot. What was typed is saved with the version it was opened with, so it never writes
 * over what somebody else saved meanwhile. The settings and the remark are saved apart: the sheet stays while the other part is not saved.
 */
@Component({
  selector: 'sk-round-child',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  templateUrl: './round-child.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RoundChild implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RoundsApi);
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly statusKey = statusKey;
  protected readonly statusTone = statusTone;
  readonly row = input.required<ConferenceRow>();
  readonly round = input.required<ConferenceRound>();
  readonly staff = input.required<readonly ConferencePerson[]>();
  /** The row is not in the list any more: who comes to which conference is not known here, so nothing of an appointment is offered. */
  readonly lost = input(false);
  readonly closed = output<void>();

  private version = 0n;
  protected readonly team = signal<readonly ConferencePerson[]>([]);
  protected readonly separate = signal(false);
  protected readonly excluded = signal(false);
  protected readonly reason = signal('');
  protected readonly remark = signal('');
  /** The settings and the remark as they are saved, to know what is only typed. */
  private readonly savedSettings = signal('');
  private readonly savedRemark = signal('');
  private readonly settings = computed(() =>
    JSON.stringify([
      this.team().map((m) => m.userId),
      this.separate(),
      this.excluded(),
      this.excluded() ? this.reason() : '',
    ]),
  );
  private readonly typed: TypedForm = {
    dirty: () =>
      this.settings() !== this.savedSettings() || this.remark() !== this.savedRemark() || this.message() !== '',
    discard: () => {
      this.savedSettings.set(this.settings());
      this.savedRemark.set(this.remark());
      this.message.set('');
    },
  };
  /** One part is saved and the other one waits. */
  protected readonly part = signal(false);
  protected readonly times = signal<readonly ConferenceTime[] | undefined>(undefined);
  protected readonly slot = signal('');
  protected readonly message = signal('');
  /** The parents have another conference at the chosen time; the next click enters them anyway. */
  protected readonly warned = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');

  protected readonly others = computed(() =>
    this.staff().filter((s) => !this.team().some((m) => m.userId === s.userId)),
  );
  protected readonly notInvited = computed(() => this.row().status === ConferenceStatus.CONFERENCE_STATUS_NOT_INVITED);
  /** Separate conferences or one, as this sheet has saved it; until the list says so too the row is an old one. */
  private readonly savedSeparate = signal<boolean | undefined>(undefined);
  private readonly old = computed(
    () => this.lost() || (this.savedSeparate() ?? this.row().separate) !== this.row().separate,
  );
  protected readonly wantsOther = computed(
    () => !this.old() && this.row().status === ConferenceStatus.CONFERENCE_STATUS_OTHER,
  );
  /** She has slots: her family is invited, and there is somebody to enter. */
  protected readonly slots = computed(
    () =>
      !this.old() && this.row().manage && this.round().open && !this.notInvited() && this.row().guardianIds.length > 0,
  );
  protected readonly when = computed(() => {
    const r = this.row();
    return r.startsAt ? `${numericDate(r.day)}, ${r.startsAt}–${r.endsAt}` : '';
  });

  constructor() {
    inject(DestroyRef).onDestroy(this.leave.watch(this.typed));
  }

  ngOnInit(): void {
    const r = this.row();
    this.version = r.version;
    this.team.set(r.roundTeam);
    this.separate.set(r.separate);
    this.excluded.set(this.notInvited());
    this.reason.set(r.reason);
    this.remark.set(r.remark);
    this.savedSettings.set(this.settings());
    this.savedRemark.set(r.remark);
    if (this.slots()) void this.loadTimes();
  }

  private async loadTimes(): Promise<void> {
    try {
      this.times.set(await this.api.times(this.round().roundId, this.row().studentId));
    } catch (error) {
      this.error.set(roundRefusal(this.i18n, error));
    }
  }

  protected timeText(t: ConferenceTime): string {
    return `${numericDate(t.day)}, ${t.startsAt}–${t.endsAt}`;
  }

  protected add(userId: string): void {
    const person = this.staff().find((s) => s.userId === userId);
    if (person) this.team.update((t) => [...t, person]);
  }

  protected remove(userId: string): void {
    this.team.update((t) => t.filter((m) => m.userId !== userId));
  }

  protected save(): Promise<void> {
    return this.send(async () => {
      const [settings, separate] = [this.settings(), this.separate()];
      await this.api.saveChild({
        roundId: this.round().roundId,
        studentId: this.row().studentId,
        version: this.version,
        team: this.team().map((m) => m.userId),
        separate: this.separate(),
        excluded: this.excluded(),
        reason: this.reason(),
      });
      this.version++;
      this.savedSettings.set(settings);
      this.savedSeparate.set(separate);
    });
  }

  protected saveRemark(): Promise<void> {
    return this.send(async () => {
      const remark = this.remark();
      await this.api.saveRemark(this.round().roundId, this.row().studentId, this.version, remark);
      this.version++;
      this.savedRemark.set(remark);
    });
  }

  protected chooseSlot(id: string): void {
    this.slot.set(id);
    this.warned.set(false);
  }

  /** Enters the family, or moves its conference; nothing is stored when the parents have another one at that time, until she says yes. */
  protected enter(): Promise<void> {
    const r = this.row();
    return this.send(async () => {
      const anyway = this.warned();
      const { warning } = r.bookingId
        ? await this.api.move(r.bookingId, this.slot(), anyway)
        : await this.api.enter(this.slot(), r.studentId, r.guardianIds, anyway);
      this.warned.set(warning !== ConferenceWarning.CONFERENCE_WARNING_UNSPECIFIED);
      if (!this.warned()) this.slot.set('');
      return !this.warned();
    });
  }

  protected cancel(): Promise<void> {
    const r = this.row();
    return this.send(async () => {
      await this.api.cancel(r.bookingId, r.slotId, this.message());
      this.message.set('');
    });
  }

  protected decline(): Promise<void> {
    const r = this.row();
    return this.send(async () => {
      await this.api.decline(this.round().roundId, r.studentId, r.guardianIds, this.message());
      this.message.set('');
    });
  }

  protected async back(): Promise<void> {
    if (await this.leave.mayLeave([this.typed])) this.closed.emit();
  }

  private async send(call: () => Promise<boolean | void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    this.part.set(false);
    try {
      if ((await call()) === false) return;
      if (!this.typed.dirty()) return this.closed.emit();
      this.part.set(true);
      if (this.slots()) void this.loadTimes();
    } catch (error) {
      this.error.set(roundRefusal(this.i18n, error));
      if (this.slots()) void this.loadTimes();
    } finally {
      this.busy.set(false);
    }
  }
}
