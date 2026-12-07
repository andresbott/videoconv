package pipelines

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// The stream types: a file holds tracks in a container; a video, audio or
// subtitle stream holds tracks of that kind only, which a Container node puts
// into a file. Every stream carries a video item.
const (
	streamFile     = "file"
	streamVideo    = "video"
	streamAudio    = "audio"
	streamSubtitle = "subtitle"
)

// video is the item flowing through a pipeline: the file it comes from
// (Source), the name and tags its output gets, its media as predicted so far,
// and, on an error path, the message of the node that failed it (Err).
type video struct {
	Name   string
	Tags   []string
	Ext    string
	Source string
	Media  Media
	Err    string
}

// NodeType is a node type over video items.
type NodeType = fg.NodeType[video]

// recorder collects the outputs of one run and rejects repeated paths.
type recorder struct {
	mu   sync.Mutex
	seen map[string]bool
	out  []string
}

func newRecorder() *recorder { return &recorder{seen: map[string]bool{}} }

func (r *recorder) record(p string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen[p] {
		return fmt.Errorf("output %s already written in this run", p)
	}
	r.seen[p] = true
	r.out = append(r.out, p)
	return nil
}

func (r *recorder) outputs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.out)
}

// fileLog collects the files a preview finds or plans.
type fileLog struct {
	mu    sync.Mutex
	files []PreviewFile
}

func (l *fileLog) add(f PreviewFile) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.files = append(l.files, f)
}

func (l *fileLog) list() []PreviewFile {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.files)
}

// probeTimeout is how long load folder lets the probe of one file run.
const probeTimeout = 60 * time.Second

// execEnv is what the nodes of one run or preview share. In a run the sinks
// record what they write in written; in a preview (preview true) nothing is
// written: sources log their items in inputs and sinks log the files they
// would write in planned, keeping the run's repeated-path check in seen.
// Load folder probes its files with prober, each within probeTimeout.
type execEnv struct {
	preview      bool
	prober       Prober
	probeTimeout time.Duration
	written      *recorder
	seen         *recorder
	inputs       *fileLog
	planned      *fileLog
}

// newExecEnv returns the env of one run or preview. prober may be nil for a
// catalogue that only validates, as validation never emits.
func newExecEnv(preview bool, prober Prober) *execEnv {
	return &execEnv{
		preview: preview, prober: prober, probeTimeout: probeTimeout,
		written: newRecorder(), seen: newRecorder(), inputs: &fileLog{}, planned: &fileLog{},
	}
}

var fileIn = fg.Port{Name: "in", Label: "In", Type: streamFile, Stream: true}
var fileOut = fg.Port{Name: "out", Label: "Out", Type: streamFile, Stream: true}

// textList reads a textList or multiSelect setting, which may be []string or
// []any.
func textList(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// num reads a number setting, which is a float64 when JSON decoded it and
// any Go number type when it is a type's default.
func num(m map[string]any, k string) (float64, bool) {
	v := reflect.ValueOf(m[k])
	switch {
	case v.CanFloat():
		return v.Float(), true
	case v.CanInt():
		return float64(v.Int()), true
	case v.CanUint():
		return float64(v.Uint()), true
	}
	return 0, false
}

// videoExtensions are the extensions, without the dot, the folder source can
// select.
var videoExtensions = []string{"mkv", "mp4", "m4v", "avi", "mov", "webm", "ts", "wmv", "flv", "mpg"}

// listVideos returns, in name order, the regular files of folder whose
// extension, without the dot and in any case, is one of exts. It trims spaces,
// strips a leading dot and lowercases each of exts, and skips one left empty,
// as a wired value is free text. Dot files, directories and symlinks are
// skipped. folder must be an absolute path.
func listVideos(folder string, exts []string) ([]string, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, errors.New("load folder: no folder given")
	}
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("load folder: %q is not an absolute path", folder)
	}
	entries, err := os.ReadDir(filepath.Clean(folder))
	if err != nil {
		return nil, fmt.Errorf("load folder: %w", err)
	}
	want := make(map[string]bool, len(exts))
	for _, e := range exts {
		if e = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(e), ".")); e != "" {
			want[e] = true
		}
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") {
			continue
		}
		if want[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))] {
			names = append(names, name)
		}
	}
	return names, nil
}

