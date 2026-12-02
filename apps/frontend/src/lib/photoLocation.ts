/**
 * Where a photo's file sits, as one line for the viewer.
 *
 * A reader who wants to find the file on disk knows the Folder by the name it
 * was given on the admin page, not by the Source key that starts its storage
 * path, so the server sends the name and the path below that Folder's root
 * (ADR 0013) and this joins them. The separator is the one the viewer's own
 * header already uses between a date and a time.
 *
 * Empty when the server sent neither, which is a row indexed before Folders
 * existed: the viewer then shows nothing rather than an empty pill.
 */
export function photoLocation(
  photo: { folder?: string; folderPath?: string } | null | undefined,
): string {
  const folder = photo?.folder?.trim() ?? '';
  const path = photo?.folderPath?.trim() ?? '';
  if (!folder) return path;
  if (!path) return folder;
  return `${folder} · ${path}`;
}
