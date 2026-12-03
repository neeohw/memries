export type SourceType = 'local' | 'webdav';

/** An admin-managed folder whose photos are indexed into one Owner's library. */
export interface Source {
  id: string;
  name: string;
  type: SourceType;
  location: string;
  username?: string;
  hasPassword: boolean;
  /** Regexes matched against each folder's path below the source root. */
  excludes: string[];
  /** The one folder readers upload into (ADR 0033). */
  acceptUploads: boolean;
  updatedAt: string;
}

export interface SourceInput {
  name: string;
  type: SourceType;
  location: string;
  username?: string;
  /** Omitted on edit to keep the stored password. */
  password?: string;
  excludes?: string[];
  /** Local folders only; ticking it moves the flag here from any other. */
  acceptUploads?: boolean;
}

/** One folder in a dry run's tree (ADR 0027). */
export interface FolderPreviewNode {
  name: string;
  /** Path below the folder's root; empty for the root itself. */
  path: string;
  /** Photos directly inside; total counts the whole subtree. */
  photos: number;
  total: number;
  /** The exclude pattern that keeps this folder out, if any. */
  excluded?: string;
  children: FolderPreviewNode[];
  /** Children left out to keep the answer bounded. */
  more: number;
}

/** What a scan of an unsaved folder form would find, having written nothing. */
export interface FolderPreview {
  name: string;
  location: string;
  photos: number;
  skipped: number;
  others: number;
  folders: number;
  /** A bound was reached. */
  truncated: boolean;
  /**
   * Which bound: 'time' or 'files' make every count a floor, 'nodes' leaves
   * the counts exact and only the tree short. Empty when nothing was hit, or
   * when the server named a bound this client does not know.
   */
  truncatedBy: 'time' | 'files' | 'nodes' | '';
  tree: FolderPreviewNode | null;
}

export interface Me {
  email: string;
  name: string;
  /** Whether this address is in `admins.emails`, the one authorization bit
   * Memries still decides for itself (ADR 0032). */
  admin: boolean;
  /** 'en', 'nl', or empty to follow the browser (ADR 0021). */
  locale: string;
  /** Where the authenticating proxy's sign-out lives, when it has one.
   * Empty means the Account page offers no sign-out: there is no session
   * here to end, so inventing a button would be a lie (ADR 0032). */
  logoutUrl: string;
}
