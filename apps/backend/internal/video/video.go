// Package video reads what the catalog needs from a video file, and grabs the
// frame the timeline shows in its place.
//
// Both are done by running ffmpeg, which is a dependency of the indexer the
// way libvips is (ADR 0029). Nothing here decodes anything in Go: there is no
// usable pure-Go H.264 or HEVC decoder, and a phone library is mostly HEVC.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoFFmpeg says the tools are missing, so a caller can report the one
// thing that fixes it rather than a failure per file.
var ErrNoFFmpeg = errors.New("ffmpeg and ffprobe are required to index video: apt install ffmpeg")

// probeTimeout bounds one ffprobe. It reads headers, not the whole file, so
// this is generous; a truncated or lying file is what it protects against.
const probeTimeout = 30 * time.Second

// posterTimeout bounds one frame grab. Seeking into a long clip on a slow
// disk is the expensive case.
const posterTimeout = 2 * time.Minute

// posterAt is how far in the poster frame is taken from. The first frame of a
// phone video is often the lens still adjusting, or black; a second in, the
// shot is what the person pointed the camera at. Clips shorter than this use
// their midpoint instead.
const posterAt = 1.0

// Info is what a video contributes to the catalog.
type Info struct {
	Width, Height int
	// DurationMS is the container's duration, 0 when it does not say.
	DurationMS int64
	Codec      string
	// Rotation is the display matrix in degrees, already applied by ffmpeg
	// when it writes the poster, and by browsers when they play the file.
	// Width and Height already have it applied.
	Rotation int
	// TakenAtLocal is the wall clock where it was shot ("2006-01-02T15:04:05"),
	// TZOffset its UTC offset in seconds, TakenAt the instant.
	TakenAtLocal string
	TZOffset     int
	TakenAt      time.Time
	// Camera is make + model where the file says.
	Camera string
	// Located says Lat and Lon are where it was shot. A phone writes that in
	// the container (moov/udta), and a copy handed to an app without the
	// location permission has it zeroed, which reads as not located.
	Located  bool
	Lat, Lon float64
}

// IsVideo reports whether key names a video this indexer handles.
//
// The list is deliberately short: these are what phones and cameras write,
// plus the one web-native container. Anything else ffmpeg could open would be
// indexed and then not play in a browser, which is a worse answer than
// leaving it out (ADR 0029).
func IsVideo(key string) bool {
	switch strings.ToLower(path.Ext(key)) {
	case ".mov", ".mp4", ".m4v", ".webm":
		return true
	}
	return false
}

// MIME names the content type for a video key, for the Content-Type the
// player is handed.
func MIME(key string) string {
	switch strings.ToLower(path.Ext(key)) {
	case ".mov":
		return "video/quicktime"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	}
	return "application/octet-stream"
}

// Available reports whether both tools are on PATH.
func Available() error {
	for _, bin := range []string{"ffprobe", "ffmpeg"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%w (%s not found)", ErrNoFFmpeg, bin)
		}
	}
	return nil
}

// ---- ffprobe ----

type probeOutput struct {
	Streams []struct {
		CodecType    string            `json:"codec_type"`
		CodecName    string            `json:"codec_name"`
		Width        int               `json:"width"`
		Height       int               `json:"height"`
		Duration     string            `json:"duration"`
		Tags         map[string]string `json:"tags"`
		SideDataList []struct {
			Rotation *float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

// Probe reads the container's headers.
func Probe(ctx context.Context, path string) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		path,
	)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return Info{}, fmt.Errorf("ffprobe %s: %w: %s", path, err, strings.TrimSpace(errOut.String()))
	}
	return parseProbe(out.Bytes())
}

func parseProbe(raw []byte) (Info, error) {
	var p probeOutput
	if err := json.Unmarshal(raw, &p); err != nil {
		return Info{}, fmt.Errorf("ffprobe output: %w", err)
	}
	var info Info
	for _, s := range p.Streams {
		if s.CodecType != "video" {
			continue
		}
		info.Width, info.Height = s.Width, s.Height
		info.Codec = s.CodecName
		for _, sd := range s.SideDataList {
			if sd.Rotation != nil {
				// ffprobe reports -90 for a quarter turn clockwise; the
				// catalog only ever reads this to explain the poster's shape.
				info.Rotation = ((int(*sd.Rotation) % 360) + 360) % 360
			}
		}
		// Width and Height are the clip as it plays, which is how a photo's
		// are recorded too: a phone's portrait clip is stored landscape with
		// a quarter turn, and the viewer sizes the player from these before
		// the file has loaded.
		if info.Rotation == 90 || info.Rotation == 270 {
			info.Width, info.Height = info.Height, info.Width
		}
		if info.DurationMS == 0 {
			info.DurationMS = millis(s.Duration)
		}
		break
	}
	if info.DurationMS == 0 {
		info.DurationMS = millis(p.Format.Duration)
	}
	if info.Width == 0 && info.Height == 0 {
		return Info{}, errors.New("no video stream")
	}
	applyCreation(&info, p.Format.Tags)
	info.Camera = camera(p.Format.Tags)
	info.Lat, info.Lon, info.Located = location(p.Format.Tags)
	return info, nil
}

