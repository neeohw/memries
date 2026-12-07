/**
 * Interface copy, English first (ADR 0021).
 *
 * `en` is the source of truth and its shape is the `Messages` type, so a key
 * added here and forgotten in `nl.ts` is a compile error rather than an
 * English word appearing mid-sentence in a Dutch interface.
 *
 * Placeholders are `{named}`. A message that varies by count has `.one` and
 * `.other` forms chosen through `Intl.PluralRules`, because "1 photos" is the
 * kind of thing nobody notices until a reader does.
 */
export const en = {
  app: {
    name: 'Memries',
    signOut: 'Sign out',
    loading: 'Loading',
    unreachableTitle: 'We could not reach the server',
    unreachableBody: 'Check that Memries is running, then retry.',
    noIdentityTitle: 'Memries does not know who you are',
    noIdentityBody:
      'Sign-in happens in the proxy in front of Memries, and it did not pass your identity through. An admin can check that it is configured to.',
    retry: 'Try again',
  },
  nav: {
    main: 'Main',
    memories: 'Memories',
    albums: 'Albums',
    favorites: 'Favorites',
  },
  timeline: {
    heading: 'Your memries',
    empty: 'No memories here yet.',
    loadingMore: 'Loading more memories…',
    backToToday: 'Back to today',
    currentPeriod: 'Current period',
    filter: 'Filter',
    jumpToDate: 'Jump to date',
    /**
     * The "there is more here" affordance under a sampled year (ADR 0031).
     * The count arrives already through `Intl.NumberFormat` — 11000 is not
     * how anyone writes eleven thousand — and the phrase does not inflect,
     * so it needs no plural forms.
     */
    showAllInPeriod: '{count} more in {period} — zoom in',
    zoomGroup: 'Timeline zoom',
    zoomIn: 'Zoom in, group by a shorter period',
    zoomOut: 'Zoom out, group by a longer period',
    zoomInTitle: 'Zoom in (Ctrl + scroll)',
    zoomOutTitle: 'Zoom out (Ctrl + scroll)',
    groupedBy: 'Grouped by {level}',
    zoomInTo: 'Zoom in to {nouns}',
    level: {
      year: 'Year',
      month: 'Month',
      week: 'Week',
    },
    levelPlural: {
      year: 'years',
      month: 'months',
      week: 'weeks',
    },
  },
  photo: {
    videoUnsupported:
      'This browser cannot play this clip. Safari plays it, or download the original.',
    videoMuted: 'Started muted — your browser blocked sound. Unmute below.',
    videoDownload: 'Download the original',
    open: 'Open photo, {when}',
    openFavorited: 'Open favorited photo, {when}',
    select: 'Select photo, {when}',
    deselect: 'Deselect photo, {when}',
    favorited: 'favorited',
    position: '{index} of {total}',
    previous: 'Previous photo',
    next: 'Next photo',
    close: 'Close photo',
    actions: 'Photo actions',
    openOriginal: 'Open the original in a new tab',
    fallbackName: 'Photo',
  },
  selection: {
    count: {
      one: '{count} selected',
      other: '{count} selected',
    },
    toolbar: 'Selected photos',
    clear: 'Clear selection',
    addToFavorites: 'Add to favorites',
    removeFromFavorites: 'Remove from favorites',
    addToAlbum: 'Add to album',
    newAlbum: 'New album',
    newAlbumName: 'New album name',
    create: 'Create',
    albumOfPhotos: {
      one: 'Album of {count} photo',
      other: 'Album of {count} photos',
    },
  },
  albums: {
    heading: 'Albums',
    fallbackName: 'Album',
    empty: 'No albums yet.',
    newAlbum: 'New album',
    name: 'Album name',
    namePlaceholder: 'Family photos',
    create: 'Create',
    cancel: 'Cancel',
    creating: 'Creating album…',
    backToAlbums: 'Back to albums',
    download: 'Download album',
    emptyAlbum: 'No photos in this album yet.',
    photoCount: {
      one: '{count} photo',
      other: '{count} photos',
    },
    open: 'Open album {name}, {count}',
    select: 'Select album {name}',
    deselect: 'Deselect album {name}',
    selectWithCount: 'Select album {name}, {count}',
    deselectWithCount: 'Deselect album {name}, {count}',
    toolbar: 'Selected albums',
    deleteCount: {
      one: 'Delete {count} album',
      other: 'Delete {count} albums',
    },
    removeFromAlbum: 'Remove from album',
  },
  favorites: {
    heading: 'Favorites',
    emptyTitle: 'Nothing favorited yet',
    emptyBody:
      'Tap the heart on a photo you love and it will gather here, like a little private album.',
    count: {
      one: '{count} memory',
      other: '{count} memories',
    },
  },
  indexing: {
    opening: 'Opening your library…',
  },
  scan: {
    title: 'Scanning',
    queued: 'Queued…',
    looking: 'Looking through the folders…',
    counted: '{processed} of {discovered} files',
    progress: 'Scan progress',
    done: 'Scan finished',
    summary: '{indexed} added · {skipped} unchanged',
    whichFailed: 'Which files could not be read',
    failuresLoading: 'Looking up which ones…',
    failuresUnavailable: 'The list of failures could not be loaded.',
    failuresGone: 'No details were recorded for this run.',
    failedFolder: '{path} (the whole folder)',
    stop: 'Stop the scan',
    stopping: 'Stopping…',
    failedCount: {
      one: '{count} file could not be read',
      other: '{count} files could not be read',
    },
    stopped: 'The scan stopped before it finished.',
  },
  admin: {
    // The gear's label. It opens the admin area, which is the Folders page
    // (ADR 0024) — server configuration itself lives in memries.yaml.
    open: 'Server settings',
  },
  upload: {
    // Every reader may upload; the button is absent until an admin chooses
    // the folder that receives uploads (ADR 0033).
    button: 'Upload photos',
    dropHint: 'Drop photos and videos to add them',
    panelTitle: 'Uploads',
    summary: '{done} of {total} added',
    failedCount: {
      one: '{count} not added',
      other: '{count} not added',
    },
    close: 'Close',
    cancel: 'Stop',
    cancelNamed: 'Stop uploading {name}',
    albumNote: 'Everything from this upload is in your “Last upload” album.',
    state: {
      queued: 'Waiting',
      uploading: 'Uploading',
      paused: 'Paused — carries on when the connection or this tab is back',
      indexing: 'Adding to the library',
      interrupted: 'Interrupted. Choose this file again to carry on where it stopped.',
      added: 'Added',
      duplicate: 'Already in the library',
      failed: 'Not added',
    },
    error: {
      off: 'Uploads are off. An admin can turn them on for one folder.',
      unsupported: 'Not a photo or video Memries can show.',
      tooLarge: 'Larger than 2 GB.',
      noSpace: 'The server is out of space.',
      unreadable: 'The file could not be read as a photo or video.',
      network: 'The connection dropped. Try this one again.',
      failed: 'Something went wrong on the server.',
    },
  },
  folders: {
    intro:
      'Photos in these folders appear in the shared library. Originals stay where they are; thumbnails are made once and kept on this server.',
    loading: 'Loading folders…',
    loadError: 'We could not load the folder list.',
    whereLegend: 'Where are the photos?',
    usernamePlaceholder: 'user',
    connected: {
      one: '{count} connected',
      other: '{count} connected',
    },
    heading: 'Folders',
    add: 'Add folder',
    connect: 'Connect folder',
    cancel: 'Cancel',
    edit: 'Edit',
    remove: 'Remove',
    removeConfirm: 'Remove and hide its photos',
    removing: 'Removing…',
    scanNow: 'Scan now',
    editNamed: 'Edit {name}',
    checking: 'Checking connection…',
    save: 'Save',
    scanning: 'Scanning…',
    empty: 'No photo folders are connected yet.',
    name: 'Name',
    optional: '(optional)',
    namePlaceholder: 'Family photos',
    username: 'Username',
    password: 'Password',
    passwordKeep: 'Leave blank to keep',
    signedInAs: 'Signed in as {username}',
    typeLocal: 'On this server',
    typeWebdav: 'WebDAV',
    labelLocal: 'Server folder',
    labelWebdav: 'WebDAV',
    locationLocal: 'Folder',
    rootLabel: 'Inside:',
    locationWebdav: 'URL',
    hintLocal:
      'This server reads photos under {root} and nowhere else. Leave this empty to add the whole folder, or name a folder inside it. Mount a network share there first to add one.',
    hintLocalOutside:
      'This folder is outside {roots}, the only folders this server may read. Saving it will fail until MEMRIES_SOURCE_ROOTS includes it.',
    hintWebdav: 'Nextcloud, ownCloud, Synology, or any WebDAV server.',
    acceptUploads: 'Receive uploads here',
    acceptUploadsHelp:
      'What readers upload is saved in upload/ inside this folder, in a folder per day it was taken: upload/2026/05/04/. One folder receives uploads; ticking this moves it here.',
    receivesUploads: 'Receives uploads',
    excludeTitle: 'Skip folders',
    excludeTitleNamed: 'Skip folders inside {folder}',
    excludeHelp:
      "These patterns apply to this folder only. Each is a regular expression matched against a subfolder's path below it: a match is never read, and photos already indexed from it leave the library on the next scan.",
    excludeAdd: 'Add',
    excludeField: 'Pattern to skip',
    excludeStop: 'Stop skipping {pattern}',
    excludeInvalid: 'That is not a valid expression.',
    excludeDuplicate: 'That pattern is already in the list.',
    dryRun: 'Preview',
    dryRunning: 'Looking…',
    dryRunHint: 'Count what is in there before connecting it. Nothing is saved.',
    dryRunSlow: 'Counting. A network folder can take a minute or two.',
    previewTitle: 'What a scan would add',
    previewPhotosLabel: 'Photos',
    previewFoldersLabel: 'Folders',
    previewSkippedLabel: 'Skipped',
    previewOthersLabel: 'Other files',
    previewEmpty: 'No photos in this folder.',
    previewTruncated: 'Stopped before the end, so the real counts are higher.',
    previewTruncatedTime:
      'It ran out of time before the end, so the real counts are higher. A folder on a network share is slow to walk.',
    previewTruncatedFiles:
      'It reached its file limit before the end, so the real counts are higher. This folder may be wider than you meant.',
    previewTruncatedNodes:
      'Every photo was counted; there are too many folders to draw them all, so the tree below leaves some out.',
    previewSkippedNote: 'Skipped photos sit in folders your patterns leave out.',
    previewExcludedBy: 'skipped by {pattern}',
    previewDirect: {
      one: '{count} photo directly in this folder',
      other: '{count} photos directly in this folder',
    },
    previewMore: {
      one: '{count} more folder',
      other: '{count} more folders',
    },
    previewExpand: 'Show the folders in {name}',
    previewCollapse: 'Hide the folders in {name}',
  },
  account: {
    heading: 'Account',
    open: 'Account settings',
    signedInAs: 'Signed in as',
    languageTitle: 'Language',
    languageHelp: 'Dates and times follow the language you choose here.',
    appearanceTitle: 'Appearance',
    signOutTitle: 'Session',
  },
  language: {
    label: 'Language',
    systemShort: 'Auto',
    system: 'Match my browser',
    en: 'English',
    nl: 'Nederlands',
  },
  edit: {
    editDate: 'Change date',
    dateTitle: 'When was this taken?',
    dateHelp:
      'Written into the file itself, so it stays right after a rescan. The clock is the one the timeline shows.',
    dateLabel: 'Date and time',
    save: 'Save',
    saving: 'Saving…',
    cancel: 'Cancel',
    delete: 'Delete',
    deleteTitle: {
      one: 'Delete this photo?',
      other: 'Delete {count} photos?',
    },
    deleteTitleVideo: {
      one: 'Delete this video?',
      other: 'Delete {count} videos?',
    },
    deleteTitleMixed: {
      one: 'Delete this item?',
      other: 'Delete {count} photos and videos?',
    },
    deleteBody:
      'It leaves the library for everyone. You can restore it from Deleted items for {days} days; after that it is removed from the disk.',
    deleting: 'Deleting…',
    refused: {
      one: '{count} could not be deleted: its folder cannot be written to from here.',
      other: '{count} could not be deleted: their folder cannot be written to from here.',
    },
    failed: 'That did not work: {message}',
  },
  trash: {
    heading: 'Deleted items',
    intro:
      'Deleted photos stay here for {days} days, then they are removed from the disk. Tap photos to select them.',
    soonest: {
      one: 'The oldest goes in {count} day.',
      other: 'The oldest goes in {count} days.',
    },
    soonestToday: 'The oldest goes today.',
    items: {
      one: '{count} item',
      other: '{count} items',
    },
    open: 'Open deleted items, {count}',
    back: 'Back to folders',
    toolbar: 'Selected deleted items',
    selectAll: 'Select all',
    empty: 'Nothing deleted.',
    loadError: 'Could not load the deleted items.',
    restore: 'Restore',
    restoring: 'Restoring {done} of {count}…',
    purge: 'Delete now',
    purging: 'Deleting {done} of {count}…',
    purgeConfirm: 'Delete for good',
    purgeQuestion: 'This removes the files from the disk. It cannot be undone.',
    failed: {
      one: '{count} did not work: {message}',
      other: '{count} did not work, the first: {message}',
    },
  },
  errors: {
    generic: 'Something went wrong.',
  },
} as const;

/**
 * The shape of a catalogue: English's keys, with the values widened to
 * `string`.
 *
 * `as const` above freezes each value to its own literal type, which is what
 * makes a missing key an error — but without widening here, Dutch could only
 * ever repeat the English words.
 */
type Widen<T> = { [K in keyof T]: T[K] extends string ? string : Widen<T[K]> };

export type Messages = Widen<typeof en>;
