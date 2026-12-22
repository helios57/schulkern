import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { AudienceStudent, MissingConsent } from '../../../gen/schulkern/comm/v1/announcements';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import type { DraftPhoto } from './draft';
import { FileRefused, Files } from './files';
import { CommPhoto } from './photo';

/**
 * *Fotos* in the form of an announcement (board AnnouncementEdit; UJ-04.S5): the photos with the children one recognises, or the word that
 * there are none. Publishing stops for a child without consent; then the card names her and offers to take the photo out of the series.
 */
@Component({
  selector: 'sk-photos-card',
  imports: [Button, Chip, CommPhoto, Field, Icon, Input],
  templateUrl: './photos-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhotosCard {
  readonly photos = input.required<readonly DraftPhoto[]>();
  readonly students = input.required<readonly AudienceStudent[]>();
  readonly missing = input<readonly MissingConsent[]>([]);
  /** The formats the school allows. */
  readonly types = input.required<readonly string[]>();
  readonly changed = output<readonly DraftPhoto[]>();
  protected readonly i18n = inject(I18n);
  private readonly files = inject(Files);
  protected readonly value = value;
  protected readonly checked = checked;
  /** Publishing was tried and a photo says nothing about who is on it. */
  readonly unsaid = input(false);
  readonly uploading = signal(false);
  protected readonly refused = signal<{ name: string; type: boolean } | undefined>(undefined);
  /** The photo whose children she is marking, and what she types to find one. */
  protected readonly marking = signal('');
  protected readonly search = signal('');
  protected readonly removed = signal('');

  /** The photos that stop the letter: "Alina Tanner auf Foto 3, Publikum «Klasse»". */
  protected readonly stops = computed(() =>
    this.photos().flatMap((p, i) => {
      const of = this.missing().filter(
        (m) => m.attachmentId === p.id && p.children.some((c) => c.name === m.studentName),
      );
      if (of.length === 0) return [];
      return [{ id: p.id, n: i + 1, names: of.map((m) => m.studentName).join(', '), audience: of[0]!.audienceName }];
    }),
  );
  protected readonly found = computed(() => {
    const q = this.search().trim().toLowerCase();
    const children = this.photos().find((p) => p.id === this.marking())?.children ?? [];
    if (!q) return [];
    return this.students()
      .filter((s) => !children.some((c) => c.id === s.id) && s.name.toLowerCase().includes(q))
      .slice(0, 6);
  });

  protected blocks(p: DraftPhoto, name: string): boolean {
    return this.missing().some((m) => m.attachmentId === p.id && m.studentName === name);
  }

  protected mark(id: string): void {
    this.search.set('');
    this.marking.update((now) => (now === id ? '' : id));
  }

  private put(id: string, change: (now: DraftPhoto) => Partial<DraftPhoto>): void {
    this.changed.emit(this.photos().map((p) => (p.id === id ? { ...p, ...change(p) } : p)));
  }

  /** *Man erkennt kein Kind*. */
  protected nobody(id: string, nobody: boolean): void {
    this.put(id, () => ({ nobody }));
  }

  protected tag(id: string, s: AudienceStudent): void {
    this.search.set('');
    this.put(id, (p) => ({ nobody: false, children: [...p.children, { id: s.id, name: s.name }] }));
  }

  protected untag(id: string, child: string): void {
    this.put(id, (p) => ({ children: p.children.filter((c) => c.id !== child) }));
  }

  protected remove(id: string, n: number): void {
    this.removed.set(this.i18n.t('comm.photos.removed', { n }));
    this.changed.emit(this.photos().filter((p) => p.id !== id));
  }

  protected async pick(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const chosen = [...(input.files ?? [])];
    input.value = '';
    await this.add(chosen);
  }

  /** Takes pictures in, each drawn again without what the camera wrote into it; the form hands over those she adds as files. */
  async add(chosen: readonly File[]): Promise<void> {
    this.refused.set(undefined);
    this.removed.set('');
    this.uploading.set(true);
    const added: DraftPhoto[] = [];
    for (const file of chosen) {
      try {
        added.push({ id: (await this.files.uploadPhoto(file, this.types())).id, nobody: false, children: [] });
      } catch (error) {
        this.refused.set({ name: file.name, type: error instanceof FileRefused && error.problem === 'type' });
      }
    }
    this.uploading.set(false);
    if (added.length > 0) this.changed.emit([...this.photos(), ...added]);
  }
}
