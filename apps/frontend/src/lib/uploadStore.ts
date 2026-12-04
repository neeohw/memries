/**
 * Uploads the server holds part of, remembered across visits (ADR 0033).
 *
 * Android kills a tab it has frozen when memory runs short, and with it the
 * File objects. A File cannot be kept — copying a two-gigabyte video into
 * browser storage to survive that would cost the phone the space twice — so
 * what is kept is enough to recognise the file when the reader picks it
 * again: its name, size and modification time, and the upload id the server
 * knows it by. The upload then continues from where the server got to.
 */

export type SavedUpload = {
  id: string;
  session: string;
  name: string;
  size: number;
  lastModified: number;
};

const KEY = 'memries.uploads.pending';

export function loadSaved(): SavedUpload[] {
  try {
    const raw = localStorage.getItem(KEY);
    const list = raw ? (JSON.parse(raw) as unknown) : [];
    return Array.isArray(list)
      ? list.filter(
          (u): u is SavedUpload =>
            typeof u === 'object' &&
            u !== null &&
            typeof (u as SavedUpload).id === 'string' &&
            typeof (u as SavedUpload).name === 'string' &&
            typeof (u as SavedUpload).size === 'number',
        )
      : [];
  } catch {
    return [];
  }
}

function store(list: SavedUpload[]) {
  try {
    if (list.length === 0) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, JSON.stringify(list));
  } catch {
    // Storage full or refused: resuming after a killed tab is lost, an
    // upload in this tab is not.
  }
}

export function saveUpload(upload: SavedUpload) {
  store([...loadSaved().filter((u) => u.id !== upload.id), upload]);
}

export function forgetUpload(id: string) {
  store(loadSaved().filter((u) => u.id !== id));
}

/** The saved upload this file continues, if the reader picked it again. */
export function findSaved(
  file: { name: string; size: number; lastModified: number },
  saved: readonly SavedUpload[],
): SavedUpload | undefined {
  return saved.find(
    (u) => u.name === file.name && u.size === file.size && u.lastModified === file.lastModified,
  );
}