// loadFolder lists the files of its folder with the selected extensions and
// probes each with ffprobe, one at a time in name order (loadVideo): a file
// holding a video track sends its item, with its probed media, to the output
// files; one that fails the probe or holds no video goes to the error output
// failed, where a wire makes it a handled failure and no wire an unhandled one
// that ends its path. When the prober cannot probe at all (even with no file
// listed), or the run's context is done, the whole source fails and nothing is
// emitted. Its optional extensions input shadows the extensions setting: a
// wired list replaces it for the run, unchecked against the setting's options,
// and listVideos normalizes it. The web editor lists a node's sockets and its
// edit dialog's fields in the order of its inputs, so extensions comes first
// in both.
func loadFolder(env *execEnv) NodeType {
	return NodeType{
		ID: "mock.load_folder", Label: "Load videos from folder", Category: "Sources", Role: fg.RoleSource,
		Inputs: []fg.Port{
			{Name: "extensions", Label: "Extensions", Type: string(fg.List), Optional: true},
			{Name: "folder", Label: "Folder", Type: string(fg.Path)},
		},
		Outputs: []fg.Port{
			{Name: "files", Label: "Files", Type: streamFile, Stream: true},
			{Name: "failed", Label: "Failed", Type: streamFile, Stream: true, Error: true},
		},
		Settings: []fg.Setting{
			{Name: "extensions", Label: "Extensions", Kind: fg.KindMultiSelect, Options: slices.Clone(videoExtensions),
				Default: []string{"mkv", "mp4"}, Required: true},
		},
		Emit: func(ctx context.Context, nc fg.NodeContext) ([]fg.Emitted[video], error) {
			folder := str(nc.Values, "folder")
			files, err := listVideos(folder, textList(nc.Settings["extensions"]))
			if err != nil {
				return nil, err
			}
			// Checked after listing, so a wrong folder is reported first, and
			// before probing, so an empty folder fails too.
			if u, ok := env.prober.(unavailableProber); ok {
				_, err := u.Probe(ctx, folder)
				return nil, err
			}
			items := make([]fg.Emitted[video], 0, len(files))
			for _, f := range files {
				en, err := loadVideo(ctx, env, folder, f)
				if err != nil {
					return nil, err
				}
				items = append(items, en)
			}
			return items, nil
		},
	}
}

// loadVideo probes the file f of folder within env.probeTimeout and returns
// its entry: on the default output with its media, or on the error output
// "failed", with no media and the reason in Err, when the probe fails or the
// file holds no video track. The reason starts with the file's path, as it is
// all an item error tells about the file. In a preview it logs the file as an
// input either way. It fails, failing the whole source, when ctx is done.
func loadVideo(ctx context.Context, env *execEnv, folder, f string) (fg.Emitted[video], error) {
	ext := filepath.Ext(f)
	v := video{Name: strings.TrimSuffix(f, ext), Ext: ext, Source: filepath.Join(folder, f)}
	pctx, cancel := context.WithTimeout(ctx, env.probeTimeout)
	m, err := env.prober.Probe(pctx, v.Source)
	cancel()
	switch {
	case ctx.Err() != nil:
		return fg.Emitted[video]{}, ctx.Err()
	case err != nil:
		err = withPath(v.Source, err)
	case !m.hasVideo():
		err = errors.New(v.Source + ": no video track")
	default:
		v.Media = m
	}
	if env.preview {
		env.inputs.add(PreviewFile{Path: v.Source, Media: v.Media})
	}
	if err != nil {
		v.Err = err.Error()
		return fg.Emitted[video]{Item: v, Out: "failed", Err: err}, nil
	}
	return fg.Emitted[video]{Item: v}, nil
}

// withPath returns err with a message starting with p: err itself when its
// message does already, as an *ffprobe.Error's does, else err wrapped behind p.
func withPath(p string, err error) error {
	if strings.HasPrefix(err.Error(), p+": ") {
		return err
	}
	return fmt.Errorf("%s: %w", p, err)
}

// encodeSettingsOf reads the encodeSettings of a Re-encode node's settings,
// its profile from the setting named profile. A number that is missing, as an
// optional max height or the bitrates of another mode are, reads as 0.
func encodeSettingsOf(settings map[string]any, profile string) encodeSettings {
	whole := func(k string) int64 {
		f, _ := num(settings, k)
		return int64(f)
	}
	return encodeSettings{
		Mode:          str(settings, "qualityMode"),
		BitrateSmall:  whole("bitrateSmall"),
		BitrateMedium: whole("bitrateMedium"),
		BitrateHigh:   whole("bitrateHigh"),
		Bitrate:       whole("bitrate"),
		QualityLevel:  int(whole("qualityLevel")),
		MaxHeight:     int(whole("maxHeight")),
		Profile:       str(settings, profile),
	}
}

