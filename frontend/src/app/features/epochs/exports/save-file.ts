import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';

/** Hands a file from the server to the browser's download (an anchor on a blob), under the name the server chose. */
export function saveFile(doc: Document, file: ExportFile): void {
  const url = URL.createObjectURL(new Blob([file.data.slice()], { type: file.contentType }));
  const link = doc.createElement('a');
  link.href = url;
  link.download = file.fileName;
  link.click();
  URL.revokeObjectURL(url);
}
