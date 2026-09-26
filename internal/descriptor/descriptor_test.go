package descriptor

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func buildEchoFDS(includeCount bool, countType descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FileDescriptorSet {
	fields := []*descriptorpb.FieldDescriptorProto{
		{
			Name:     proto.String("message"),
			JsonName: proto.String("message"),
			Number:   proto.Int32(1),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		},
	}
	if includeCount {
		fields = append(fields, &descriptorpb.FieldDescriptorProto{
			Name:     proto.String("repeat"),
			JsonName: proto.String("repeat"),
			Number:   proto.Int32(2),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:     countType.Enum(),
		})
	}
	return &descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{
			{
				Name:    proto.String("echo/v1/echo.proto"),
				Package: proto.String("echo.v1"),
				Syntax:  proto.String("proto3"),
				MessageType: []*descriptorpb.DescriptorProto{
					{Name: proto.String("SayRequest"), Field: fields},
					{
						Name: proto.String("SayResponse"),
						Field: []*descriptorpb.FieldDescriptorProto{
							{
								Name:     proto.String("reply"),
								JsonName: proto.String("reply"),
								Number:   proto.Int32(1),
								Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
								Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
							},
						},
					},
				},
				Service: []*descriptorpb.ServiceDescriptorProto{
					{
						Name: proto.String("EchoService"),
						Method: []*descriptorpb.MethodDescriptorProto{
							{
								Name:       proto.String("Say"),
								InputType:  proto.String(".echo.v1.SayRequest"),
								OutputType: proto.String(".echo.v1.SayResponse"),
							},
						},
					},
				},
				SourceCodeInfo: &descriptorpb.SourceCodeInfo{
					Location: []*descriptorpb.SourceCodeInfo_Location{
						{
							Path:            []int32{6, 0, 2, 0}, // Service[0].Method[0]
							Span:            []int32{10, 2, 40},
							LeadingComments: proto.String(" Echoes a greeting message back to the caller.\n"),
						},
					},
				},
			},
		},
	}
}

func TestCatalogAndJSONSchema(t *testing.T) {
	raw, err := proto.Marshal(buildEchoFDS(true, descriptorpb.FieldDescriptorProto_TYPE_INT32))
	if err != nil {
		t.Fatalf("marshal fds: %v", err)
	}
	cat, err := LoadBytes(raw)
	if err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}
	m, ok := cat.Lookup("echo.v1.EchoService/Say")
	if !ok {
		t.Fatalf("method not found in catalog")
	}
	if m.Description != "Echoes a greeting message back to the caller." {
		t.Fatalf("unexpected description: %q", m.Description)
	}
	props, _ := m.InputSchema["properties"].(map[string]any)
	if len(props) != 2 {
		t.Fatalf("expected 2 JSON schema properties, got %+v", props)
	}
}

func TestCheckBreaking(t *testing.T) {
	v1 := buildEchoFDS(true, descriptorpb.FieldDescriptorProto_TYPE_INT32)
	v2Same := buildEchoFDS(true, descriptorpb.FieldDescriptorProto_TYPE_INT32)
	if changes, err := CheckBreaking(v1, v2Same); err != nil || len(changes) != 0 {
		t.Fatalf("identical schema flagged breaking: %+v err=%v", changes, err)
	}

	v2TypeChanged := buildEchoFDS(true, descriptorpb.FieldDescriptorProto_TYPE_STRING)
	changes, err := CheckBreaking(v1, v2TypeChanged)
	if err != nil || len(changes) == 0 {
		t.Fatalf("expected breaking change for field wire type change, got %+v err=%v", changes, err)
	}

	v2Removed := buildEchoFDS(false, descriptorpb.FieldDescriptorProto_TYPE_INT32)
	changes, err = CheckBreaking(v1, v2Removed)
	if err != nil || len(changes) == 0 {
		t.Fatalf("expected breaking change for removed field #2, got %+v err=%v", changes, err)
	}
}
