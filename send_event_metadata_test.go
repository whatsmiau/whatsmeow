package whatsmeow

import (
	"testing"

	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

func TestClassifyingWrappedImageDoesNotMutateMessage(t *testing.T) {
	inner := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}
	message := &waE2E.Message{
		EphemeralMessage: &waE2E.FutureProofMessage{Message: inner},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: []byte("outer context"),
		},
	}
	before := proto.Clone(message).(*waE2E.Message)

	if got := getTypeFromMessage(message); got != "media" {
		t.Fatalf("message type = %q, want media", got)
	}
	if got := getMediaTypeFromMessage(message); got != "image" {
		t.Fatalf("media type = %q, want image", got)
	}
	if !proto.Equal(message, before) {
		t.Fatal("message classification mutated the original protobuf")
	}
}

func TestEventSendMetadataForDirectAndWrappedMessages(t *testing.T) {
	eventEditType := waE2E.SecretEncryptedMessage_EVENT_EDIT
	directEdit := &waE2E.Message{
		SecretEncryptedMessage: &waE2E.SecretEncryptedMessage{SecretEncType: &eventEditType},
	}
	wrappedEdit := &waE2E.Message{
		EphemeralMessage: &waE2E.FutureProofMessage{Message: directEdit},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: []byte("outer context"),
		},
	}

	tests := []struct {
		name          string
		message       *waE2E.Message
		wantEventType string
		wantEditAttr  types.EditAttribute
	}{
		{
			name:          "event creation",
			message:       &waE2E.Message{EventMessage: &waE2E.EventMessage{}},
			wantEventType: "creation",
		},
		{
			name:          "direct event edit",
			message:       directEdit,
			wantEventType: "edit",
			wantEditAttr:  types.EditAttributeMessageEdit,
		},
		{
			name:          "ephemeral event edit",
			message:       wrappedEdit,
			wantEventType: "edit",
			wantEditAttr:  types.EditAttributeMessageEdit,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := proto.Clone(test.message).(*waE2E.Message)
			msgType := getTypeFromMessage(test.message)
			attrs := waBinary.Attrs{"type": msgType}
			if editAttr := getEditAttribute(test.message); editAttr != types.EditAttributeEmpty {
				attrs["edit"] = string(editAttr)
			}

			if msgType != "event" {
				t.Fatalf("message type = %q, want event", msgType)
			}
			if test.wantEditAttr == types.EditAttributeEmpty {
				if _, ok := attrs["edit"]; ok {
					t.Fatalf("unexpected edit attribute: %v", attrs["edit"])
				}
			} else if got := attrs["edit"]; got != string(test.wantEditAttr) {
				t.Fatalf("edit attribute = %v, want %q", got, test.wantEditAttr)
			}

			content := (&Client{}).getMessageContent(
				waBinary.Node{Tag: "participants"}, test.message, attrs, false, nodeExtraParams{},
			)
			var gotEventType string
			for _, node := range content {
				if node.Tag == "meta" {
					if value, ok := node.Attrs["event_type"].(string); ok {
						gotEventType = value
						break
					}
				}
			}
			if gotEventType != test.wantEventType {
				t.Fatalf("event_type = %q, want %q", gotEventType, test.wantEventType)
			}
			if !proto.Equal(test.message, before) {
				t.Fatal("building event metadata mutated the original protobuf")
			}
		})
	}
}
