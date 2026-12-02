package video

import (
	"strings"
	"testing"
)

// Which repair a clip gets is decided by its codec, because the thing that
// works is the codec's own bitstream filter: rewriting the matrix in the
// stream's headers fixes both a bad bitstream and a container that lies,
// while overriding the decoder's properties fixes only the container — and on
// ffmpeg 7, the version on the box, not even every one of those.
func TestColourRepairPicksTheCodecsOwnFilter(t *testing.T) {
	for codec, want := range map[string]string{
		"h264": "h264_metadata=matrix_coefficients=2",
		"avc1": "h264_metadata=matrix_coefficients=2",
		"HEVC": "hevc_metadata=matrix_coefficients=2",
		"hvc1": "hevc_metadata=matrix_coefficients=2",
		"av1":  "av1_metadata=matrix_coefficients=2",
	} {
		opts, how := colourRepair(codec)
		if len(opts) != 2 || opts[0] != "-bsf:v" || opts[1] != want {
			t.Errorf("colourRepair(%q) = %v, want -bsf:v %s", codec, opts, want)
		}
		if how == "" {
			t.Errorf("colourRepair(%q) describes itself as %q", codec, how)
		}
	}

	// A codec with no metadata filter, and a clip Probe could not name: the
	// decoder override is all that is left, and it is better than nothing.
	for _, codec := range []string{"", "mpeg4", "vp9", "prores"} {
		opts, _ := colourRepair(codec)
		if len(opts) == 0 || opts[0] != "-colorspace" {
			t.Errorf("colourRepair(%q) = %v, want the decoder override", codec, opts)
		}
	}
}

// Three ways to reach a frame, each tried as the file is and then with the
// colour tags repaired. A healthy clip takes the first and stops.
func TestPosterAttemptsAreTheLadderInOrder(t *testing.T) {
	attempts := posterAttempts(1, "h264")
	if len(attempts) != 6 {
		t.Fatalf("%d attempts, want 6: %+v", len(attempts), attempts)
	}

	want := []string{
		"index seek",
		"decoded seek",
		"first frame",
		"index seek, colour matrix rewritten",
		"decoded seek, colour matrix rewritten",
		"first frame, colour matrix rewritten",
	}
	for i, a := range attempts {
		if a.what != want[i] {
			t.Errorf("attempt %d is %q, want %q", i, a.what, want[i])
		}
	}

	// The repair goes ahead of -i, where it reaches the file rather than the
	// encoder, and the seek it is combined with is still there.
	fourth := strings.Join(attempts[3].before, " ")
	if !strings.Contains(fourth, "-bsf:v h264_metadata=matrix_coefficients=2") {
		t.Errorf("repair not in the input options: %q", fourth)
	}
	if !strings.Contains(fourth, "-ss 1.000") {
		t.Errorf("seek lost from the repaired attempt: %q", fourth)
	}
	// The decoded seek belongs behind -i, or it is an index seek again.
	if strings.Join(attempts[1].after, " ") != "-ss 1.000" {
		t.Errorf("decoded seek = %v", attempts[1].after)
	}
	if len(attempts[2].before) != 0 || len(attempts[2].after) != 0 {
		t.Errorf("the first frame takes no seek at all: %+v", attempts[2])
	}
}

// The plain passes must not carry the repair, or a healthy clip would be
// decoded with its colour metadata rewritten for no reason.
func TestPosterAttemptsLeaveAHealthyClipAlone(t *testing.T) {
	for i, a := range posterAttempts(1, "h264")[:3] {
		for _, opt := range append(append([]string{}, a.before...), a.after...) {
			if strings.HasPrefix(opt, "-bsf") || opt == "-colorspace" {
				t.Errorf("attempt %d (%s) repairs a file nothing is wrong with", i, a.what)
			}
		}
	}
}

// Six attempts quoting the same wall of ffmpeg stderr is unreadable, and the
// Folders page truncates: the first report of the colour-space failure cut
// off inside the first attempt and said nothing about the other five.
func TestPosterFailuresGroupTheAttemptsByReason(t *testing.T) {
	var f posterFailures
	f.add("index seek", "Invalid color space")
	f.add("decoded seek", "Invalid color space")
	f.add("first frame", "no frame")
	f.add("index seek, colour matrix rewritten", "Invalid color space")

	got := f.String()
	want := "index seek, decoded seek, index seek, colour matrix rewritten: Invalid color space; first frame: no frame"
	if got != want {
		t.Errorf("String() =\n%q\nwant\n%q", got, want)
	}
}
