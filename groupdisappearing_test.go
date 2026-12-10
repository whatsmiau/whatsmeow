// Copyright (c) 2026 Verbeux AI
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

var (
	testTimerGroup  = types.NewJID("120363000000000001", types.GroupServer)
	testTimerMember = types.NewJID("5511999999999", types.DefaultUserServer)
)

const testTimerDay = uint32(24 * 60 * 60)

func timerGroupInfo(timer uint32) *types.GroupInfo {
	return &types.GroupInfo{
		JID:            testTimerGroup,
		GroupEphemeral: types.GroupEphemeral{IsEphemeral: timer > 0, DisappearingTimer: timer},
		Participants:   []types.GroupParticipant{{JID: testTimerMember, IsAdmin: true}},
	}
}

func timerNotification(children ...waBinary.Node) *waBinary.Node {
	return &waBinary.Node{
		Tag:     "notification",
		Attrs:   waBinary.Attrs{"from": testTimerGroup, "participant": testTimerMember, "t": "1765200000"},
		Content: children,
	}
}

func TestGroupCacheKeepsTheDisappearingTimer(t *testing.T) {
	cli := &Client{groupCache: make(map[types.JID]*groupMetaCache)}

	cli.cacheGroupInfo(timerGroupInfo(testTimerDay), true)
	if got := cli.groupCache[testTimerGroup].DisappearingTimer; got != testTimerDay {
		t.Fatalf("cached timer = %d, want %d", got, testTimerDay)
	}

	cli.cacheGroupInfo(timerGroupInfo(0), true)
	if got := cli.groupCache[testTimerGroup].DisappearingTimer; got != 0 {
		t.Fatalf("cached timer = %d after the group info came without one, want 0", got)
	}
}

func TestGroupNotificationsUpdateTheCachedDisappearingTimer(t *testing.T) {
	cli := &Client{groupCache: make(map[types.JID]*groupMetaCache)}
	cli.cacheGroupInfo(timerGroupInfo(0), true)
	before := cli.groupCache[testTimerGroup]

	steps := []struct {
		name  string
		child waBinary.Node
		want  uint32
	}{
		{name: "turned on", child: waBinary.Node{Tag: "ephemeral", Attrs: waBinary.Attrs{"expiration": "86400"}}, want: testTimerDay},
		{name: "changed", child: waBinary.Node{Tag: "ephemeral", Attrs: waBinary.Attrs{"expiration": "604800"}}, want: 7 * testTimerDay},
		{name: "unrelated change keeps it", child: waBinary.Node{Tag: "locked"}, want: 7 * testTimerDay},
		{name: "turned off", child: waBinary.Node{Tag: "not_ephemeral"}, want: 0},
	}
	for _, step := range steps {
		if _, _, _, err := cli.parseGroupNotification(timerNotification(step.child)); err != nil {
			t.Fatalf("%s: parseGroupNotification returned an error: %v", step.name, err)
		}
		cached := cli.groupCache[testTimerGroup]
		if cached.DisappearingTimer != step.want {
			t.Fatalf("%s: cached timer = %d, want %d", step.name, cached.DisappearingTimer, step.want)
		}
		if !slices.Equal(cached.Members, []types.JID{testTimerMember}) || !slices.Equal(cached.Admins, []types.JID{testTimerMember}) {
			t.Fatalf("%s: the timer change touched the members: %+v", step.name, cached)
		}
	}
	if before.DisappearingTimer != 0 {
		t.Fatal("the notification changed a cache entry that was already handed out")
	}
}

func TestGroupNotificationDoesNotCacheAnUnknownGroup(t *testing.T) {
	cli := &Client{groupCache: make(map[types.JID]*groupMetaCache)}
	cli.updateGroupParticipantCache(&events.GroupInfo{
		JID:       testTimerGroup,
		Ephemeral: &types.GroupEphemeral{IsEphemeral: true, DisappearingTimer: testTimerDay},
	})
	if len(cli.groupCache) != 0 {
		t.Fatal("a timer change created a cache entry without members")
	}
}

type fakeGroupTimerSource struct {
	data  *groupMetaCache
	err   error
	calls []types.JID
}

func (fake *fakeGroupTimerSource) getCachedGroupData(_ context.Context, jid types.JID) (*groupMetaCache, error) {
	fake.calls = append(fake.calls, jid)
	return fake.data, fake.err
}

func TestGroupDisappearingTimer(t *testing.T) {
	source := &fakeGroupTimerSource{data: &groupMetaCache{DisappearingTimer: testTimerDay}}
	got, err := groupDisappearingTimer(context.Background(), source, testTimerGroup)
	if err != nil || got != testTimerDay {
		t.Fatalf("groupDisappearingTimer = %d, %v, want %d", got, err, testTimerDay)
	}
	if !slices.Equal(source.calls, []types.JID{testTimerGroup}) {
		t.Fatalf("unexpected group lookups: %v", source.calls)
	}

	source = &fakeGroupTimerSource{data: &groupMetaCache{}}
	if got, err = groupDisappearingTimer(context.Background(), source, testTimerGroup); err != nil || got != 0 {
		t.Fatalf("groupDisappearingTimer = %d, %v for a group without a timer", got, err)
	}
}

