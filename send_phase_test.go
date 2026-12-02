package whatsmeow

import (
	"context"
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	waSocket "go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

func TestWrapMessageSendErrorTracksTransmissionPhase(t *testing.T) {
	cause := errors.New("failed to prepare encrypted payload")
	wrapped := wrapMessageSendError(cause, &sendMessagePhase{})
	if !errors.Is(wrapped, ErrMessageNotSent) {
		t.Fatal("pre-transmission error should be marked not sent")
	}
	if !errors.Is(wrapped, cause) {
		t.Fatal("wrapped error should preserve its cause")
	}
	if wrapped.Error() != cause.Error() {
		t.Fatalf("error text = %q, want %q", wrapped.Error(), cause.Error())
	}
	preSendCancellation := wrapMessageSendError(context.Canceled, &sendMessagePhase{})
	if !errors.Is(preSendCancellation, ErrMessageNotSent) || !errors.Is(preSendCancellation, context.Canceled) {
		t.Fatalf("pre-send cancellation was not marked not sent: %v", preSendCancellation)
	}

	phase := &sendMessagePhase{messageTransmissionAttempted: true}
	postSendFailure := wrapMessageSendError(cause, phase)
	if !errors.Is(postSendFailure, ErrMessageDeliveryUnknown) || !errors.Is(postSendFailure, cause) {
		t.Fatalf("post-transmission error was not marked unknown: %v", postSendFailure)
	}

	storeErr := &MessageStoreError{cause: cause}
	if got := wrapMessageSendError(storeErr, &sendMessagePhase{}); got != storeErr {
		t.Fatalf("specific store error was replaced: %v", got)
	}
	for _, sentinel := range []error{ErrNoSession, ErrNotConnected} {
		got := wrapMessageSendError(sentinel, &sendMessagePhase{})
		if !errors.Is(got, ErrMessageNotSent) || !errors.Is(got, sentinel) {
			t.Errorf("pre-transmission error %v was not marked not sent with its cause preserved: %v", sentinel, got)
		}
	}
	postSendDisconnect := wrapMessageSendError(ErrNotConnected, phase)
	if !errors.Is(postSendDisconnect, ErrMessageDeliveryUnknown) || !errors.Is(postSendDisconnect, ErrNotConnected) {
		t.Fatalf("post-send disconnect was not preserved as unknown: %v", postSendDisconnect)
	}

	for _, cause := range []error{waSocket.ErrFrameTooLarge, waSocket.ErrSocketClosed} {
		preWriteFailure := wrapMessageSendError(cause, &sendMessagePhase{messageTransmissionAttempted: true})
		if !errors.Is(preWriteFailure, ErrMessageNotSent) {
			t.Errorf("pre-write socket error %v was not marked not sent", cause)
		}
	}

	closedDuringRetry := wrapMessageSendError(waSocket.ErrSocketClosed, &sendMessagePhase{
		messageTransmissionAttempted: true,
		messageFrameWriteSucceeded:   true,
	})
	if !errors.Is(closedDuringRetry, ErrMessageDeliveryUnknown) {
		t.Fatalf("socket closed during retry was not marked unknown: %v", closedDuringRetry)
	}

	definitiveRejectionPhase := &sendMessagePhase{
		messageTransmissionAttempted: true,
		messageFrameWriteSucceeded:   true,
	}
	definitiveRejection := wrapMessageSendError(ErrServerReturnedError, definitiveRejectionPhase)
	if definitiveRejection != ErrServerReturnedError {
		t.Fatalf("definitive server rejection was changed: %v", definitiveRejection)
	}

	retriedPhase := &sendMessagePhase{
		messageTransmissionAttempted: true,
		messageFrameWriteSucceeded:   true,
	}
	retriedCtx := context.WithValue(context.Background(), sendMessagePhaseContextKey{}, retriedPhase)
	markMessageRetryAfterUnconfirmedWrite(retriedCtx)
	retriedRejection := wrapMessageSendError(ErrServerReturnedError, retriedPhase)
	if !errors.Is(retriedRejection, ErrMessageDeliveryUnknown) || !errors.Is(retriedRejection, ErrServerReturnedError) {
		t.Fatalf("server rejection after an unconfirmed first write was not marked unknown: %v", retriedRejection)
	}
}

func TestSendMessageWithDeliveryStatusMarksPreSendErrors(t *testing.T) {
	client := &Client{Store: &store.Device{}}
	message := &waE2E.Message{}
	adJID := types.JID{User: "123", Server: types.DefaultUserServer, Device: 1}
	regularJID := types.NewJID("123", types.DefaultUserServer)

	_, err := client.SendMessageWithDeliveryStatus(context.Background(), adJID, message)
	if !errors.Is(err, ErrMessageNotSent) || !errors.Is(err, ErrRecipientADJID) {
		t.Fatalf("new API did not classify AD JID validation as not sent: %v", err)
	}
	if _, err = client.SendMessage(context.Background(), adJID, message); err != ErrRecipientADJID {
		t.Fatalf("legacy API changed AD JID validation error: %v", err)
	}

	_, err = client.SendMessageWithDeliveryStatus(context.Background(), regularJID, message)
	if !errors.Is(err, ErrMessageNotSent) || !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("new API did not classify missing login as not sent: %v", err)
	}
	if _, err = client.SendMessage(context.Background(), regularJID, message); err != ErrNotLoggedIn {
		t.Fatalf("legacy API changed missing login error: %v", err)
	}

	var nilClient *Client
	_, err = nilClient.SendMessageWithDeliveryStatus(context.Background(), regularJID, message)
	if !errors.Is(err, ErrMessageNotSent) || !errors.Is(err, ErrClientIsNil) {
		t.Fatalf("new API did not classify nil client as not sent: %v", err)
	}
	if _, err = nilClient.SendMessage(context.Background(), regularJID, message); err != ErrClientIsNil {
		t.Fatalf("legacy API changed nil client error: %v", err)
	}
}

func TestMarkMessageTransmissionAttemptedOnlyForMessageNodes(t *testing.T) {
	phase := &sendMessagePhase{}
	ctx := context.WithValue(context.Background(), sendMessagePhaseContextKey{}, phase)

	markMessageTransmissionAttempted(ctx, "iq")
	if phase.messageTransmissionAttempted {
		t.Fatal("IQ query must not mark the message as transmitted")
	}

	markMessageTransmissionAttempted(ctx, "message")
	if !phase.messageTransmissionAttempted {
		t.Fatal("message node write should mark transmission attempted")
	}

	markMessageFrameWriteSucceeded(ctx, "iq")
	if phase.messageFrameWriteSucceeded {
		t.Fatal("IQ writes must not mark a message frame as written")
	}
	markMessageFrameWriteSucceeded(ctx, "message")
	if !phase.messageFrameWriteSucceeded {
		t.Fatal("successful message node write should be recorded")
	}
}
