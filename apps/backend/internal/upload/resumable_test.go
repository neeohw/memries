package upload

import (
	"bytes"
	"context"
	"errors"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// dropAfter is a body that breaks after n bytes, like a phone whose tab was
// frozen mid-chunk.
type dropAfter struct {
	r io.Reader
	n int
}

func (d *dropAfter) Read(p []byte) (int, error) {
	if d.n <= 0 {
		return 0, errors.New("connection reset")
	}
	if len(p) > d.n {
		p = p[:d.n]
	}
	n, err := d.r.Read(p)
	d.n -= n
	return n, err
}

func begin(t *testing.T, f *fixture, name string, body []byte) Pending {
	t.Helper()
	p, err := f.svc.Begin(context.Background(), Request{Owner: "reader", Session: "s1", Name: name,
		Size: int64(len(body)), Modified: time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChunksArriveAcrossDropsAndARestart(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{120, 30, 200, 255})
	p := begin(t, f, "a.jpg", body)
	if p.Offset != 0 || p.Size != int64(len(body)) {
		t.Fatalf("begin %+v", p)
	}

	// First chunk drops halfway: what arrived is kept.
	half := len(body) / 2
	got, res, err := f.svc.Append(ctx, "reader", p.ID, 0, &dropAfter{r: bytes.NewReader(body), n: half / 2}, int64(half))
	if !errors.Is(err, ErrIncomplete) || res != nil || got.Offset != int64(half/2) {
		t.Fatalf("dropped chunk: %+v %v %v", got, res, err)
	}

	// The server restarts: a new Service over the same disk picks it up.
	restarted := &Service{Folders: f.svc.Folders, Catalog: f.svc.Catalog, Indexer: f.svc.Indexer,
		Log: f.svc.Log, FreeSpace: f.svc.FreeSpace}
	st, err := restarted.Status(ctx, "reader", p.ID)
	if err != nil || st.Offset != int64(half/2) {
		t.Fatalf("status after restart: %+v %v", st, err)
	}

	// The wrong offset is refused and names the right one.
	var off *OffsetError
	if _, _, err := restarted.Append(ctx, "reader", p.ID, 0, bytes.NewReader(body), 10); !errors.As(err, &off) || off.Offset != st.Offset {
		t.Fatalf("wrong offset: %v", err)
	}

	// The rest, in two chunks.
	mid := int64(half)
	if _, res, err := restarted.Append(ctx, "reader", p.ID, st.Offset, bytes.NewReader(body[st.Offset:mid]), mid-st.Offset); err != nil || res != nil {
		t.Fatalf("middle chunk: %v %v", res, err)
	}
	_, res, err = restarted.Append(ctx, "reader", p.ID, mid, bytes.NewReader(body[mid:]), int64(len(body))-mid)
	if err != nil || res == nil || res.Path != "upload/2026/05/04/a.jpg" {
		t.Fatalf("last chunk: %+v %v", res, err)
	}
	placed, err := os.ReadFile(filepath.Join(f.root, "upload", "2026", "05", "04", "a.jpg"))
	if err != nil || !bytes.Equal(placed, body) {
		t.Fatalf("placed file differs from what was sent: %v", err)
	}
	// Finished means gone from the incoming folder and unknown as an id.
	if left, _ := os.ReadDir(filepath.Join(f.root, "upload", incomingDir)); len(left) != 0 {
		t.Fatalf("incoming not empty: %v", left)
	}
	if _, err := restarted.Status(ctx, "reader", p.ID); !errors.Is(err, ErrNoUpload) {
		t.Fatalf("finished upload still answers: %v", err)
	}
}

func TestBytesWrittenButNotRecordedAreCutBack(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{9, 99, 199, 255})
	p := begin(t, f, "b.jpg", body)
	if _, _, err := f.svc.Append(ctx, "reader", p.ID, 0, bytes.NewReader(body[:100]), 100); err != nil {
		t.Fatal(err)
	}
	// A crash after writing and before saving the record leaves junk past
	// the recorded length.
	part := filepath.Join(f.root, "upload", incomingDir, p.ID+".part")
	fh, err := os.OpenFile(part, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fh.Write([]byte("garbage the hash never saw"))
	_ = fh.Close()

	_, res, err := f.svc.Append(ctx, "reader", p.ID, 100, bytes.NewReader(body[100:]), int64(len(body)-100))
	if err != nil || res == nil {
		t.Fatalf("finish: %+v %v", res, err)
	}
	placed, _ := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(res.Path)))
	if !bytes.Equal(placed, body) {
		t.Fatal("junk past the recorded length reached the library")
	}
}

func TestUploadsAreTheirOwnersOnly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{1, 1, 1, 255})
	p := begin(t, f, "c.jpg", body)
	if _, err := f.svc.Status(ctx, "someone-else", p.ID); !errors.Is(err, ErrNoUpload) {
		t.Fatalf("another reader sees it: %v", err)
	}
	if _, _, err := f.svc.Append(ctx, "someone-else", p.ID, 0, bytes.NewReader(body), int64(len(body))); !errors.Is(err, ErrNoUpload) {
		t.Fatalf("another reader appends: %v", err)
	}
	for _, id := range []string{"../../etc/passwd", "ABCDEF", p.ID + "x"} {
		if _, err := f.svc.Status(ctx, "reader", id); !errors.Is(err, ErrNoUpload) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
	if err := f.svc.Cancel(ctx, "reader", p.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(f.root, "upload", incomingDir)); len(left) != 0 {
		t.Fatalf("cancel left files: %v", left)
	}
}

func TestChunkLimits(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{4, 4, 4, 255})
	p := begin(t, f, "d.jpg", body)
	if _, _, err := f.svc.Append(ctx, "reader", p.ID, 0, bytes.NewReader(body), int64(len(body))+1); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("chunk past the end: %v", err)
	}
	if _, _, err := f.svc.Append(ctx, "reader", p.ID, 0, bytes.NewReader(nil), MaxChunkBytes+1); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("oversized chunk: %v", err)
	}
}

func TestAbandonedUploadsExpire(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	body := jpegBytes(t, color.RGBA{5, 5, 5, 255})
	old := begin(t, f, "old.jpg", body)
	incoming := filepath.Join(f.root, "upload", incomingDir)
	long := time.Now().Add(-staleAfter - time.Hour)
	for _, name := range []string{old.ID + ".part", old.ID + ".json"} {
		if err := os.Chtimes(filepath.Join(incoming, name), long, long); err != nil {
			t.Fatal(err)
		}
	}
	begin(t, f, "new.jpg", body)
	if _, err := f.svc.Status(ctx, "reader", old.ID); !errors.Is(err, ErrNoUpload) {
		t.Fatalf("stale upload survived: %v", err)
	}
}
