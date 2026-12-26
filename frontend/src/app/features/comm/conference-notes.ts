import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ConferenceEntry,
  ConferenceNoteKind,
  GetShortTalkFormResponse,
  ListConferenceNotesResponse,
} from '../../../gen/schulkern/comm/v1/conference_notes';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { cardTexts, onConnection } from '../../core/lazy-card';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { roundsDictionary } from './comm.i18n';
import { NoteForm } from './note-form';
import { entryTitle, writtenBy } from './note-labels';
import { NotesApi } from './notes.api';
import { TalkForm } from './talk-form';

/** What is open at an entry: one of its notes, or the question before it is shared or removed. */
type Part = 'internal' | 'parents' | 'share' | 'remove';

const idOf = (e: ConferenceEntry) => e.bookingId || e.talkId;

/**
 * The conferences about a child and the short talks in one list by date, with the notes (boards PersonDetail and ConferenceNotes; REQ-CUST-COMM-027 to -029;
 * UJ-04.S94 to S97). The server decides what the reader sees and does; who has nothing to read or to write here gets no card.
 */
@Component({
  selector: 'sk-conference-notes',
  imports: [Button, Chip, Icon, NoteForm, TalkForm],
  providers: [NotesApi],
  templateUrl: './conference-notes.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConferenceNotes {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotesApi);
  readonly studentId = input.required<string>();
  /** Whose notes they are, for the page around it; empty when the reader has none here. */
  readonly child = output<string>();
  protected readonly ready = cardTexts(['rounds', roundsDictionary]);
  protected readonly data = signal<ListConferenceNotesResponse | undefined>(undefined);
  protected readonly idOf = idOf;
  protected readonly by = writtenBy;
  protected readonly KIND = ConferenceNoteKind;
  protected readonly open = signal<ReadonlyMap<string, Part>>(new Map());
  protected readonly busy = signal(false);
  /** Why something was not done, at its entry; the key '' is the card. */
  protected readonly problem = signal<{ id: string; key: I18nKey } | undefined>(undefined);
  /** The form of a talk: a new one without an ID. It stands apart from the list, so it stays when its talk goes. */
  protected readonly talking = signal<{ id: string; start: GetShortTalkFormResponse } | undefined>(undefined);
  protected readonly talk = computed(() => {
    const id = this.talking()?.id;
    return id ? this.data()?.entries.find((e) => e.talkId === id) : undefined;
  });
  private loads = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      this.studentId();
      untracked(() => void this.load());
    });
    onConnection(() => void this.load());
  }

  /** The list as it is now; without an answer the one on the screen stays, and whoever may not read it any more has none. */
  protected readonly load = async (): Promise<void> => {
    const call = ++this.loads;
    const id = this.studentId();
    try {
      const data = await this.api.list(id);
      if (call !== this.loads) return;
      this.data.set(data);
      this.child.emit(data.studentName);
    } catch (error) {
      if (call !== this.loads) return;
      if (error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED) {
        this.data.set(undefined);
        this.child.emit('');
      } else console.warn('the notes did not load', error);
    }
  };

  protected title(e: ConferenceEntry): string {
    return entryTitle(this.i18n, e);
  }

  protected names(e: ConferenceEntry): string {
    return e.readers.map((r) => r.name).join(', ');
  }

  /** What the button of the text for the parents says: write, change, or add to what is shared. */
  protected writeKey(e: ConferenceEntry): I18nKey {
    if (e.draft) return 'rounds.notes.change';
    return e.shared.length > 0 ? 'rounds.notes.add' : 'rounds.notes.parents.write';
  }

  /** What is open at an entry; a question about a text that is gone meanwhile is over. */
  protected part(e: ConferenceEntry): Part | undefined {
    const part = this.open().get(idOf(e));
    return (part === 'share' || part === 'remove') && !e.draft ? undefined : part;
  }

  protected show(e: ConferenceEntry, part: Part | ''): void {
    this.problem.set(undefined);
    this.open.update((all) => {
      const next = new Map(all);
      if (part) next.set(idOf(e), part);
      else next.delete(idOf(e));
      return next;
    });
  }

  /** Opens the form of a talk with the time of now, or on a stored one. */
  protected async note(talkId: string): Promise<void> {
    await this.act('', 'rounds.notes.form', async () =>
      this.talking.set({ id: talkId, start: await this.api.form(this.studentId()) }),
    );
  }

  protected async share(e: ConferenceEntry): Promise<void> {
    const { draft, readers } = e;
    if (!draft) return;
    await this.act(idOf(e), 'rounds.notes.share.failed', async () => {
      await this.api.share({ noteId: draft.noteId, rowVersion: draft.rowVersion, readerIds: readers.map((r) => r.id) });
      this.show(e, '');
    });
  }

  protected async remove(e: ConferenceEntry): Promise<void> {
    await this.act(idOf(e), 'rounds.notes.remove.failed', async () => {
      await this.api.removeTalk(e.talkId, e.draft!.rowVersion);
      this.show(e, '');
    });
  }

  /** Runs one action; whatever became of it, the list is read again, so a refusal stands beside what is true now. */
  private async act(id: string, failed: I18nKey, run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set(undefined);
    try {
      await run();
    } catch (error) {
      console.warn('it was not done', error instanceof GrpcError ? error.message : error);
      const stale = error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
      this.problem.set({ id, key: stale ? 'rounds.notes.look' : failed });
    }
    await this.load();
    this.busy.set(false);
  }
}
