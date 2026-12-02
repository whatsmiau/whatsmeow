// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package richresponse

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestRichResponseLegacyFieldsRoundTrip(t *testing.T) {
	const legacy = `{
		"response_id":"response-1",
		"sections":[],
		"footer_sections":[{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"FOATextPrimitive","text":"footer"}}}],
		"embedded_screens":[{"screen_id":"screen-1"}]
	}`

	var got RichResponse
	if err := json.Unmarshal([]byte(legacy), &got); err != nil {
		t.Fatalf("unmarshal legacy response: %v", err)
	}
	if len(got.FooterSections) != 1 {
		t.Fatalf("expected one footer section, got %d", len(got.FooterSections))
	}
	footer, ok := got.FooterSections[0].Model.(*GenAISingleLayoutViewModel)
	if !ok {
		t.Fatalf("expected GenAISingleLayoutViewModel footer, got %T", got.FooterSections[0].Model)
	}
	if text := footer.String(); text != "footer" {
		t.Fatalf("expected footer text %q, got %q", "footer", text)
	}
	if len(got.EmbeddedScreens) != 1 {
		t.Fatalf("expected one embedded screen, got %d", len(got.EmbeddedScreens))
	}

	encoded, err := json.Marshal(&got)
	if err != nil {
		t.Fatalf("marshal legacy response: %v", err)
	}
	var roundTrip RichResponse
	if err = json.Unmarshal(encoded, &roundTrip); err != nil {
		t.Fatalf("unmarshal round-tripped response: %v", err)
	}
	if roundTrip.ResponseID != got.ResponseID || len(roundTrip.FooterSections) != 1 || len(roundTrip.EmbeddedScreens) != 1 {
		t.Fatalf("legacy fields were lost during round trip: %#v", roundTrip)
	}
	if !bytes.Equal(roundTrip.EmbeddedScreens[0], got.EmbeddedScreens[0]) {
		t.Fatalf("embedded screen changed during round trip: got %s, want %s", roundTrip.EmbeddedScreens[0], got.EmbeddedScreens[0])
	}
}

func TestRichResponseAcceptsNewFooterAndScreenShapes(t *testing.T) {
	const newer = `{
		"response_id":"response-2",
		"sections":[],
		"footer_sections":{"items":[{"id":"footer-1"}]},
		"embedded_screens":{"screens":[{"id":"screen-1"}]}
	}`

	var got RichResponse
	if err := json.Unmarshal([]byte(newer), &got); err != nil {
		t.Fatalf("unmarshal response with newer field shapes: %v", err)
	}
	if got.ResponseID != "response-2" {
		t.Fatalf("expected response ID %q, got %q", "response-2", got.ResponseID)
	}
	if len(got.FooterSections) != 0 || len(got.EmbeddedScreens) != 0 {
		t.Fatalf("incompatible new shapes should not populate legacy fields: %#v", got)
	}
}

func TestRichResponseUnmarshalPartialPreservesOmittedFields(t *testing.T) {
	got := populatedRichResponse()
	if err := json.Unmarshal([]byte(`{"response_id":"updated"}`), &got); err != nil {
		t.Fatalf("unmarshal partial response: %v", err)
	}
	if got.ResponseID != "updated" {
		t.Fatalf("expected response ID %q, got %q", "updated", got.ResponseID)
	}
	if len(got.Sections) != 1 || len(got.FooterSections) != 1 || len(got.EmbeddedScreens) != 1 {
		t.Fatalf("omitted slices were not preserved: %#v", got)
	}
}

func TestRichResponseUnmarshalNullIsNoOp(t *testing.T) {
	got := populatedRichResponse()
	want := populatedRichResponse()
	if err := json.Unmarshal([]byte("null"), &got); err != nil {
		t.Fatalf("unmarshal null response: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("top-level null changed the response:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestRichResponseUnmarshalExplicitNullClearsOnlyPresentSlice(t *testing.T) {
	got := populatedRichResponse()
	if err := json.Unmarshal([]byte(`{"sections":null}`), &got); err != nil {
		t.Fatalf("unmarshal explicit null slice: %v", err)
	}
	if got.Sections != nil {
		t.Fatalf("explicit null should clear sections, got %#v", got.Sections)
	}
	if got.ResponseID != "existing" || len(got.FooterSections) != 1 || len(got.EmbeddedScreens) != 1 {
		t.Fatalf("explicit null changed omitted fields: %#v", got)
	}
}

func TestRichResponseUnmarshalIncompatibleOptionalShapesPreservesLegacyFields(t *testing.T) {
	got := populatedRichResponse()
	const newer = `{
		"footer_sections":{"items":[{"id":"footer-1"}]},
		"embedded_screens":{"screens":[{"id":"screen-1"}]}
	}`
	if err := json.Unmarshal([]byte(newer), &got); err != nil {
		t.Fatalf("unmarshal response with newer optional field shapes: %v", err)
	}
	if len(got.FooterSections) != 1 || len(got.EmbeddedScreens) != 1 {
		t.Fatalf("incompatible optional shapes should preserve existing legacy fields: %#v", got)
	}
}

func populatedRichResponse() RichResponse {
	return RichResponse{
		ResponseID:      "existing",
		Sections:        []ViewModelContainer{{}},
		FooterSections:  []ViewModelContainer{{}},
		EmbeddedScreens: []json.RawMessage{json.RawMessage(`{"screen_id":"existing"}`)},
	}
}
