package whatsmeow

import (
	"context"
	"errors"
	"testing"

	waSocket "go.mau.fi/whatsmeow/socket"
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
	if got := wrapMessageSendError(ErrNoSession, &sendMessagePhase{}); got != ErrNoSession {
		t.Fatalf("known sentinel error identity changed: %v", got)
	}
	if got := wrapMessageSendError(ErrNotConnected, &sendMessagePhase{}); got != ErrNotConnected {
		t.Fatalf("pre-send connection error identity changed: %v", got)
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
