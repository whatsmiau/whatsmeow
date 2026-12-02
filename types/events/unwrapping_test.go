package events

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

func TestUnwrapMessageDoesNotMutateWrappedMessage(t *testing.T) {
	inner := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}
	raw := &waE2E.Message{
		EphemeralMessage: &waE2E.FutureProofMessage{Message: inner},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: []byte("outer context"),
		},
	}
	before := proto.Clone(raw).(*waE2E.Message)

	if got := UnwrapMessage(raw); got != inner {
		t.Fatal("UnwrapMessage did not return the inner message")
	}
	if !proto.Equal(raw, before) {
		t.Fatal("UnwrapMessage mutated the original protobuf")
	}
}

func TestUnwrapRawStillInheritsWrapperContext(t *testing.T) {
	inner := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}
	raw := &waE2E.Message{
		EphemeralMessage: &waE2E.FutureProofMessage{Message: inner},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: []byte("outer context"),
		},
	}

	event := (&Message{RawMessage: raw}).UnwrapRaw()
	if event.Message != inner {
		t.Fatal("UnwrapRaw did not return the inner message")
	}
	if event.Message.MessageContextInfo != raw.MessageContextInfo {
		t.Fatal("UnwrapRaw did not inherit MessageContextInfo from the wrapper")
	}
	if !event.IsEphemeral {
		t.Fatal("UnwrapRaw did not preserve the ephemeral wrapper flag")
	}
}