// wholeNumber is a required number setting holding a whole number from lo to
// hi, active while the quality mode is mode, with the help text help.
func wholeNumber(name, label string, lo, hi float64, def int, mode, help string) fg.Setting {
	return fg.Setting{
		Name: name, Label: label, Kind: fg.KindNumber, Default: def, Required: true,
		Min: &lo, Max: &hi, Integer: true,
		ShowWhen: &fg.ShowWhen{Setting: "qualityMode", Values: []string{mode}},
		Help:     help,
	}
}

// reencoder is what a Re-encode node type varies by codec: its id and label,
// the codec it encodes to and that codec's name as users know it (H.265), the
// software encoder's name as shown in the Encoder option (SVT-AV1; a display
// name, not the ffmpeg encoder libsvtav1), the labels of the VAAPI and NVENC
// encoder options (naming the hardware a codec needs, as nothing checks it),
// the default bitrates in kbps (by height: below 720p, 720p–1079p, 1080p and
// up; fixed), the default quality level, and the profile setting (bit depth
// for AV1), a select read into encodeSettings.Profile.
type reencoder struct {
	id, label     string
	codec         videoCodec
	codecLabel    string
	softwareLabel string
	vaapi         string
	nvenc         string
	byHeight      [3]int
	fixed         int
	qualityLevel  int
	profile       fg.Setting
}

// reencodeH265 is the Re-encode H.265 node; its id predates the other codecs.
func reencodeH265() reencoder {
	return reencoder{
		id: "mock.reencode", label: "Re-encode H.265", codec: codecHEVC, codecLabel: "H.265", softwareLabel: "libx265",
		vaapi: "VAAPI", nvenc: "NVENC", byHeight: [3]int{1500, 1900, 2200}, fixed: 2000, qualityLevel: 28,
		profile: fg.Setting{Name: "h265Profile", Label: "H.265 profile", Kind: fg.KindSelect,
			Options:      []string{"auto", "main", "main10"},
			OptionLabels: map[string]string{"auto": "Auto", "main": "Main (8-bit)", "main10": "Main 10 (10-bit)"},
			Default:      "auto"},
	}
}

// reencodeH264 is the Re-encode H.264 node: 8-bit only, as h264_vaapi
// cannot encode 10-bit and High 10 plays on almost no hardware decoder.
func reencodeH264() reencoder {
	return reencoder{
		id: "mock.reencode_h264", label: "Re-encode H.264", codec: codecH264, codecLabel: "H.264", softwareLabel: "libx264",
		vaapi: "VAAPI", nvenc: "NVENC", byHeight: [3]int{2200, 2800, 3300}, fixed: 3000, qualityLevel: 23,
		profile: fg.Setting{Name: "h264Profile", Label: "H.264 profile", Kind: fg.KindSelect,
			Options: []string{"auto", "baseline", "main", "high"},
			OptionLabels: map[string]string{"auto": "Auto", "baseline": "Baseline (8-bit)", "main": "Main (8-bit)",
				"high": "High (8-bit)"},
			Default: "auto"},
	}
}

// reencodeAV1 is the Re-encode AV1 node: SVT-AV1 in software (libsvtav1),
// av1_vaapi, which needs an Intel Arc or an AMD RDNA3 or newer, and
// av1_nvenc, which needs an RTX 40 or newer. Its Main profile covers 8 and 10
// bit, so it has a bit depth setting instead of a profile; its levels go to
// 63, its default 35 being SVT-AV1's own.
func reencodeAV1() reencoder {
	return reencoder{
		id: "mock.reencode_av1", label: "Re-encode AV1", codec: codecAV1, codecLabel: "AV1", softwareLabel: "SVT-AV1",
		vaapi: "VAAPI (Intel Arc, AMD RDNA3 and newer)", nvenc: "NVENC (RTX 40 and newer)",
		byHeight: [3]int{1000, 1300, 1500}, fixed: 1400, qualityLevel: 35,
		profile: fg.Setting{Name: "bitDepth", Label: "Bit depth", Kind: fg.KindSelect,
			Options:      []string{"auto", "8bit", "10bit"},
			OptionLabels: map[string]string{"auto": "Auto", "8bit": "8-bit", "10bit": "10-bit"},
			Default:      "auto"},
	}
}

