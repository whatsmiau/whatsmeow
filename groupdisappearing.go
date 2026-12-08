// Copyright (c) 2026 Verbeux AI
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package whatsmeow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// GetGroupDisappearingTimer returns the disappearing message timer of a group in seconds,
// or 0 when the group keeps its messages.
//
// The value comes from the group cache that SendMessage uses, which is filled by GetJoinedGroups,
// GetGroupInfo and the first message sent to the group, and follows the group notifications after
// that. A group that isn't cached yet is queried once, which is the query the next message to it
// would do anyway.
//
// WhatsApp doesn't apply the timer to a message on its own: the sender has to copy it to the
// message's ContextInfo.Expiration, otherwise the message stays in the group.
func (cli *Client) GetGroupDisappearingTimer(ctx context.Context, jid types.JID) (uint32, error) {
	return groupDisappearingTimer(ctx, cli, jid)
}

// groupDisappearingTimerSource is what GetGroupDisappearingTimer needs; *Client implements it.
type groupDisappearingTimerSource interface {
	getCachedGroupData(ctx context.Context, jid types.JID) (*groupMetaCache, error)
}

func groupDisappearingTimer(ctx context.Context, source groupDisappearingTimerSource, jid types.JID) (uint32, error) {
	if jid.Server != types.GroupServer {
		return 0, fmt.Errorf("can't get the group disappearing timer of a %s chat", jid.Server)
	}
	groupData, err := source.getCachedGroupData(ctx, jid)
	if err != nil {
		return 0, fmt.Errorf("failed to get group info: %w", err)
	} else if groupData == nil {
		return 0, fmt.Errorf("failed to get group info: %w", ErrGroupNotFound)
	}
	return groupData.DisappearingTimer, nil
}

// groupDisappearingTimerSetter is what SetDisappearingTimer needs for groups; *Client implements it.
type groupDisappearingTimerSetter interface {
	sendGroupIQ(context.Context, infoQueryType, types.JID, waBinary.Node) (*waBinary.Node, error)
	forgetGroupData(jid types.JID)
}

func setGroupDisappearingTimer(ctx context.Context, cli groupDisappearingTimerSetter, chat types.JID, timer time.Duration) (err error) {
	if timer == 0 {
		_, err = cli.sendGroupIQ(ctx, iqSet, chat, waBinary.Node{Tag: "not_ephemeral"})
	} else {
		_, err = cli.sendGroupIQ(ctx, iqSet, chat, waBinary.Node{
			Tag: "ephemeral",
			Attrs: waBinary.Attrs{
				"expiration": strconv.Itoa(int(timer.Seconds())),
			},
		})
		if errors.Is(err, ErrIQBadRequest) {
			err = wrapIQError(ErrInvalidDisappearingTimer, err)
		}
	}
	if err == nil {
		// The change may not come back as a notification to the device that made it. Dropping the
		// cached data makes the next message read the group again, whatever else changed meanwhile.
		cli.forgetGroupData(chat)
	}
	return
}

// forgetGroupData drops a group from the group cache, so the next use queries it again.
func (cli *Client) forgetGroupData(jid types.JID) {
	cli.groupCacheLock.Lock()
	delete(cli.groupCache, jid)
	cli.groupCacheLock.Unlock()
}
