import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, output, signal } from '@angular/core';
import {
  ConferenceEntry,
  ConferenceNoteKind,
  GetShortTalkFormResponse,
  ShortTalkKind,
} from '../../../gen/schulkern/comm/v1/conference_notes';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { MeanwhileNote } from './meanwhile';
import { TALK_KINDS } from './note-labels';
import { NotesApi } from './notes.api';
import { LONGEST, TypedNote } from './typed-note';

interface Facts {
  kind: ShortTalkKind;
  day: string;
  time: string;
  guardianId: string;
}

/**
 * The form of a short talk (board ConferenceNotes; REQ-CUST-COMM-029; UJ-04.S97): how, when and with whom are prepared, and without a text nothing is stored.
 * A talk that was shared meanwhile only takes an addition, one that was removed is written down anew, so what she typed is never lost.
 */
@Component({
  selector: 'sk-talk-form',
  imports: [Button, DateDots, Field, Input, MeanwhileNote],
  template: `
    <form class="sk-vstack" (submit)="save($event)" [inert]="note.busy()" data-e2e="talk.form">
      <sk-field [label]="i18n.t('rounds.talk.text')">
        <textarea
          skInput
          rows="4"
          [attr.maxlength]="longest"
          [value]="note.text()"
          (input)="note.text.set(value($event))"
          data-e2e="talk.text"
        ></textarea>
      </sk-field>
      @if (facts(); as f) {
        <div class="sk-fieldrow">
          <sk-field [label]="i18n.t('rounds.talk.kind')">
            <select skInput (change)="set({ kind: +value($event) })" data-e2e="talk.kind">
              @for (k of kinds; track k.kind) {
                <option [value]="k.kind" [selected]="k.kind === f.kind">{{ i18n.t(k.key) }}</option>
              }
            </select>
          </sk-field>
          <sk-field [label]="i18n.t('rounds.talk.with')">
            <select skInput (change)="set({ guardianId: value($event) })" data-e2e="talk.with">
              <option value="" [selected]="!f.guardianId">{{ i18n.t('rounds.talk.else') }}</option>
              @for (g of guardians(); track g.id) {
                <option [value]="g.id" [selected]="g.id === f.guardianId">{{ g.name }}</option>
              }
            </select>
          </sk-field>
        </div>
        <div class="sk-fieldrow">
          <sk-field
            [label]="i18n.t('rounds.talk.day')"
            [error]="wrong() && !day() ? i18n.t('rounds.talk.day.wrong') : ''"
          >
            <input
              skInput
              skDate
              type="text"
              inputmode="numeric"
              autocomplete="off"
              [value]="f.day"
              (input)="set({ day: value($event) })"
              data-e2e="talk.day"
            />
          </sk-field>
          <sk-field [label]="i18n.t('rounds.talk.time')">
            <input skInput type="time" [value]="f.time" (input)="set({ time: value($event) })" data-e2e="talk.time" />
          </sk-field>
        </div>
      }
      <sk-meanwhile [note]="note" />
      <div class="sk-actions">
        <button
          skButton
          variant="primary"
          type="submit"
          [disabled]="note.busy() || !!note.meanwhile()"
          data-e2e="talk.save"
        >
          {{ i18n.t('rounds.notes.save') }}
        </button>
        <button skButton [disabled]="note.busy()" (click)="closed.emit()" data-e2e="talk.cancel">
          {{ i18n.t(talkId() ? 'rounds.notes.cancel' : 'rounds.talk.no') }}
        </button>
      </div>
    </form>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TalkForm implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotesApi);
  protected readonly value = value;
  protected readonly longest = LONGEST;
  protected readonly kinds = TALK_KINDS;
  readonly studentId = input.required<string>();
  /** What the server prepared: the time of now and the guardians. */
  readonly start = input.required<GetShortTalkFormResponse>();
  /** Whose number was called, by ID or name: a guardian of the child stands in the form, anybody else is *Jemand anderes*. */
  readonly whose = input('');
  /** The talk to change, and how it is now; undefined when it is gone. */
  readonly talkId = input('');
  readonly talk = input<ConferenceEntry>();
  readonly reload = input<() => Promise<void>>(async () => undefined);
  readonly closed = output<void>();
  /** The ID of a new talk: when the answer to the first save is lost, the next one changes that talk instead of storing a second. */
  private readonly fresh = crypto.randomUUID();
  /** That talk, once somebody else has changed it meanwhile. */
  private readonly changed = signal<ConferenceEntry | undefined>(undefined);
  private readonly now = computed(() => this.talk() ?? this.changed());

  protected readonly facts = signal<Facts | undefined>(undefined);
  private readonly before = signal<Facts | undefined>(undefined);
  protected readonly wrong = signal(false);
  protected readonly day = computed(() => parseDate(this.facts()?.day ?? ''));
  /** It was shared meanwhile: only the text counts, as an addition. */
  private readonly shared = computed(() => (this.now()?.shared.length ?? 0) > 0);
  readonly note = new TypedNote(
    () => this.now()?.draft,
    () => this.reload()(),
    () => this.facts() !== this.before(),
  );
  /** The guardians of today, and the one of the talk when she is none any more. */
  protected readonly guardians = computed(() => {
    const list = this.start().guardians;
    const { guardianId: id, guardianNames } = this.talk() ?? { guardianId: '', guardianNames: [] };
    return !id || list.some((g) => g.id === id) ? list : [...list, { id, name: guardianNames[0] ?? '' }];
  });

  ngOnInit(): void {
    const talk = this.talk();
    const facts = {
      kind: talk?.kind ?? ShortTalkKind.SHORT_TALK_KIND_PHONE,
      day: numericDate(talk?.day ?? this.start().day),
      time: talk?.startsAt ?? this.start().startsAt,
      guardianId: talk?.guardianId ?? this.called(),
    };
    this.before.set(facts);
    this.facts.set(facts);
    this.note.start();
  }

  /** What somebody else made of the new talk since it was stored. */
  private async look(): Promise<void> {
    const { entries } = await this.api.list(this.studentId());
    this.changed.set(entries.find((e) => e.talkId === this.fresh));
  }

  private called(): string {
    const whose = this.whose();
    const known = this.start().guardians.filter((g) => whose && (g.id === whose || g.name === whose));
    return known.length === 1 ? known[0]!.id : '';
  }

  protected set(change: Partial<Facts>): void {
    this.facts.update((f) => f && { ...f, ...change });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const f = this.facts();
    const day = this.day();
    if (!this.note.text().trim()) {
      // Left empty, nothing is stored.
      if (this.talkId()) this.note.problem.set('rounds.talk.empty');
      else this.closed.emit();
      return;
    }
    this.wrong.set(!day);
    if (!f || !day) return;
    const saved = await this.note.save(async (text, rowVersion) => {
      const parents = ConferenceNoteKind.CONFERENCE_NOTE_KIND_PARENTS;
      const known = this.now()?.talkId ?? '';
      if (this.shared()) return this.api.save({ bookingId: '', talkId: known }, parents, text, rowVersion);
      const { kind, time: startsAt, guardianId } = f;
      const talkId = rowVersion > 0n ? known : this.fresh;
      const studentId = this.studentId();
      try {
        return await this.api.saveTalk({ studentId, talkId, rowVersion, kind, day, startsAt, guardianId, text });
      } catch (error) {
        if (talkId === this.fresh && error instanceof GrpcError && error.code === GrpcStatus.ABORTED) await this.look();
        throw error;
      }
    });
    if (saved) this.closed.emit();
  }
}