// iso6709 is the start of an ISO 6709 point, "+51.0543+003.7174+012.000/":
// latitude and longitude, each with its sign. Altitude is not needed.
var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// location reads where a clip was shot. Android writes it as ©xyz, which
// ffprobe names "location"; an iPhone as the QuickTime key. Zero on both
// axes is a zeroed field, not a place in the Gulf of Guinea.
func location(tags map[string]string) (lat, lon float64, ok bool) {
	for _, k := range []string{"com.apple.quicktime.location.ISO6709", "location", "location-eng"} {
		m := iso6709.FindStringSubmatch(strings.TrimSpace(tags[k]))
		if m == nil {
			continue
		}
		la, err1 := strconv.ParseFloat(m[1], 64)
		lo, err2 := strconv.ParseFloat(m[2], 64)
		if err1 != nil || err2 != nil || (la == 0 && lo == 0) || la < -90 || la > 90 || lo < -180 || lo > 180 {
			continue
		}
		return la, lo, true
	}
	return 0, 0, false
}

func millis(s string) int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f <= 0 {
		return 0
	}
	return int64(f * 1000)
}

// applyCreation prefers Apple's creationdate, which carries the offset the
// clip was shot at. `creation_time` is normalised to UTC, so on its own it
// puts an evening in Belgium an hour or two earlier in the day — the same
// mistake the offset-time tags fixed for stills (ADR 0026).
func applyCreation(info *Info, tags map[string]string) {
	if raw := strings.TrimSpace(tags["com.apple.quicktime.creationdate"]); raw != "" {
		for _, layout := range []string{"2006-01-02T15:04:05-0700", time.RFC3339} {
			if t, err := time.Parse(layout, raw); err == nil {
				_, offset := t.Zone()
				info.TakenAt = t.UTC()
				info.TakenAtLocal = t.Format("2006-01-02T15:04:05")
				info.TZOffset = offset
				return
			}
		}
	}
	if raw := strings.TrimSpace(tags["creation_time"]); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			info.TakenAt = t.UTC()
			// No offset to go on: the wall clock is the UTC one, and saying
			// so is better than inventing a local time.
			info.TakenAtLocal = t.UTC().Format("2006-01-02T15:04:05")
			info.TZOffset = 0
		}
	}
}

func camera(tags map[string]string) string {
	make := strings.TrimSpace(tags["com.apple.quicktime.make"])
	model := strings.TrimSpace(tags["com.apple.quicktime.model"])
	switch {
	case make != "" && model != "":
		if strings.HasPrefix(strings.ToLower(model), strings.ToLower(make)) {
			return model
		}
		return make + " " + model
	case model != "":
		return model
	default:
		return make
	}
}

// ---- poster frame ----

// Poster returns one JPEG frame, already rotated the way the clip plays.
//
// The bytes go straight into the existing thumbnail ladder, so a video ends
// up with the same 256/512/1024 set as a photo and the timeline needs to know
// nothing about video at all. It also means the pure-Go build can make video
// thumbnails: ffmpeg does the decoding, not libvips.
//
// info is what Probe already read: the length decides where the frame is
// taken from, and the codec decides how a broken clip is repaired. A real
// library holds clips that do not give up a frame on the first ask, so the
// grab is tried several ways before one is called posterless; see
// posterAttempts.
func Poster(ctx context.Context, path string, info Info) ([]byte, error) {
	at := posterAt
	if info.DurationMS > 0 && float64(info.DurationMS)/1000 <= posterAt {
		at = float64(info.DurationMS) / 2000
	}

	var failures posterFailures
	for _, a := range posterAttempts(at, info.Codec) {
		jpg, err := a.run(ctx, path)
		if err == nil {
			return jpg, nil
		}
		// A cancelled scan is not a broken file: stop rather than spend the
		// remaining attempts failing the same way.
		if ctx.Err() != nil {
			return nil, fmt.Errorf("ffmpeg poster %s: %w", path, ctx.Err())
		}
		failures.add(a.what, err.Error())
	}
	return nil, fmt.Errorf("ffmpeg poster %s at %.3fs: %s", path, at, failures.String())
}

// posterFailures groups the attempts by what ffmpeg said about them.
//
// Six attempts quoting the same wall of ffmpeg stderr is a message no one can
// read, and the Folders page has only so much room before it truncates — the
// first report of this cut off after the first attempt and said nothing about
// the other five. Attempts that failed the same way are named together, and
// each distinct reason is quoted once.
type posterFailures struct {
	order  []string
	byWhat map[string][]string
}

func (f *posterFailures) add(what, err string) {
	if f.byWhat == nil {
		f.byWhat = map[string][]string{}
	}
	if _, seen := f.byWhat[err]; !seen {
		f.order = append(f.order, err)
	}
	f.byWhat[err] = append(f.byWhat[err], what)
}

