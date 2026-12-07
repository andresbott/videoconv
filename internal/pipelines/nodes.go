package pipelines

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// streamFile is the stream type of video items.
const streamFile = "file"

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

// execEnv is what the nodes of one run or preview share. In a run the sinks
// record what they write in written; in a preview (preview true) nothing is
// written: sources log their items in inputs and sinks log the files they
// would write in planned, keeping the run's repeated-path check in seen.
type execEnv struct {
	preview bool
	written *recorder
	seen    *recorder
	inputs  *fileLog
	planned *fileLog
}

func newExecEnv(preview bool) *execEnv {
	return &execEnv{preview: preview, written: newRecorder(), seen: newRecorder(), inputs: &fileLog{}, planned: &fileLog{}}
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
// probes each (loadVideo): a file that probes sends its item, with media made
// up from its name (mockMedia), to the output files; one that fails the probe
// goes to the error output failed, where a wire makes it a handled failure
// and no wire an unhandled one that ends its path. Its optional
// extensions input shadows the extensions setting: a wired list replaces it
// for the run, unchecked against the setting's options, and listVideos
// normalizes it. The web editor lists a node's sockets and its edit dialog's
// fields in the order of its inputs, so extensions comes first in both.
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
		Emit: func(_ context.Context, nc fg.NodeContext) ([]fg.Emitted[video], error) {
			folder := str(nc.Values, "folder")
			files, err := listVideos(folder, textList(nc.Settings["extensions"]))
			if err != nil {
				return nil, err
			}
			items := make([]fg.Emitted[video], 0, len(files))
			for _, f := range files {
				items = append(items, loadVideo(env, folder, f))
			}
			return items, nil
		},
	}
}

// loadVideo probes the file f of folder (mockProbe) and returns its entry:
// on the default output with the media made up from its name, or, when the
// probe fails, on the error output "failed" with no media and the probe's
// message in Err. In a preview it logs the file as an input either way.
func loadVideo(env *execEnv, folder, f string) fg.Emitted[video] {
	ext := filepath.Ext(f)
	v := video{Name: strings.TrimSuffix(f, ext), Ext: ext, Source: filepath.Join(folder, f)}
	err := mockProbe(v.Source)
	if err == nil {
		v.Media = mockMedia(f)
	} else {
		v.Err = err.Error()
	}
	if env.preview {
		env.inputs.add(PreviewFile{Path: v.Source, Media: v.Media})
	}
	if err != nil {
		return fg.Emitted[video]{Item: v, Out: "failed", Err: err}
	}
	return fg.Emitted[video]{Item: v}
}

func reencode() NodeType {
	return NodeType{
		ID: "mock.reencode", Label: "Re-encode", Category: "Video", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn}, Outputs: []fg.Port{fileOut},
		Settings: []fg.Setting{
			{Name: "quality", Label: "Quality", Kind: fg.KindSelect, Options: []string{"high", "low"}, Default: "high"},
			{Name: "tag", Label: "Tag", Kind: fg.KindText, Default: ""},
		},
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, string, error) {
			tag := str(nc.Settings, "tag")
			if tag == "" {
				tag = str(nc.Settings, "quality")
			}
			v.Tags = append(slices.Clone(v.Tags), tag)
			v.Media = v.Media.reencoded(str(nc.Settings, "quality"))
			return v, "", nil
		},
	}
}

func container() NodeType {
	return NodeType{
		ID: "mock.container", Label: "Container", Category: "Video", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn}, Outputs: []fg.Port{fileOut},
		Settings: []fg.Setting{
			{Name: "container", Label: "Container", Kind: fg.KindSelect, Options: []string{"mp4", "mkv"}, Default: "mp4"},
		},
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, string, error) {
			c := str(nc.Settings, "container")
			v.Ext = "." + c
			v.Media = v.Media.remuxed(c)
			return v, "", nil
		},
	}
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
		loadFolder(env), reencode(), container(), saveFolder(env),
	}
}

// PropertyType is the id of the property node type; its "type" setting chooses
// the type of its value.
const PropertyType = "property"

// Catalogue returns the node types: the property type, then the mock types.
func Catalogue() []NodeType { return catalogue(newExecEnv(false)) }

// mockProbe stands in for ffprobe on the file at path: it fails when the
// file's name, without the extension and in any case, contains "broken". The
// message names the file, as it is all an item error tells about it.
func mockProbe(path string) error {
	base := filepath.Base(path)
	if strings.Contains(strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base))), "broken") {
		return fmt.Errorf("ffprobe %s: invalid data found when processing input", path)
	}
	return nil
}
