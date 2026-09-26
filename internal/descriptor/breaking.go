package descriptor

import (
	"fmt"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// BreakingChange describes a wire- or contract-incompatible schema change between two releases.
type BreakingChange struct {
	Target  string `json:"target"`
	Message string `json:"message"`
}

// CheckBreaking compares a previously deployed FileDescriptorSet against a candidate
// FileDescriptorSet and reports removed services, removed RPCs, removed/renumbered
// message fields, or wire-type mutations.
func CheckBreaking(oldFDS, newFDS *descriptorpb.FileDescriptorSet) ([]BreakingChange, error) {
	if oldFDS == nil || len(oldFDS.File) == 0 {
		return nil, nil
	}
	oldFiles, err := protodesc.NewFiles(oldFDS)
	if err != nil {
		return nil, fmt.Errorf("parse old descriptor set: %w", err)
	}
	newFiles, err := protodesc.NewFiles(newFDS)
	if err != nil {
		return nil, fmt.Errorf("parse new descriptor set: %w", err)
	}

	var changes []BreakingChange
	oldFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		// Check services & methods.
		svcs := fd.Services()
		for i := 0; i < svcs.Len(); i++ {
			sd := svcs.Get(i)
			newDesc, err := newFiles.FindDescriptorByName(sd.FullName())
			if err != nil {
				changes = append(changes, BreakingChange{
					Target:  string(sd.FullName()),
					Message: "service was removed",
				})
				continue
			}
			newSD, ok := newDesc.(protoreflect.ServiceDescriptor)
			if !ok {
				changes = append(changes, BreakingChange{
					Target:  string(sd.FullName()),
					Message: "descriptor kind changed from service",
				})
				continue
			}
			for j := 0; j < sd.Methods().Len(); j++ {
				om := sd.Methods().Get(j)
				nm := newSD.Methods().ByName(om.Name())
				if nm == nil {
					changes = append(changes, BreakingChange{
						Target:  string(sd.FullName()) + "/" + string(om.Name()),
						Message: "RPC method was removed",
					})
					continue
				}
				if om.Input().FullName() != nm.Input().FullName() {
					changes = append(changes, BreakingChange{
						Target:  string(sd.FullName()) + "/" + string(om.Name()),
						Message: fmt.Sprintf("request type changed from %s to %s", om.Input().FullName(), nm.Input().FullName()),
					})
				}
				if om.Output().FullName() != nm.Output().FullName() {
					changes = append(changes, BreakingChange{
						Target:  string(sd.FullName()) + "/" + string(om.Name()),
						Message: fmt.Sprintf("response type changed from %s to %s", om.Output().FullName(), nm.Output().FullName()),
					})
				}
				if om.IsStreamingClient() != nm.IsStreamingClient() || om.IsStreamingServer() != nm.IsStreamingServer() {
					changes = append(changes, BreakingChange{
						Target:  string(sd.FullName()) + "/" + string(om.Name()),
						Message: "streaming cardinality changed",
					})
				}
			}
		}

		// Check message fields (wire numbers, kinds, cardinalities).
		msgs := fd.Messages()
		for i := 0; i < msgs.Len(); i++ {
			om := msgs.Get(i)
			newDesc, err := newFiles.FindDescriptorByName(om.FullName())
			if err != nil {
				changes = append(changes, BreakingChange{
					Target:  string(om.FullName()),
					Message: "message type was removed",
				})
				continue
			}
			nm, ok := newDesc.(protoreflect.MessageDescriptor)
			if !ok {
				continue
			}
			for j := 0; j < om.Fields().Len(); j++ {
				of := om.Fields().Get(j)
				nf := nm.Fields().ByNumber(of.Number())
				if nf == nil {
					changes = append(changes, BreakingChange{
						Target:  fmt.Sprintf("%s.%s (#%d)", om.FullName(), of.Name(), of.Number()),
						Message: "field number was removed or renumbered",
					})
					continue
				}
				if of.Kind() != nf.Kind() {
					changes = append(changes, BreakingChange{
						Target:  fmt.Sprintf("%s.%s (#%d)", om.FullName(), of.Name(), of.Number()),
						Message: fmt.Sprintf("field wire kind changed from %s to %s", of.Kind(), nf.Kind()),
					})
				}
				if of.Cardinality() != nf.Cardinality() {
					changes = append(changes, BreakingChange{
						Target:  fmt.Sprintf("%s.%s (#%d)", om.FullName(), of.Name(), of.Number()),
						Message: fmt.Sprintf("field cardinality changed from %s to %s", of.Cardinality(), nf.Cardinality()),
					})
				}
			}
		}
		return true
	})

	return changes, nil
}
