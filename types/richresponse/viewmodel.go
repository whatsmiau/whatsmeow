// Copyright (c) 2026 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package richresponse

import (
	"encoding/json"
	"reflect"
	"strings"

	"go.mau.fi/util/exslices"
)

type RichResponse struct {
	ResponseID      string               `json:"response_id"`
	Sections        []ViewModelContainer `json:"sections"`
	FooterSections  []ViewModelContainer `json:"footer_sections,omitempty"`
	EmbeddedScreens []json.RawMessage    `json:"embedded_screens,omitempty"`
}

// UnmarshalJSON keeps support for the legacy footer and embedded screen
// formats while allowing responses that use their newer, incompatible shapes.
func (rr *RichResponse) UnmarshalJSON(data []byte) error {
	var payload struct {
		ResponseID      json.RawMessage `json:"response_id"`
		Sections        json.RawMessage `json:"sections"`
		FooterSections  json.RawMessage `json:"footer_sections"`
		EmbeddedScreens json.RawMessage `json:"embedded_screens"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return err
	}

	updated := *rr
	if payload.ResponseID != nil {
		if err := json.Unmarshal(payload.ResponseID, &updated.ResponseID); err != nil {
			return err
		}
	}
	if payload.Sections != nil {
		sections := append([]ViewModelContainer(nil), updated.Sections...)
		if err := json.Unmarshal(payload.Sections, &sections); err != nil {
			return err
		}
		updated.Sections = sections
	}
	// These fields changed shape in newer responses. Ignore values that cannot
	// be represented by the public legacy fields, but keep decoding the response
	// and preserve the existing value.
	if len(payload.FooterSections) > 0 {
		footerSections := append([]ViewModelContainer(nil), updated.FooterSections...)
		if err := json.Unmarshal(payload.FooterSections, &footerSections); err == nil {
			updated.FooterSections = footerSections
		}
	}
	if len(payload.EmbeddedScreens) > 0 {
		var embeddedScreens []json.RawMessage
		if err := json.Unmarshal(payload.EmbeddedScreens, &embeddedScreens); err == nil {
			updated.EmbeddedScreens = embeddedScreens
		}
	}
	*rr = updated
	return nil
}

type ViewModelContainer struct {
	Model ViewModel `json:"view_model"`
}

type viewModelWrapper struct {
	Model json.RawMessage `json:"view_model"`
}

func (vmc *ViewModelContainer) UnmarshalJSON(data []byte) error {
	var wrapper viewModelWrapper
	err := json.Unmarshal(data, &wrapper)
	if err != nil {
		return err
	}
	val, err := unmarshalWithTypeName[UnknownViewModel](wrapper.Model, viewModelTypes)
	if err == nil {
		vmc.Model = val.(ViewModel)
	}
	return nil
}

type ViewModel interface {
	isViewModel()
	GetPrimitives() []Primitive
	String() string
}

var viewModelTypes = map[string]reflect.Type{
	"GenAISingleLayoutViewModel":  reflect.TypeFor[GenAISingleLayoutViewModel](),
	"GenAIGridLayoutViewModel":    reflect.TypeFor[GenAIGridLayoutViewModel](),
	"GenAIHScrollLayoutViewModel": reflect.TypeFor[GenAIHScrollLayoutViewModel](),
	"GenAIVStackLayoutViewModel":  reflect.TypeFor[GenAIVStackLayoutViewModel](),
}

var (
	_ ViewModel = (*GenAISingleLayoutViewModel)(nil)
	_ ViewModel = (*MultiLayoutViewModel)(nil)
	_ ViewModel = (UnknownViewModel)(nil)
)

func (*GenAISingleLayoutViewModel) isViewModel() {}
func (*MultiLayoutViewModel) isViewModel()       {}
func (UnknownViewModel) isViewModel()            {}

type GenAISingleLayoutViewModel struct {
	TypeName  string             `json:"__typename"`
	Primitive PrimitiveContainer `json:"primitive"`
}

func (vm *GenAISingleLayoutViewModel) String() string {
	return vm.Primitive.Value.String()
}

func (vm *GenAISingleLayoutViewModel) GetPrimitives() []Primitive {
	return []Primitive{vm.Primitive.Value}
}

type MultiLayoutViewModel struct {
	TypeName   string               `json:"__typename"`
	Primitives []PrimitiveContainer `json:"primitives"`
}

func (vm *MultiLayoutViewModel) String() string {
	return strings.Join(exslices.CastFunc(vm.Primitives, func(from PrimitiveContainer) string {
		return from.Value.String()
	}), "\n")
}

func (vm *MultiLayoutViewModel) GetPrimitives() []Primitive {
	return exslices.CastFunc(vm.Primitives, func(from PrimitiveContainer) Primitive {
		return from.Value
	})
}

type GenAIGridLayoutViewModel = MultiLayoutViewModel
type GenAIHScrollLayoutViewModel = MultiLayoutViewModel
type GenAIVStackLayoutViewModel = MultiLayoutViewModel

type UnknownViewModel json.RawMessage

func (vm UnknownViewModel) GetPrimitives() []Primitive {
	return nil
}

func (vm UnknownViewModel) String() string {
	return ""
}