func TestGroupDisappearingTimerReportsALookupThatFailed(t *testing.T) {
	source := &fakeGroupTimerSource{err: ErrNotInGroup}
	if _, err := groupDisappearingTimer(context.Background(), source, testTimerGroup); !errors.Is(err, ErrNotInGroup) {
		t.Fatalf("expected the lookup error, got %v", err)
	}

	source = &fakeGroupTimerSource{}
	if _, err := groupDisappearingTimer(context.Background(), source, testTimerGroup); !errors.Is(err, ErrGroupNotFound) {
		t.Fatalf("expected ErrGroupNotFound for a missing cache entry, got %v", err)
	}
}

func TestGroupDisappearingTimerIsOnlyForGroups(t *testing.T) {
	for _, jid := range []types.JID{testTimerMember, types.NewJID("123", types.HiddenUserServer), types.NewJID("123", types.NewsletterServer), types.StatusBroadcastJID} {
		source := &fakeGroupTimerSource{data: &groupMetaCache{DisappearingTimer: testTimerDay}}
		if _, err := groupDisappearingTimer(context.Background(), source, jid); err == nil {
			t.Fatalf("%s: expected an error", jid)
		}
		if len(source.calls) != 0 {
			t.Fatalf("%s: a chat that isn't a group was looked up as one", jid)
		}
	}
}

func TestGetGroupDisappearingTimerReadsTheGroupCache(t *testing.T) {
	cli := NewClient(&store.Device{}, nil)
	cli.cacheGroupInfo(timerGroupInfo(testTimerDay), true)

	// There is no socket: an answer can only come from the cache.
	got, err := cli.GetGroupDisappearingTimer(context.Background(), testTimerGroup)
	if err != nil || got != testTimerDay {
		t.Fatalf("GetGroupDisappearingTimer = %d, %v, want %d from the cache", got, err, testTimerDay)
	}

	cli.forgetGroupData(testTimerGroup)
	if _, err = cli.GetGroupDisappearingTimer(context.Background(), testTimerGroup); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("expected a group that isn't cached to be queried, got %v", err)
	}
}

type fakeGroupTimerSetter struct {
	iqType    infoQueryType
	jid       types.JID
	content   waBinary.Node
	err       error
	calls     int
	forgotten []types.JID
}

func (fake *fakeGroupTimerSetter) sendGroupIQ(_ context.Context, iqType infoQueryType, jid types.JID, content waBinary.Node) (*waBinary.Node, error) {
	fake.calls++
	fake.iqType = iqType
	fake.jid = jid
	fake.content = content
	return &waBinary.Node{}, fake.err
}

func (fake *fakeGroupTimerSetter) forgetGroupData(jid types.JID) {
	fake.forgotten = append(fake.forgotten, jid)
}

func TestSetGroupDisappearingTimer(t *testing.T) {
	tests := []struct {
		name       string
		timer      time.Duration
		tag        string
		expiration any
	}{
		{name: "24 hours", timer: DisappearingTimer24Hours, tag: "ephemeral", expiration: "86400"},
		{name: "7 days", timer: DisappearingTimer7Days, tag: "ephemeral", expiration: "604800"},
		{name: "off", timer: DisappearingTimerOff, tag: "not_ephemeral"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := &fakeGroupTimerSetter{}
			if err := setGroupDisappearingTimer(context.Background(), fake, testTimerGroup, test.timer); err != nil {
				t.Fatalf("setGroupDisappearingTimer returned an error: %v", err)
			}
			if fake.calls != 1 || fake.iqType != iqSet || fake.jid != testTimerGroup || fake.content.Tag != test.tag || fake.content.Attrs["expiration"] != test.expiration {
				t.Fatalf("unexpected IQ: calls=%d type=%q jid=%s content=%#v", fake.calls, fake.iqType, fake.jid, fake.content)
			}
			if !slices.Equal(fake.forgotten, []types.JID{testTimerGroup}) {
				t.Fatalf("the cached group data was kept after the timer changed: %v", fake.forgotten)
			}
		})
	}
}

func TestSetGroupDisappearingTimerKeepsTheCacheWhenTheChangeFails(t *testing.T) {
	fake := &fakeGroupTimerSetter{err: ErrIQNotAuthorized}
	if err := setGroupDisappearingTimer(context.Background(), fake, testTimerGroup, DisappearingTimer24Hours); !errors.Is(err, ErrIQNotAuthorized) {
		t.Fatalf("expected the IQ error, got %v", err)
	}
	if len(fake.forgotten) != 0 {
		t.Fatal("a rejected change dropped the cached group data")
	}

	fake = &fakeGroupTimerSetter{err: ErrIQBadRequest}
	if err := setGroupDisappearingTimer(context.Background(), fake, testTimerGroup, time.Hour); !errors.Is(err, ErrInvalidDisappearingTimer) {
		t.Fatalf("expected ErrInvalidDisappearingTimer, got %v", err)
	}
	if len(fake.forgotten) != 0 {
		t.Fatal("an invalid timer dropped the cached group data")
	}
}

func TestForgetGroupDataOnlyDropsThatGroup(t *testing.T) {
	other := types.NewJID("120363000000000002", types.GroupServer)
	cli := &Client{groupCache: map[types.JID]*groupMetaCache{testTimerGroup: {}, other: {}}}
	cli.forgetGroupData(testTimerGroup)
	if _, ok := cli.groupCache[testTimerGroup]; ok {
		t.Fatal("the group is still cached")
	}
	if _, ok := cli.groupCache[other]; !ok {
		t.Fatal("another group was dropped")
	}
}
