import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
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
 * over what somebody else saved meanwhile.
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
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly statusKey = statusKey;
  protected readonly statusTone = statusTone;
  readonly row = input.required<ConferenceRow>();
  readonly round = input.required<ConferenceRound>();
  readonly staff = input.required<readonly ConferencePerson[]>();
  readonly closed = output<void>();

  private version = 0n;
  protected readonly team = signal<readonly ConferencePerson[]>([]);
  protected readonly separate = signal(false);
  protected readonly excluded = signal(false);
  protected readonly reason = signal('');
  protected readonly remark = signal('');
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
  protected readonly wantsOther = computed(() => this.row().status === ConferenceStatus.CONFERENCE_STATUS_OTHER);
  /** She has slots: her family is invited, and there is somebody to enter. */
  protected readonly slots = computed(
    () => this.row().manage && this.round().open && !this.notInvited() && this.row().guardianIds.length > 0,
  );
  protected readonly when = computed(() => {
    const r = this.row();
    return r.startsAt ? `${numericDate(r.day)}, ${r.startsAt}–${r.endsAt}` : '';
  });

  ngOnInit(): void {
    const r = this.row();
    this.version = r.version;
    this.team.set(r.team);
    this.separate.set(r.separate);
    this.excluded.set(this.notInvited());
    this.reason.set(r.reason);
    this.remark.set(r.remark);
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
    return this.send(() =>
      this.api.saveChild({
        roundId: this.round().roundId,
        studentId: this.row().studentId,
        version: this.version,
        team: this.team().map((m) => m.userId),
        separate: this.separate(),
        excluded: this.excluded(),
        reason: this.reason(),
      }),
    );
  }

  protected saveRemark(): Promise<void> {
    return this.send(() =>
      this.api.saveRemark(this.round().roundId, this.row().studentId, this.version, this.remark()),
    );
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
      return !this.warned();
    });
  }

  protected cancel(): Promise<void> {
    const r = this.row();
    return this.send(() => this.api.cancel(r.bookingId, r.slotId, this.message()));
  }

  protected decline(): Promise<void> {
    const r = this.row();
    return this.send(() => this.api.decline(this.round().roundId, r.studentId, r.guardianIds, this.message()));
  }

  private async send(call: () => Promise<boolean | void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      if ((await call()) !== false) this.closed.emit();
    } catch (error) {
      this.error.set(roundRefusal(this.i18n, error));
      if (this.slots()) void this.loadTimes();
    } finally {
      this.busy.set(false);
    }
  }
}
