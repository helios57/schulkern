import { DOCUMENT, Injectable, inject } from '@angular/core';
import { Attachment } from '../../../gen/schulkern/comm/v1/announcements';
import { PageOwner } from '../../core/page-owner';

const PATH = '/api/comm/attachments';

/** Where the files of the messages are (slice 8A.3). */
export const MESSAGE_FILES = '/api/comm/message-files';

/** The longest side of a photo. */
const MAX_PIXELS = 2000;

/** Why the server refused a file: the type or the size, too many waiting files, a full volume, or anything else. */
export type FileProblem = 'type' | 'size' | 'too_many' | 'other';

export class FileRefused extends Error {
  constructor(readonly problem: FileProblem) {
    super(problem);
  }
}

/** The files of the announcements and messages: uploaded before the text is saved, and handed to the browser's download. */
@Injectable()
export class Files {
  private readonly document = inject(DOCUMENT);
  private readonly owner = inject(PageOwner);

  async upload(file: File, path = PATH): Promise<Attachment> {
    const answer = await this.send(`${path}?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file });
    if (answer.status === 201) {
      const f = (await answer.json()) as { id: string; name: string; content_type: string; size: number };
      return { id: f.id, name: f.name, contentType: f.content_type, size: BigInt(f.size) };
    }
    const problem = ((await answer.json().catch(() => ({}))) as { error?: string }).error;
    throw new FileRefused(problem === 'type' || problem === 'size' || problem === 'too_many' ? problem : 'other');
  }

  /**
   * A photo is drawn again before it is sent, at most 2000 pixels wide or high: that drops everything the camera wrote into the file, such
   * as the place, and keeps a letter small. `allowed` are the formats of the school; `name` is the one it gets, without its ending.
   */
  async uploadPhoto(file: File, allowed: readonly string[], path = PATH, name = 'photo'): Promise<Attachment> {
    const image = await createImageBitmap(file).catch(() => {
      throw new FileRefused('type');
    });
    const scale = Math.min(1, MAX_PIXELS / Math.max(image.width, image.height));
    const canvas = this.document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(image.width * scale));
    canvas.height = Math.max(1, Math.round(image.height * scale));
    canvas.getContext('2d')!.drawImage(image, 0, 0, canvas.width, canvas.height);
    image.close();
    const type = allowed.includes('image/jpeg') ? 'image/jpeg' : 'image/png';
    const drawn = await new Promise<Blob | null>((done) => canvas.toBlob(done, type, 0.85));
    if (!drawn) throw new FileRefused('other');
    return this.upload(new File([drawn], name + (type === 'image/jpeg' ? '.jpg' : '.png'), { type }), path);
  }

  async blob(id: string, path = PATH): Promise<Blob> {
    const answer = await this.send(`${path}/${id}`, {});
    if (!answer.ok) throw new Error(`the file answered ${answer.status}`);
    return answer.blob();
  }

  async open(file: Attachment, path = PATH): Promise<void> {
    this.save(await this.blob(file.id, path), file.name);
  }

  /** A request with the session cookie; when it has run out, the refresh cookie renews it once (as in core/rpc). */
  private async send(path: string, init: RequestInit): Promise<Response> {
    const answer = await this.owner.fetch(path, init);
    if (answer.status !== 401 || !(await this.owner.fetch('/auth/refresh', { method: 'POST' })).ok) return answer;
    return this.owner.fetch(path, init);
  }

  /** Hands data to the browser's download under a name. */
  save(data: Blob, name: string): void {
    const url = URL.createObjectURL(data);
    const link = this.document.createElement('a');
    link.href = url;
    link.download = name;
    link.click();
    URL.revokeObjectURL(url);
  }
}
