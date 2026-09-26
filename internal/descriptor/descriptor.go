package descriptor

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// MethodInfo describes one RPC method discovered from a compiled FileDescriptorSet.
type MethodInfo struct {
	Package         string         `json:"package"`
	Service         string         `json:"service"`         // fully-qualified pkg.Service
	ShortService    string         `json:"short_service"`   // Service
	Method          string         `json:"method"`          // MethodName
	Procedure       string         `json:"procedure"`       // pkg.Service/MethodName
	Description     string         `json:"description,omitempty"`
	ClientStreaming bool           `json:"client_streaming,omitempty"`
	ServerStreaming bool           `json:"server_streaming,omitempty"`
	InputName       string         `json:"input_name"`
	OutputName      string         `json:"output_name"`
	InputSchema     map[string]any `json:"input_schema"`
	SampleInput     map[string]any `json:"sample_input"`
}

// Catalog holds indexed Protobuf services and methods from a FileDescriptorSet.
type Catalog struct {
	FDS     *descriptorpb.FileDescriptorSet
	Methods []MethodInfo
	byProc  map[string]MethodInfo
}

// LoadFile reads and parses a compiled protobuf FileDescriptorSet (e.g. from `buf build -o descriptors.binpb`).
func LoadFile(path string) (*Catalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read descriptor set %s: %w", path, err)
	}
	return LoadBytes(raw)
}

// LoadBytes unmarshals a serialized FileDescriptorSet into a searchable Catalog.
func LoadBytes(raw []byte) (*Catalog, error) {
	var fds descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(raw, &fds); err != nil {
		return nil, fmt.Errorf("unmarshal FileDescriptorSet: %w", err)
	}
	return FromFDS(&fds)
}

// FromFDS builds a Catalog directly from an in-memory FileDescriptorSet.
func FromFDS(fds *descriptorpb.FileDescriptorSet) (*Catalog, error) {
	if fds == nil {
		return &Catalog{byProc: map[string]MethodInfo{}}, nil
	}
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		return nil, fmt.Errorf("build protodesc registry: %w", err)
	}

	cat := &Catalog{
		FDS:    fds,
		byProc: map[string]MethodInfo{},
	}

	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		pkg := string(fd.Package())
		svcs := fd.Services()
		for i := 0; i < svcs.Len(); i++ {
			sd := svcs.Get(i)
			fullSvc := string(sd.FullName())
			methods := sd.Methods()
			for j := 0; j < methods.Len(); j++ {
				md := methods.Get(j)
				loc := fd.SourceLocations().ByDescriptor(md)
				desc := cleanComment(loc.LeadingComments)
				if desc == "" {
					desc = cleanComment(loc.TrailingComments)
				}
				proc := fullSvc + "/" + string(md.Name())
				mi := MethodInfo{
					Package:         pkg,
					Service:         fullSvc,
					ShortService:    string(sd.Name()),
					Method:          string(md.Name()),
					Procedure:       proc,
					Description:     desc,
					ClientStreaming: md.IsStreamingClient(),
					ServerStreaming: md.IsStreamingServer(),
					InputName:       string(md.Input().FullName()),
					OutputName:      string(md.Output().FullName()),
					InputSchema:     BuildJSONSchema(md.Input()),
					SampleInput:     SampleJSON(md.Input()),
				}
				cat.Methods = append(cat.Methods, mi)
				cat.byProc[proc] = mi
			}
		}
		return true
	})

	sort.Slice(cat.Methods, func(i, j int) bool {
		return cat.Methods[i].Procedure < cat.Methods[j].Procedure
	})
	return cat, nil
}

// Lookup returns a MethodInfo by procedure (`pkg.Service/Method`).
func (c *Catalog) Lookup(procedure string) (MethodInfo, bool) {
	if c == nil {
		return MethodInfo{}, false
	}
	m, ok := c.byProc[strings.TrimLeft(procedure, "/")]
	return m, ok
}

func cleanComment(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}
