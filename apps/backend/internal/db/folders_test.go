package db

import (
	"context"
	"testing"
)

// The viewer tells a reader which file they are looking at, and a Source key
// is 32 characters of hex that names nothing: the label is the Folder's name
// from the admin page plus the path below its root.
func TestPhotosAreLabelledWithTheirFolder(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	now := at("2026-01-01T00:00:00Z")
	src := &Source{
		Key: "src1", Name: "NAS photos", Type: "local", Location: "/media/nas",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.CreateSource(ctx, src); err != nil {
		t.Fatalf("create source: %v", err)
	}
	p := photo("one", "2026-08-20T10:00:00", func(p *Photo) {
		p.Storage.Path = "src1/galleries/Fairphone/PXL_1.jpg"
	})
	mustUpsert(t, s, p)

	got, err := s.GetPhoto(ctx, "reader", "one")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Folder != "NAS photos" || got.FolderPath != "galleries/Fairphone/PXL_1.jpg" {
		t.Errorf("folder = %q, path = %q", got.Folder, got.FolderPath)
	}

	// A page of the feed carries it too: the viewer opens from the list and
	// never asks for the row again.
	page, _, err := s.PhotosFiltered(ctx, "reader", at("2026-01-01T00:00:00Z"),
		at("2027-01-01T00:00:00Z"), 10, "", PhotoFilter{})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(page) != 1 || page[0].Folder != "NAS photos" {
		t.Fatalf("page = %+v", page)
	}

	// Renaming the Folder relabels every photo in it, with no reindex: the
	// name is read on the way out, not copied onto the row.
	src.Name = "Fotos"
	if err := s.ReplaceSource(ctx, src); err != nil {
		t.Fatalf("rename: %v", err)
	}
	got, err = s.GetPhoto(ctx, "reader", "one")
	if err != nil {
		t.Fatalf("get after rename: %v", err)
	}
	if got.Folder != "Fotos" {
		t.Errorf("folder = %q, want Fotos", got.Folder)
	}
}

// A row from before Sources existed, or one whose Folder has been removed,
// has no name to show. It keeps its whole path rather than being given the
// bare key as if that were a folder somebody had named.
func TestAPhotoOutsideAnyKnownFolderKeepsItsWholePath(t *testing.T) {
	names := map[string]string{"src1": "NAS photos"}
	for _, tc := range []struct {
		path, folder, inside string
	}{
		{"src1/a/b.jpg", "NAS photos", "a/b.jpg"},
		{"src1/b.jpg", "NAS photos", "b.jpg"},
		{"gone/a/b.jpg", "", "gone/a/b.jpg"},
		{"legacy.jpg", "", "legacy.jpg"},
		{"", "", ""},
	} {
		folder, inside := folderOf(tc.path, names)
		if folder != tc.folder || inside != tc.inside {
			t.Errorf("folderOf(%q) = %q, %q; want %q, %q",
				tc.path, folder, inside, tc.folder, tc.inside)
		}
	}
}