func (f *posterFailures) String() string {
	parts := make([]string, 0, len(f.order))
	for _, err := range f.order {
		parts = append(parts, strings.Join(f.byWhat[err], ", ")+": "+err)
	}
	return strings.Join(parts, "; ")
}

// posterAttempt is one way of asking ffmpeg for the frame. Options in before
// come ahead of -i, so they apply to the file, the seek and the decoder;
// options in after come behind it and apply to the decoded stream.
type posterAttempt struct {
	what   string
	before []string
	after  []string
}

// colourRepair returns the options that make a clip with unusable colour tags
// decodable, for the codec it is in.
//
// Such a clip — some WhatsApp re-encodes here — declares a reserved value for
// its matrix coefficients, and ffmpeg refuses it where the decoded frames
// enter the filter graph, before any filter runs. No -vf can reach that: not
// scale's in_color_matrix, not setparams. What works is rewriting the value
// on the way in, and where the value lives decides how:
//
//   - A bitstream filter on the input rewrites it in the stream's own headers
//     and fixes both the file that carries the bad value in its bitstream and
//     the file that carries it in the container. This is the one that fixes
//     the clips in this library, and it needs the codec's own filter.
//   - Overriding the decoder's colour properties (-colorspace and friends
//     ahead of -i) fixes a container that lies while the bitstream is clean,
//     and is all that is left for a codec with no metadata filter. On
//     ffmpeg 7 it does nothing for a bad bitstream; on ffmpeg 9 the stream's
//     own value still wins. It is the weaker of the two, and the fallback.
//
// The value written is 2, "unspecified": it leaves ffmpeg to pick its own
// default for the frame rather than asserting a matrix the file never named.
func colourRepair(codec string) (opts []string, how string) {
	var bsf string
	switch strings.ToLower(codec) {
	case "h264", "avc1":
		bsf = "h264_metadata"
	case "hevc", "h265", "hvc1":
		bsf = "hevc_metadata"
	case "av1":
		bsf = "av1_metadata"
	}
	if bsf != "" {
		return []string{"-bsf:v", bsf + "=matrix_coefficients=2"}, "colour matrix rewritten"
	}
	return []string{
		"-colorspace", "unknown",
		"-color_primaries", "unknown",
		"-color_trc", "unknown",
	}, "colour tags overridden"
}

// posterAttempts lists the grabs to try, in order: three ways of reaching a
// frame, each first as the file is and then with its colour tags repaired.
//
// The first is what every healthy clip takes. The rest each answer a failure
// this library produced:
//
//   - A seek by index writes no frame at all when the index lies or is
//     missing and the mark lands past the last frame ffmpeg can find. Seeking
//     the decoded stream instead costs a second of decoding and finds it.
//   - A clip with nothing a second in — shorter than its container claims, or
//     truncated — still has a first frame.
//   - A clip whose colour tags are unusable gives up no frame at all until
//     they are repaired (see colourRepair), whichever way it is seeked.
//
// A clip that is merely broken fails the first three in milliseconds, because
// ffmpeg refuses them before it decodes anything.
func posterAttempts(at float64, codec string) []posterAttempt {
	ts := strconv.FormatFloat(at, 'f', 3, 64)
	repair, how := colourRepair(codec)

	seeks := []struct {
		what   string
		before []string
		after  []string
	}{
		{what: "index seek", before: []string{"-ss", ts}},
		{what: "decoded seek", after: []string{"-ss", ts}},
		{what: "first frame"},
	}

	attempts := make([]posterAttempt, 0, len(seeks)*2)
	for _, pass := range [][]string{nil, repair} {
		for _, s := range seeks {
			what := s.what
			if pass != nil {
				what += ", " + how
			}
			attempts = append(attempts, posterAttempt{
				what:   what,
				before: append(append([]string{}, pass...), s.before...),
				after:  s.after,
			})
		}
	}
	return attempts
}

// run performs one grab. Each attempt is bounded on its own, so a file that
// needs the whole ladder can cost up to that many timeouts — only files that
// have already failed once get there.
func (a posterAttempt) run(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, posterTimeout)
	defer cancel()

	// -frames:v 1 with mjpeg writes one JPEG to stdout; no temporary file,
	// and nothing touches the disk the cache lives on. -pix_fmt is named
	// rather than left to ffmpeg because the JPEG format wants full-range
	// YUV: ffmpeg 9 refuses to open its own mjpeg encoder for the limited
	// range it picks by itself on some inputs.
	args := append([]string{"-v", "error"}, a.before...)
	args = append(args, "-i", path)
	args = append(args, a.after...)
	args = append(args,
		"-frames:v", "1",
		"-f", "image2",
		"-vcodec", "mjpeg",
		"-pix_fmt", "yuvj420p",
		"-q:v", "3",
		"pipe:1",
	)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	// ffmpeg reports success and writes nothing when the mark is past the
	// end of what it could decode.
	if out.Len() == 0 {
		return nil, errors.New("no frame")
	}
	return out.Bytes(), nil
}
