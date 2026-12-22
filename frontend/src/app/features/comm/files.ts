import { DOCUMENT, Injectable, inject } from '@angular/core';
import { Attachment } from '../../../gen/schulkern/comm/v1/announcements';

const PATH = '/api/comm/attachments';

/** Why the server refused a file: the type or the size, too many waiting files, a full volume, or anything else. */
export type FileProblem = 'type' | 'size' | 'too_many' | 'other';

export class FileRefused extends Error {
  constructor(readonly problem: FileProblem) {
    super(problem);
  }
}

const refresh = () => fetch('/auth/refresh', { method: 'POST', credentials: 'same-origin', cache: 'no-store' });

/** A request with the session cookie; when it has run out, the refresh cookie renews it once (as in core/rpc). */
async function send(path: string, init: RequestInit): Promise<Response> {
  const go = () => fetch(path, { credentials: 'same-origin', cache: 'no-store', ...init });
  const answer = await go();
  return answer.status === 401 && (await refresh()).ok ? go() : answer;
}

/** The files of the announcements: uploaded before the announcement is saved, and handed to the browser's download. */
@Injectable()
export class Files {
  private readonly document = inject(DOCUMENT);

  async upload(file: File): Promise<Attachment> {
    const answer = await send(`${PATH}?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file });
    if (answer.status === 201) {
      const f = (await answer.json()) as { id: string; name: string; content_type: string; size: number };
      return { id: f.id, name: f.name, contentType: f.content_type, size: BigInt(f.size) };
    }
    const problem = ((await answer.json().catch(() => ({}))) as { error?: string }).error;
    throw new FileRefused(problem === 'type' || problem === 'size' || problem === 'too_many' ? problem : 'other');
  }

  async blob(id: string): Promise<Blob> {
    const answer = await send(`${PATH}/${id}`, {});
    if (!answer.ok) throw new Error(`the file answered ${answer.status}`);
    return answer.blob();
  }

  async open(file: Attachment): Promise<void> {
    this.save(await this.blob(file.id), file.name);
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
