package whatsmeow

import (
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

func bizNodes(content []waBinary.Node) []waBinary.Node {
	var nodes []waBinary.Node
	for _, node := range content {
		if node.Tag == "biz" {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func generatedBizNodes(message *waE2E.Message, extra *[]waBinary.Node) []waBinary.Node {
	content := (&Client{}).getMessageContent(waBinary.Node{Tag: "enc"}, message, waBinary.Attrs{}, false, nodeExtraParams{additionalNodes: extra})
	return bizNodes(content)
}

func testList() *waE2E.Message {
	return &waE2E.Message{ListMessage: &waE2E.ListMessage{ListType: waE2E.ListMessage_SINGLE_SELECT.Enum()}}
}

func testButtons() *waE2E.Message {
	return &waE2E.Message{ButtonsMessage: &waE2E.ButtonsMessage{}}
}

func futureProof(m *waE2E.Message) *waE2E.FutureProofMessage {
	return &waE2E.FutureProofMessage{Message: m}
}

func deviceSent(m *waE2E.Message) *waE2E.Message {
	return &waE2E.Message{DeviceSentMessage: &waE2E.DeviceSentMessage{DestinationJID: proto.String("123@s.whatsapp.net"), Message: m}}
}

var (
	listBiz    = waBinary.Node{Tag: "biz", Content: []waBinary.Node{{Tag: "list", Attrs: waBinary.Attrs{"v": "2", "type": "single_select"}}}}
	buttonsBiz = waBinary.Node{Tag: "biz", Content: []waBinary.Node{{Tag: "buttons", Attrs: waBinary.Attrs{}}}}
)

func TestGeneratedBizNode(t *testing.T) {
	tests := []struct {
		name    string
		message *waE2E.Message
		want    *waBinary.Node
	}{
		{"direct list", testList(), &listBiz},
		{"direct buttons", testButtons(), &buttonsBiz},
		{"ephemeral list", &waE2E.Message{EphemeralMessage: futureProof(testList())}, &listBiz},
		{"view once buttons", &waE2E.Message{ViewOnceMessage: futureProof(testButtons())}, &buttonsBiz},
		{"view once v2 extension list", &waE2E.Message{ViewOnceMessageV2Extension: futureProof(testList())}, &listBiz},
		{"ephemeral view once list", &waE2E.Message{EphemeralMessage: futureProof(&waE2E.Message{ViewOnceMessage: futureProof(testList())})}, &listBiz},
		// Retries to our own devices wrap the stored message in DeviceSentMessage.
		{"device sent list", deviceSent(testList()), &listBiz},
		{"device sent buttons", deviceSent(testButtons()), &buttonsBiz},
		{"device sent ephemeral list", deviceSent(&waE2E.Message{EphemeralMessage: futureProof(testList())}), &listBiz},
		// Callers that wrap these in DocumentWithCaptionMessage send their own biz node.
		{"list in document with caption", &waE2E.Message{DocumentWithCaptionMessage: futureProof(testList())}, nil},
		{"buttons in document with caption", &waE2E.Message{DocumentWithCaptionMessage: futureProof(testButtons())}, nil},
		{"ephemeral document with caption list", &waE2E.Message{EphemeralMessage: futureProof(&waE2E.Message{DocumentWithCaptionMessage: futureProof(testList())})}, nil},
		{"device sent document with caption list", deviceSent(&waE2E.Message{DocumentWithCaptionMessage: futureProof(testList())}), nil},
		{"button responses", &waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{}}, nil},
		{"text", &waE2E.Message{Conversation: proto.String("hi")}, nil},
		{"empty ephemeral wrapper", &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{}}, nil},
		{"empty device sent wrapper", &waE2E.Message{DeviceSentMessage: &waE2E.DeviceSentMessage{}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := proto.Clone(tt.message)
			got := generatedBizNodes(tt.message, nil)
			if tt.want == nil {
				if len(got) != 0 {
					t.Fatalf("got biz nodes %v, want none", got)
				}
			} else if len(got) != 1 || !reflect.DeepEqual(got[0], *tt.want) {
				t.Fatalf("got biz nodes %v, want %v", got, *tt.want)
			}
			if !proto.Equal(tt.message, before) {
				t.Fatal("building the node mutated the message")
			}
		})
	}
}

// Every wrapper events.UnwrapMessage opens, except DocumentWithCaptionMessage,
// must still get the generated biz node. Fails if upstream adds a wrapper that
// unwrapButtonContainer does not know about.
func TestBizNodeWrappersMatchUnwrapMessage(t *testing.T) {
	fields := (&waE2E.Message{}).ProtoReflect().Descriptor().Fields()
	fpName := (&waE2E.FutureProofMessage{}).ProtoReflect().Descriptor().FullName()
	checked := 0
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		if field.Kind() != protoreflect.MessageKind || field.Message().FullName() != fpName {
			continue
		}
		message := &waE2E.Message{}
		message.ProtoReflect().Set(field, protoreflect.ValueOfMessage(futureProof(testList()).ProtoReflect()))
		opened := events.UnwrapMessage(message).GetListMessage() != nil
		wantBiz := opened && field.Name() != "documentWithCaptionMessage"
		got := generatedBizNodes(message, nil)
		if wantBiz && (len(got) != 1 || !reflect.DeepEqual(got[0], listBiz)) {
			t.Errorf("%s: got biz nodes %v, want %v", field.Name(), got, listBiz)
		} else if !wantBiz && len(got) != 0 {
			t.Errorf("%s: got biz nodes %v, want none", field.Name(), got)
		}
		if opened {
			checked++
		}
	}
	if checked < 10 {
		t.Fatalf("only %d wrappers opened by events.UnwrapMessage; the field scan is broken", checked)
	}
}

func TestCallerBizNodeIsSentAlone(t *testing.T) {
	callerBiz := []waBinary.Node{{
		Tag:     "biz",
		Content: []waBinary.Node{{Tag: "list", Attrs: waBinary.Attrs{"type": "product_list", "v": "2"}}},
	}}
	message := &waE2E.Message{DocumentWithCaptionMessage: futureProof(testList())}
	got := generatedBizNodes(message, &callerBiz)
	if len(got) != 1 || !reflect.DeepEqual(got[0], callerBiz[0]) {
		t.Fatalf("got biz nodes %v, want only the caller's %v", got, callerBiz[0])
	}
}
