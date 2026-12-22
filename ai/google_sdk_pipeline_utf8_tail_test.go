package ai

import (
	"testing"
)

func TestGoogleProcessStreamResponseIgnoresIncompleteUTF8TailWithoutFlush(t *testing.T) {
	executor := &continuationExecutor{}
	var gotErr error
	done := make(chan struct{})

	executor.run(func(turn *continuationTurn) {
		defer close(done)
		stream := newWebReadableStream(executor, true)
		resp := &googleFetchResponse{body: stream}
		iter := googleProcessStreamResponse(executor, resp, 0)

		// Enqueue an incomplete 3-byte UTF-8 sequence (missing its final byte) and close.
		// Upstream @google/genai calls decoder.decode(chunk, { stream: true }) and never flushes on done,
		// so trailing incomplete UTF-8 bytes do not materialize into buffer text (index.mjs:13793-13856).
		stream.enqueue([]byte{0xe2, 0x82})
		stream.closeController()

		settled := awaitContinuation(turn, iter.next(nil).settled)
		gotErr = settled.err
	})

	<-done
	if gotErr != nil {
		t.Fatalf("error = %v, want nil", gotErr)
	}
}
