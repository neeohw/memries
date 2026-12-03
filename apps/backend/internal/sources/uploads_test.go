package sources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/memries/memries/internal/db"
)

func TestOnlyALocalFolderWithoutAHidingExcludeAcceptsUploads(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	reg := newRegistry(t, repo)
	root := filepath.Join(reg.Roots[0], "photos")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, _, err := reg.UploadFolder(ctx); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("no flagged folder: want ErrNotFound, got %v", err)
	}

	for _, pattern := range []string{"^upload$", "^upload/", `/\d\d$`} {
		_, err := reg.Create(ctx, Input{Type: TypeLocal, Location: root, AcceptUploads: true, Excludes: []string{pattern}})
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("exclude %q hides uploads: want ErrInvalid, got %v", pattern, err)
		}
	}
	// An exclude elsewhere is fine.
	v, err := reg.Create(ctx, Input{Type: TypeLocal, Location: root, AcceptUploads: true, Excludes: []string{"^@eaDir"}})
	if err != nil {
		t.Fatal(err)
	}
	if !v.AcceptUploads {
		t.Fatalf("view does not say it accepts uploads: %+v", v)
	}
	id, got, err := reg.UploadFolder(ctx)
	if err != nil || id != v.ID || got != root {
		t.Fatalf("upload folder = %q %q %v, want %q %q", id, got, err, v.ID, root)
	}

	if err := acceptsUploads(TypeWebDAV, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("webdav: want ErrInvalid, got %v", err)
	}
}
