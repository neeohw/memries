package db

import (
	"context"
	"strings"
)

// A Photo's storage path is "<Source key>/<path inside the Source>"
// (ADR 0013). The key is an identifier nobody typed and nobody recognises, so
// what a reader is shown instead is the Folder's name from the admin page and
// the path below that Folder's root.
//
// Both are read from the sources table on the way out rather than stored on
// the row: a Folder that is renamed renames the label under every photo it
// holds, with no reindex, and a Folder whose location moved had its prefix
// rewritten already (RelocatePhotoPrefix).

// folderNames maps a Source key to the name it was given. The table holds a
// handful of rows — one per Folder on the admin page — so this is one small
// query per photo query rather than anything worth caching.
func (s *Store) folderNames(ctx context.Context) (map[string]string, error) {
	rows, err := s.query(ctx, `SELECT key, name FROM sources`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err != nil {
			return nil, err
		}
		names[key] = name
	}
	return names, rows.Err()
}

// labelFolder fills Folder and FolderPath on one Photo.
func (s *Store) labelFolder(ctx context.Context, p *Photo) error {
	if p == nil {
		return nil
	}
	names, err := s.folderNames(ctx)
	if err != nil {
		return err
	}
	p.Folder, p.FolderPath = folderOf(p.Storage.Path, names)
	return nil
}

// labelFolders fills them on a page, reading the Folder names once.
func (s *Store) labelFolders(ctx context.Context, photos []Photo) error {
	if len(photos) == 0 {
		return nil
	}
	names, err := s.folderNames(ctx)
	if err != nil {
		return err
	}
	for i := range photos {
		photos[i].Folder, photos[i].FolderPath = folderOf(photos[i].Storage.Path, names)
	}
	return nil
}

// folderOf splits a storage path into the Folder's name and the path inside
// it.
//
// A path whose first segment is not a Folder this catalog knows — a row
// indexed before Sources existed, or one whose Folder has since been removed
// — is given no name and keeps its whole path. Showing the bare key as if it
// were a folder name would be worse than showing none: it is 32 characters of
// hex that names nothing the reader has ever seen.
func folderOf(path string, names map[string]string) (folder, inside string) {
	key, rest, ok := strings.Cut(path, "/")
	if !ok {
		return "", path
	}
	name, known := names[key]
	if !known {
		return "", path
	}
	return name, rest
}