// reencode re-encodes the video track of its item to r's codec, as
// encodeSettings and Media.reencoded describe; a video it can neither copy
// nor scale is an item error. It takes a file and outputs a video stream: its
// item keeps only the video tracks, cover art included, for a Container node
// to put into a file. Its settings shape only the video. A non-empty tag is
// added to the item's name tags. The encoder comes first, so the editor shows
// it in the node's title.
func reencode(r reencoder) NodeType {
	maxHeightMin, maxHeightMax := 144.0, 4320.0
	// copied is the help of the bitrate settings: in a bitrate mode, a track
	// of r's codec already at or below the target is copied (Media.reencoded).
	copied := "An " + r.codecLabel + " source already at or below this bitrate is copied, not re-encoded."
	return NodeType{
		ID: r.id, Label: r.label, Category: "Video", Role: fg.RoleTransform,
		Inputs:  []fg.Port{fileIn},
		Outputs: []fg.Port{{Name: "out", Label: "Video", Type: streamVideo, Stream: true}},
		Settings: []fg.Setting{
			{Name: "encoder", Label: "Encoder", Kind: fg.KindSelect, Options: []string{"software", "vaapi", "nvenc"},
				OptionLabels: map[string]string{"software": "Software (" + r.softwareLabel + ")", "vaapi": r.vaapi, "nvenc": r.nvenc},
				Default:      "vaapi"},
			{Name: "qualityMode", Label: "Quality mode", Kind: fg.KindSelect,
				Options: []string{modeBitrateByHeight, modeFixedBitrate, modeQualityLevel},
				OptionLabels: map[string]string{modeBitrateByHeight: "Bitrate by height", modeFixedBitrate: "Fixed bitrate",
					modeQualityLevel: "Quality level"},
				Default: modeBitrateByHeight},
			wholeNumber("bitrateSmall", "Bitrate below 720p (kbps)", 1, 1_000_000, r.byHeight[0], modeBitrateByHeight, copied),
			wholeNumber("bitrateMedium", "Bitrate 720p–1079p (kbps)", 1, 1_000_000, r.byHeight[1], modeBitrateByHeight, copied),
			wholeNumber("bitrateHigh", "Bitrate 1080p and up (kbps)", 1, 1_000_000, r.byHeight[2], modeBitrateByHeight, copied),
			wholeNumber("bitrate", "Bitrate (kbps)", 1, 1_000_000, r.fixed, modeFixedBitrate, copied),
			wholeNumber("qualityLevel", "Quality level", 0, float64(r.codec.MaxLevel), r.qualityLevel, modeQualityLevel,
				fmt.Sprintf("CRF/QP, 0–%d. Lower is better quality and bigger files.", r.codec.MaxLevel)),
			{Name: "maxHeight", Label: "Max height (px)", Kind: fg.KindNumber, Min: &maxHeightMin, Max: &maxHeightMax, Integer: true,
				Help: "Taller sources are downscaled (in a bitrate mode, a source that would be copied fails instead); " +
					"empty keeps the source size."},
			r.profile,
			{Name: "tag", Label: "Tag", Kind: fg.KindText, Default: ""},
		},
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, string, error) {
			if tag := str(nc.Settings, "tag"); tag != "" {
				v.Tags = append(slices.Clone(v.Tags), tag)
			}
			m, err := v.Media.reencoded(r.codec, encodeSettingsOf(nc.Settings, r.profile.Name))
			if err != nil {
				return v, "", err
			}
			v.Media = m.onlyKind(TrackVideo)
			return v, "", nil
		},
	}
}

// containerInput is a repeatable input group of the Container and the kind of
// track it takes.
type containerInput struct{ group, kind string }

// containerInputs are the Container's input groups, in the order their tracks
// take in the file.
var containerInputs = []containerInput{
	{streamVideo, TrackVideo}, {streamAudio, TrackAudio}, {streamSubtitle, TrackSubtitle},
}

