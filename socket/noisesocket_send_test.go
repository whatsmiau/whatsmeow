package socket

import (
	"context"
	"errors"
	"testing"
)

func TestSendFrameWithWriteStatusReportsCancellationBeforeWrite(t *testing.T) {
	noiseSocket := &NoiseSocket{}
	noiseSocket.writeLock.Lock()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan struct {
		writeStarted bool
		err          error
	}, 1)
	go func() {
		writeStarted, err := noiseSocket.SendFrameWithWriteStatus(ctx, nil)
		result <- struct {
			writeStarted bool
			err          error
		}{writeStarted, err}
	}()
	cancel()
	noiseSocket.writeLock.Unlock()

	got := <-result
	if got.writeStarted {
		t.Fatal("write goroutine started after context was canceled while waiting for the lock")
	}
	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("SendFrame error = %v, want context.Canceled", got.err)
	}
	if got.err.Error() != context.Canceled.Error() {
		t.Fatalf("SendFrame error text = %q, want %q", got.err.Error(), context.Canceled.Error())
	}
}
