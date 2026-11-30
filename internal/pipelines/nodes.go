package pipelines

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"

	fg "github.com/AndresBott/videoconv/libs/flowgraph"
)

// streamFile is the stream type of video items.
const streamFile = "file"

// video is the item flowing through a pipeline.
type video struct {
	Name string
	Tags []string
	Ext  string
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

var fileIn = fg.Port{Name: "in", Label: "In", Type: streamFile, Stream: true}
var fileOut = fg.Port{Name: "out", Label: "Out", Type: streamFile, Stream: true}

// textList reads a textList setting, which may be []string or []any.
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

func loadFolder() NodeType {
	return NodeType{
		ID: "mock.load_folder", Label: "Load videos from folder", Category: "Sources", Role: fg.RoleSource,
		Inputs:  []fg.Port{{Name: "folder", Label: "Folder", Type: string(fg.Path)}},
		Outputs: []fg.Port{{Name: "files", Label: "Files", Type: streamFile, Stream: true}},
		Settings: []fg.Setting{
			{Name: "files", Label: "Files", Kind: fg.KindTextList, Default: []any{"movie.mkv"}},
		},
		Emit: func(_ context.Context, nc fg.NodeContext) ([]video, error) {
			files := textList(nc.Settings["files"])
			items := make([]video, 0, len(files))
			for _, f := range files {
				ext := path.Ext(f)
				items = append(items, video{Name: strings.TrimSuffix(f, ext), Ext: ext})
			}
			return items, nil
		},
	}
}

func reencode() NodeType {
	return NodeType{
		ID: "mock.reencode", Label: "Re-encode", Category: "Video", Role: fg.RoleTransform,
		Inputs: []fg.Port{fileIn}, Outputs: []fg.Port{fileOut},
		Settings: []fg.Setting{
			{Name: "quality", Label: "Quality", Kind: fg.KindSelect, Options: []string{"high", "low"}, Default: "high"},
			{Name: "tag", Label: "Tag", Kind: fg.KindText, Default: ""},
		},
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, error) {
			tag := str(nc.Settings, "tag")
			if tag == "" {
				tag = str(nc.Settings, "quality")
			}
			v.Tags = append(slices.Clone(v.Tags), tag)
			return v, nil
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
		Process: func(_ context.Context, nc fg.NodeContext, v video) (video, error) {
			v.Ext = "." + str(nc.Settings, "container")
			return v, nil
		},
	}
}

func saveFolder(rec *recorder) NodeType {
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
			return rec.record(path.Join(str(nc.Values, "folder"), name))
		},
	}
}

func catalogue(rec *recorder) []NodeType {
	return []NodeType{
		fg.PropertyNodeType[video]("property.text", "Text property", fg.Text),
		fg.PropertyNodeType[video]("property.number", "Number property", fg.Number),
		fg.PropertyNodeType[video]("property.bool", "Toggle property", fg.Bool),
		fg.PropertyNodeType[video]("property.path", "Folder property", fg.Path),
		loadFolder(), reencode(), container(), saveFolder(rec),
	}
}

// Catalogue returns the node types: the property types, then the mock types.
func Catalogue() []NodeType { return catalogue(newRecorder()) }
