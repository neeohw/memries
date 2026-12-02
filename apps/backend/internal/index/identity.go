package index

import (
	"strings"

	"github.com/memries/memries/internal/db"
)

const (
	IdentityCreate   = "create"
	IdentityUpdate   = "update"
	IdentityRelocate = "relocate"
)

func ResolveIdentity(path, hash string, byPath, byHash *db.Photo) (key string, action string) {
	if byPath != nil {
		return byPath.Key, IdentityUpdate
	}
	if byHash != nil {
		return byHash.Key, IdentityRelocate
	}
	return hash, IdentityCreate
}

// ownsOriginal reports whether a photo found at candidate should take the
// Original over from current, which is the path the catalog already holds.
//
// Two Sources overlap when one is a folder inside the other, and then every
// file in the inner one is reachable under both keys — `<source id>/<path
// inside it>`, so `/data/photos` and `/data/photos/2019` name one file twice.
// Identity is the content hash, so the catalog keeps a single row either way;
// the question is which Source's key that row points at. Left to the walk it
// was whichever of them got there first, which four concurrent workers made
// unstable: the row was rewritten on every scan and the answer changed.
//
// The outer Source wins. It is the one that still sees the photo after the
// inner one is disconnected, which is the direction a library grows in — a
// folder is connected, then the folder above it. Expressed as depth, because
// the indexer sees keys and not the locations behind them: a file sits one
// level further down inside the Source above it, so the deeper path inside
// its Source is the outer Source's.
//
// reachable decides the other case this has to get right: a path the run no
// longer finds. That is a photo that genuinely moved, or a Source that was
// disconnected, and the candidate takes it over — without that the row would
// keep pointing at a path nothing can serve and the prune pass would delete
// a photo another Source still holds.
func ownsOriginal(candidate, current string, reachable func(string) bool) bool {
	if current == "" || current == candidate {
		return true
	}
	if !reachable(current) {
		return true
	}
	if c, p := originalDepth(candidate), originalDepth(current); c != p {
		return c > p
	}
	// Two Sources rooted at the same place: no outer one to prefer, so the
	// tie is broken on the key to stop the row flapping between them.
	return candidate < current
}

// originalDepth counts the path segments a key holds below its Source.
func originalDepth(key string) int {
	return strings.Count(strings.Trim(key, "/"), "/")
}
