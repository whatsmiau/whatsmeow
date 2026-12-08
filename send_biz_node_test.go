package whatsmeow

import (
	"reflect"
	"testing"

	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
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

func TestGeneratedBizNode(t *testing.T) {
	list := func() *waE2E.Message {
		return &waE2E.Message{ListMessage: &waE2E.ListMessage{ListType: waE2E.ListMessage_SINGLE_SELECT.Enum()}}
	}
	buttons := func() *waE2E.Message { return &waE2E.Message{ButtonsMessage: &waE2E.ButtonsMessage{}} }
	wrap := func(m *waE2E.Message) *waE2E.FutureProofMessage { return &waE2E.FutureProofMessage{Message: m} }
	listAttrs := waBinary.Attrs{"v": "2", "type": "single_select"}

	tests := []struct {
		name      string
		message   *waE2E.Message
		wantTag   string
		wantAttrs waBinary.Attrs
	}{
		{"direct list", list(), "list", listAttrs},
		{"direct buttons", buttons(), "buttons", waBinary.Attrs{}},
		{"ephemeral list", &waE2E.Message{EphemeralMessage: wrap(list())}, "list", listAttrs},
		{"view once buttons", &waE2E.Message{ViewOnceMessage: wrap(buttons())}, "buttons", waBinary.Attrs{}},
		{"view once v2 list", &waE2E.Message{ViewOnceMessageV2: wrap(list())}, "list", listAttrs},
		{"ephemeral view once list", &waE2E.Message{EphemeralMessage: wrap(&waE2E.Message{ViewOnceMessage: wrap(list())})}, "list", listAttrs},
		// Callers that wrap these in DocumentWithCaptionMessage send their own biz node.
		{"list in document with caption", &waE2E.Message{DocumentWithCaptionMessage: wrap(list())}, "", nil},
		{"buttons in document with caption", &waE2E.Message{DocumentWithCaptionMessage: wrap(buttons())}, "", nil},
		{"ephemeral document with caption list", &waE2E.Message{EphemeralMessage: wrap(&waE2E.Message{DocumentWithCaptionMessage: wrap(list())})}, "", nil},
		{"list in other wrappers", &waE2E.Message{BotInvokeMessage: wrap(list())}, "", nil},
		{"button responses", &waE2E.Message{ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{}}, "", nil},
		{"text", &waE2E.Message{Conversation: proto.String("hi")}, "", nil},
		{"empty ephemeral wrapper", &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{}}, "", nil},
	}
	cli := &Client{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := proto.Clone(tt.message)
			content := cli.getMessageContent(waBinary.Node{Tag: "enc"}, tt.message, waBinary.Attrs{}, false, nodeExtraParams{})
			got := bizNodes(content)
			if tt.wantTag == "" {
				if len(got) != 0 {
					t.Fatalf("got biz nodes %v, want none", got)
				}
			} else {
				want := waBinary.Node{Tag: "biz", Content: []waBinary.Node{{Tag: tt.wantTag, Attrs: tt.wantAttrs}}}
				if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
					t.Fatalf("got biz nodes %v, want %v", got, want)
				}
			}
			if !proto.Equal(tt.message, before) {
				t.Fatal("building the node mutated the message")
			}
		})
	}
}

func TestCallerBizNodeIsSentAlone(t *testing.T) {
	callerBiz := []waBinary.Node{{
		Tag:     "biz",
		Content: []waBinary.Node{{Tag: "list", Attrs: waBinary.Attrs{"type": "product_list", "v": "2"}}},
	}}
	message := &waE2E.Message{DocumentWithCaptionMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
		ListMessage: &waE2E.ListMessage{ListType: waE2E.ListMessage_SINGLE_SELECT.Enum()},
	}}}
	content := (&Client{}).getMessageContent(waBinary.Node{Tag: "enc"}, message, waBinary.Attrs{}, false, nodeExtraParams{additionalNodes: &callerBiz})
	got := bizNodes(content)
	if len(got) != 1 || !reflect.DeepEqual(got[0], callerBiz[0]) {
		t.Fatalf("got biz nodes %v, want only the caller's %v", got, callerBiz[0])
	}
}
