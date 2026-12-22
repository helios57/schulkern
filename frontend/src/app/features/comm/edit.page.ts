import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { GrpcError } from 'nggorpc';
import {
  Announcement,
  AnnouncementKind,
  AnnouncementState,
  Attachment,
  AudienceKind,
  GetAnnouncementFormResponse,
} from '../../../gen/schulkern/comm/v1/announcements';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { checked, parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { CommApi } from './comm.api';
import { Draft, Errors, audienceErrors, audienceOf, checkDraft, draftOf, emptyDraft, isEvent, preset } from './draft';
import { FileRefused, Files } from './files';
import { AUDIENCE_CHOICE, fileMeta, isStale, refusal, typeNames, weekday } from './labels';

const FILE_ERRORS: Readonly<Record<string, I18nKey>> = {
  type: 'comm.error.file.type',
  size: 'comm.error.file.size',
  too_many: 'comm.error.file.many',
};

/**
 * Writing an announcement (board AnnouncementEdit; UJ-04.S1, S41): the content, the recipients with how many children and households
 * they are, the registration and the files; saved as a draft or published. A published one is changed with the same form: its audience
 * stays, and the families are told what changed. What was typed stays when a save is refused, also when someone else saved meanwhile.
 */
@Component({
  selector: 'sk-announcement-edit-page',
  imports: [Button, DateDots, Field, Icon, Input, NgTemplateOutlet, RouterLink],
  templateUrl: './edit.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AnnouncementEditPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CommApi);
  private readonly files = inject(Files);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  /** The announcement that is changed; a new one gets its ID here, before it is saved. */
  private id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  private readonly newId = crypto.randomUUID();

  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly fileMeta = fileMeta;
  protected readonly letterKind = AnnouncementKind.ANNOUNCEMENT_KIND_LETTER;
  protected readonly eventKind = AnnouncementKind.ANNOUNCEMENT_KIND_EVENT;
  protected readonly choice = AUDIENCE_CHOICE;

  protected readonly form = signal<GetAnnouncementFormResponse | undefined>(undefined);
  protected readonly item = signal<Announcement | undefined>(undefined);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly tried = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly stale = signal(false);
  protected readonly message = signal('');
  /** The message of a cancellation; it stays when she goes back and asks again, like the one of a change. */
  protected readonly farewell = signal('');
  /** The files being uploaded and the ones refused, by name. */
  protected readonly uploading = signal(0);
  protected readonly refused = signal<{ name: string; text: string } | undefined>(undefined);
  protected readonly search = signal('');
  protected readonly reach = signal('');
  /** The sheet that asks before the event is cancelled or the draft deleted. */
  protected readonly asking = signal<'' | 'cancel' | 'delete'>('');

  protected readonly event = computed(() => !!this.draft() && isEvent(this.draft()!));
  protected readonly published = computed(() => this.item()?.state === AnnouncementState.ANNOUNCEMENT_STATE_PUBLISHED);
  protected readonly heading = computed(() => {
    if (!this.published()) return this.i18n.t('comm.write');
    return this.i18n.t(this.event() ? 'comm.edit.event' : 'comm.edit.letter');
  });
  protected readonly errors = computed<Errors>(() => {
    const d = this.draft();
    return d && this.tried() ? checkDraft(d, this.published()).errors : {};
  });
  protected readonly dayName = computed(() => weekday(parseDate(this.draft()?.day ?? ''), this.i18n.locale()));
  protected readonly group = computed(() => this.draft()?.audience === AudienceKind.AUDIENCE_KIND_GROUP);
  /** The audiences to choose from; that of a colleague's draft is among them for the school admin who opens it. */
  protected readonly kinds = computed(() => {
    const kinds = this.form()?.kinds ?? [];
    const own = this.item()?.content?.audience?.kind;
    return own === undefined || kinds.includes(own) ? kinds : [...kinds, own];
  });
  protected readonly options = computed(() => {
    const [d, f] = [this.draft(), this.form()];
    if (d?.audience === AudienceKind.AUDIENCE_KIND_CLASSES) return f?.classes ?? [];
    return d?.audience === AudienceKind.AUDIENCE_KIND_LEVELS ? (f?.levels ?? []) : [];
  });
  /** The children of the group, and the ones the search finds that are not in it. */
  protected readonly members = computed(() => {
    const ids = this.draft()?.ids ?? [];
    // A child of the draft who can no longer be chosen (she left the school or the class) stays in the list, so it can be taken out.
    const all = this.form()?.students ?? [];
    const gone = (this.item()?.group ?? []).filter((g) => !all.some((s) => s.id === g.id));
    return [...all, ...gone]
      .filter((s) => ids.includes(s.id))
      .map((s) => ({ ...s, gone: gone.some((g) => g.id === s.id) }));
  });
  protected readonly found = computed(() => {
    const q = this.search().trim().toLowerCase();
    const ids = this.draft()?.ids ?? [];
    if (!q) return [];
    return (this.form()?.students ?? [])
      .filter((s) => !ids.includes(s.id) && s.name.toLowerCase().includes(q))
      .slice(0, 6);
  });
  protected readonly limits = computed(() => {
    const f = this.form();
    return { types: typeNames(f?.attachmentTypes ?? []), mb: f?.attachmentMaxMb ?? 0 };
  });
  protected readonly accept = computed(() => (this.form()?.attachmentTypes ?? []).join(','));
  private readonly audienceKey = computed(() => {
    const d = this.draft();
    if (!d || this.published() || Object.keys(audienceErrors({ ...d, group: 'x' })).length > 0) return '';
    return JSON.stringify([d.audience, d.ids]);
  });

  constructor() {
    void this.load();
    let latest = 0;
    effect(() => {
      const wanted = this.audienceKey();
      const call = ++latest;
      untracked(() => {
        this.reach.set('');
        if (!wanted) return;
        const audience = audienceOf({ ...this.draft()!, group: this.draft()!.group || '–' });
        this.api.count(audience, this.id).then(
          (n) => call === latest && this.reach.set(this.count(n.students, n.households)),
          (error: unknown) => call === latest && this.reach.set(refusal(this.i18n, error)),
        );
      });
    });
  }

  private async load(): Promise<void> {
    try {
      this.form.set(await this.api.form(this.session.view()));
      if (this.id) {
        const item = await this.api.get(this.id, this.session.view());
        if (!item.manages || item.state === AnnouncementState.ANNOUNCEMENT_STATE_CANCELLED) {
          await this.router.navigate(['/post/announcements', this.id], { replaceUrl: true });
          return;
        }
        this.item.set(item);
        this.draft.set(draftOf(item));
      } else {
        this.draft.set(emptyDraft(this.form()!));
      }
      this.failed.set(false);
    } catch {
      this.failed.set(true);
    }
  }

  private count(students: number, households: number): string {
    const kids = this.i18n.t(students === 1 ? 'comm.children.one' : 'comm.children.many', { n: students });
    const homes = this.i18n.t(households === 1 ? 'comm.households.one' : 'comm.households.many', { n: households });
    return `${kids} · ${homes}.`;
  }

  protected set(change: Partial<Draft>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected audience(kind: AudienceKind): void {
    this.search.set('');
    this.set({ audience: kind, ids: preset(this.form()!, kind) });
  }

  protected toggle(id: string, on: boolean): void {
    const ids = this.draft()!.ids.filter((x) => x !== id);
    this.set({ ids: on ? [...ids, id] : ids });
  }

  protected add(id: string): void {
    this.toggle(id, true);
    this.search.set('');
  }

  protected question(index: number, text: string): void {
    this.set({ questions: this.draft()!.questions.map((q, i) => (i === index ? text : q)) });
  }

  protected moreQuestions(): void {
    this.set({ questions: [...this.draft()!.questions, ''] });
  }

  protected async pick(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const chosen = [...(input.files ?? [])];
    input.value = '';
    this.refused.set(undefined);
    for (const file of chosen) {
      this.uploading.update((n) => n + 1);
      try {
        const stored = await this.files.upload(file);
        this.set({ files: [...this.draft()!.files, stored] });
      } catch (error) {
        const key = (error instanceof FileRefused && FILE_ERRORS[error.problem]) || 'comm.error.file.other';
        this.refused.set({ name: file.name, text: this.i18n.t(key, this.limits()) });
      } finally {
        this.uploading.update((n) => n - 1);
      }
    }
  }

  protected removeFile(file: Attachment): void {
    this.set({ files: this.draft()!.files.filter((f) => f.id !== file.id) });
  }

  protected async save(publish: boolean): Promise<void> {
    if (this.busy()) return;
    this.tried.set(true);
    const { content } = checkDraft(this.draft()!, this.published());
    if (!content) return;
    await this.send(async () => {
      const item = this.item();
      const saved = await this.api.save({
        id: item?.id ?? this.newId,
        version: item?.version ?? 0n,
        content,
        publish,
        message: this.message(),
      });
      const draft = saved.state === AnnouncementState.ANNOUNCEMENT_STATE_DRAFT;
      await this.router.navigate(draft ? ['/post/announcements'] : ['/post/announcements', saved.id]);
    });
  }

  protected cancelEvent(): Promise<void> {
    return this.send(async () => {
      await this.api.cancel(this.item()!, this.farewell());
      await this.router.navigate(['/post/announcements', this.item()!.id]);
    });
  }

  protected remove(): Promise<void> {
    return this.send(async () => {
      await this.api.remove(this.item()!);
      await this.router.navigate(['/post/announcements']);
    });
  }

  private async send(call: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await call();
    } catch (error) {
      // A family that answered meanwhile fixes the questions: the new state shows them as they are.
      // Somebody changed the new one already: it exists, and the new state is there to load.
      if (isStale(error)) this.id ||= this.newId;
      this.stale.set(isStale(error) || (error instanceof GrpcError && error.message === 'answered'));
      this.error.set(isStale(error) ? this.i18n.t('comm.error.stale') : refusal(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }

  /** *Neuen Stand laden*: what someone else saved replaces what was typed. */
  protected async reload(): Promise<void> {
    await this.load();
    if (this.failed()) return;
    this.stale.set(false);
    this.error.set('');
    this.tried.set(false);
    this.asking.set('');
  }

  protected ask(what: '' | 'cancel' | 'delete'): void {
    this.error.set('');
    this.stale.set(false);
    this.asking.set(what);
  }
}