// container joins the video, audio and subtitle streams of one source item
// into a file (contained). Video is required, audio and subtitle are
// optional; each group takes any number of wires, one per instance.
func container() NodeType {
	return NodeType{
		ID: "mock.container", Label: "Container", Category: "Video", Role: fg.RoleTransform,
		Inputs: []fg.Port{
			{Name: streamVideo, Label: "Video", Type: streamVideo, Stream: true, Repeat: true},
			{Name: streamAudio, Label: "Audio", Type: streamAudio, Stream: true, Repeat: true, Optional: true},
			{Name: streamSubtitle, Label: "Subtitle", Type: streamSubtitle, Stream: true, Repeat: true, Optional: true},
		},
		Outputs: []fg.Port{fileOut},
		Settings: []fg.Setting{
			{Name: "container", Label: "Container", Kind: fg.KindSelect, Options: []string{"mp4", "mkv"},
				OptionLabels: map[string]string{"mp4": "MP4", "mkv": "MKV"}, Default: "mp4"},
		},
		Combine: func(_ context.Context, nc fg.NodeContext, in map[string]video) (video, string, error) {
			v, err := contained(str(nc.Settings, "container"), in)
			return v, "", err
		},
	}
}

// contained is the file in container c made of the items in, keyed by the
// Container's input instances: its name, tags, source and error come from the
// video input of the lowest index; its media holds the tracks of each input's
// kind, video inputs first, then audio, then subtitle, each group in index
// order (composed). It fails without a video input, on an input that is
// none of the Container's, or when c cannot hold one of the audio tracks
// (Media.audioFits).
func contained(c string, in map[string]video) (video, error) {
	type part struct {
		group, n int // the index of the group in containerInputs, the instance number
		name     string
	}
	parts := make([]part, 0, len(in))
	for name := range in {
		group, n, _ := fg.InstanceGroup(name)
		g := slices.IndexFunc(containerInputs, func(ci containerInput) bool { return ci.group == group })
		if g < 0 {
			return video{}, fmt.Errorf("container: %q is not an input", name)
		}
		parts = append(parts, part{group: g, n: n, name: name})
	}
	slices.SortFunc(parts, func(a, b part) int { return cmp.Or(cmp.Compare(a.group, b.group), cmp.Compare(a.n, b.n)) })
	if len(parts) == 0 || parts[0].group != 0 {
		return video{}, errors.New("container: no video input")
	}
	media := make([]Media, len(parts))
	for i, p := range parts {
		media[i] = in[p.name].Media.onlyKind(containerInputs[p.group].kind)
	}
	v := in[parts[0].name]
	v.Ext = "." + c
	v.Media = composed(c, media)
	if err := v.Media.audioFits(c); err != nil {
		return video{}, err
	}
	return v, nil
}

func saveFolder(env *execEnv) NodeType {
	return NodeType{
		ID: "mock.save_folder", Label: "Save to folder", Category: "Outputs", Role: fg.RoleSink,
		Inputs: []fg.Port{fileIn, {Name: "folder", Label: "Folder", Type: string(fg.Path)}},
		Settings: []fg.Setting{
			{Name: "pattern", Label: "Pattern", Kind: fg.KindText, Default: "{name}{tags}.{ext}"},
		},
		Consume: func(_ context.Context, nc fg.NodeContext, v video) error {
			tags := ""
			if len(v.Tags) > 0 {
				tags = "." + strings.Join(v.Tags, ".")
			}
			name := strings.NewReplacer(
				"{name}", v.Name, "{tags}", tags, "{ext}", strings.TrimPrefix(v.Ext, "."),
			).Replace(str(nc.Settings, "pattern"))
			p := path.Join(str(nc.Values, "folder"), name)
			if !env.preview {
				return env.written.record(p)
			}
			if err := env.seen.record(p); err != nil {
				return err
			}
			env.planned.add(PreviewFile{Path: p, Source: v.Source, Media: v.Media})
			return nil
		},
	}
}

func catalogue(env *execEnv) []NodeType {
	return []NodeType{
		fg.PropertyNodeType[video](PropertyType, "Property", fg.Text),
		loadFolder(env), reencode(reencodeH265()), reencode(reencodeH264()), reencode(reencodeAV1()),
		encodeAudio(audioAAC()), encodeAudio(audioOpus()), encodeAudio(audioAC3()), encodeAudio(audioMP3()),
		encodeAudio(audioFLAC()), copyAudio(), container(), ifNode(), mergeNode(), saveFolder(env),
	}
}

// PropertyType is the id of the property node type; its "type" setting chooses
// the type of its value.
const PropertyType = "property"

// Catalogue returns the node types: the property type, then the mock types.
func Catalogue() []NodeType { return catalogue(newExecEnv(false, nil)) }
