package secrets

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// bubbleBridge executes vault calls on goroutines outside the synctest bubble
// so Chord's internal host.Loop WaitGroup and pooled iter.Pull coroutines stay
// outside the bubble, while all competing writers, barriers, and simulated
// timers execute deterministically inside synctest.Test.
type bridgeCall struct {
	fn    func()
	reply chan struct{}
}

type bubbleBridge struct {
	req   chan bridgeCall
	reply chan chan struct{}
}

func newBubbleBridge(t *testing.T) *bubbleBridge {
	t.Helper()
	b := &bubbleBridge{
		req:   make(chan bridgeCall),
		reply: make(chan chan struct{}),
	}
	var wg sync.WaitGroup
	done := make(chan struct{})
	stopAlloc := make(chan struct{})
	go func() {
		for {
			select {
			case b.reply <- make(chan struct{}):
			case <-stopAlloc:
				return
			}
		}
	}()
	go func() {
		defer close(done)
		for call := range b.req {
			wg.Add(1)
			go func(c bridgeCall) {
				defer wg.Done()
				defer close(c.reply)
				c.fn()
			}(call)
		}
		wg.Wait()
	}()
	t.Cleanup(func() {
		close(stopAlloc)
		close(b.req)
		<-done
	})
	return b
}

func (b *bubbleBridge) do(fn func()) {
	reply := <-b.reply
	b.req <- bridgeCall{fn: fn, reply: reply}
	<-reply
}

// TestSecretsCASSynctest deterministically verifies SecretsClient.Replace CAS
// invariants under concurrent writers and simulated timer interleavings using
// Go's testing/synctest bubble.
func TestSecretsCASSynctest(t *testing.T) {
	ctx := context.Background()
	vault, err := OpenNamedVault(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenNamedVault: %v", err)
	}
	defer func() {
		if err := vault.Close(ctx); err != nil {
			t.Errorf("vault.Close: %v", err)
		}
	}()

	sc := vault.Secrets()
	const thing = ThingID("synctest-cas-thing")

	token, currentRev, err := sc.Put(ctx, thing, []byte("initial-v0"))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	bridge := newBubbleBridge(t)

	synctest.Test(t, func(t *testing.T) {
		// Phase 1: Single-winner atomic CAS across multiple rounds with staggered timers.
		const (
			rounds  = 5
			workers = 8
		)
		for round := range rounds {
			start := make(chan struct{})
			type outcome struct {
				worker  int
				payload []byte
				rev     string
				err     error
			}
			results := make(chan outcome, workers)
			expectedRev := currentRev

			for w := range workers {
				go func(workerID int) {
					<-start
					// Deterministic fake-clock interleaving inside the synctest bubble.
					time.Sleep(time.Duration(workerID%3) * 10 * time.Millisecond)
					payload := fmt.Appendf(nil, "round-%d-worker-%d", round, workerID)
					revCopy := expectedRev
					var (
						newRev     string
						replaceErr error
					)
					bridge.do(func() {
						newRev, replaceErr = sc.Replace(ctx, thing, token, payload, &revCopy)
					})
					results <- outcome{
						worker:  workerID,
						payload: payload,
						rev:     newRev,
						err:     replaceErr,
					}
				}(w)
			}

			// Wait until every worker is durably blocked on <-start, then release them together.
			synctest.Wait()
			close(start)

			var winner *outcome
			winners := 0
			changedErrs := 0
			for range workers {
				res := <-results
				if res.err == nil {
					winners++
					r := res
					winner = &r
				} else if IsSecretError(res.err, ErrChanged) {
					changedErrs++
				} else {
					t.Fatalf("round %d worker %d: unexpected error %v (want nil or ErrChanged)", round, res.worker, res.err)
				}
			}

			if winners != 1 {
				t.Fatalf("round %d: got %d CAS winners, want exactly 1", round, winners)
			}
			if changedErrs != workers-1 {
				t.Fatalf("round %d: got %d ErrChanged losers, want %d", round, changedErrs, workers-1)
			}
			if winner.rev == "" || winner.rev == expectedRev {
				t.Fatalf("round %d: winner revision %q did not advance from %q", round, winner.rev, expectedRev)
			}

			var (
				gotVal []byte
				gotRev string
				getErr error
			)
			bridge.do(func() {
				gotVal, gotRev, getErr = sc.Get(ctx, thing, token)
			})
			if getErr != nil {
				t.Fatalf("round %d Get: %v", round, getErr)
			}
			if gotRev != winner.rev {
				t.Fatalf("round %d: stored revision = %q, want winner revision %q", round, gotRev, winner.rev)
			}
			if !bytes.Equal(gotVal, winner.payload) {
				t.Fatalf("round %d: stored payload = %q, want winner payload %q", round, gotVal, winner.payload)
			}
			currentRev = gotRev
		}

		// Phase 2: Zero lost writes under CAS retry loop with simulated timer backoff.
		var (
			counterToken string
			putErr       error
		)
		bridge.do(func() {
			counterToken, _, putErr = sc.Put(ctx, thing, []byte("0"))
		})
		if putErr != nil {
			t.Fatalf("Put counter: %v", putErr)
		}

		const writers = 6
		var (
			wg        sync.WaitGroup
			mu        sync.Mutex
			seenRevs  = make(map[string]struct{})
			retries   atomic.Int64
			startGate = make(chan struct{})
		)

		for w := range writers {
			wg.Add(1)
			go func(workerID int) {
				defer wg.Done()
				<-startGate
				for {
					var (
						raw    []byte
						rev    string
						getErr error
					)
					bridge.do(func() {
						raw, rev, getErr = sc.Get(ctx, thing, counterToken)
					})
					if getErr != nil {
						t.Errorf("worker %d Get: %v", workerID, getErr)
						return
					}
					n, convErr := strconv.Atoi(string(raw))
					if convErr != nil {
						t.Errorf("worker %d corrupted counter %q: %v", workerID, raw, convErr)
						return
					}
					// Simulated think/interleaving delay before attempting CAS.
					time.Sleep(time.Duration((workerID%3)+1) * 5 * time.Millisecond)
					next := []byte(strconv.Itoa(n + 1))
					expected := rev
					var (
						newRev string
						repErr error
					)
					bridge.do(func() {
						newRev, repErr = sc.Replace(ctx, thing, counterToken, next, &expected)
					})
					if repErr == nil {
						mu.Lock()
						if _, dup := seenRevs[newRev]; dup {
							t.Errorf("duplicate revision %q produced by CAS", newRev)
						}
						seenRevs[newRev] = struct{}{}
						mu.Unlock()
						return
					}
					if !IsSecretError(repErr, ErrChanged) {
						t.Errorf("worker %d Replace: unexpected error %v", workerID, repErr)
						return
					}
					retries.Add(1)
					time.Sleep(2 * time.Millisecond)
				}
			}(w)
		}

		synctest.Wait()
		close(startGate)
		wg.Wait()

		var (
			finalRaw []byte
			finalErr error
		)
		bridge.do(func() {
			finalRaw, _, finalErr = sc.Get(ctx, thing, counterToken)
		})
		if finalErr != nil {
			t.Fatalf("Get final counter: %v", finalErr)
		}
		finalCount, err := strconv.Atoi(string(finalRaw))
		if err != nil {
			t.Fatalf("final counter %q not an integer: %v", finalRaw, err)
		}
		if finalCount != writers {
			t.Fatalf("lost writes detected: final counter = %d, want %d (retries=%d)", finalCount, writers, retries.Load())
		}
		if len(seenRevs) != writers {
			t.Fatalf("seen %d unique revisions, want %d", len(seenRevs), writers)
		}
	})
}

// TestNamedVaultConcurrentSetSynctest deterministically verifies NamedVault.Set
// serialization and zero data corruption under concurrent writers in a synctest bubble.
func TestNamedVaultConcurrentSetSynctest(t *testing.T) {
	ctx := context.Background()
	vault, err := OpenNamedVault(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenNamedVault: %v", err)
	}
	defer func() {
		if err := vault.Close(ctx); err != nil {
			t.Errorf("vault.Close: %v", err)
		}
	}()

	bridge := newBubbleBridge(t)

	synctest.Test(t, func(t *testing.T) {
		const workers = 8
		validValues := make(map[string]struct{}, workers)
		start := make(chan struct{})
		var wg sync.WaitGroup

		for w := range workers {
			val := fmt.Sprintf("named-secret-value-%02d", w)
			validValues[val] = struct{}{}
			wg.Add(1)
			go func(workerID int, payload string) {
				defer wg.Done()
				<-start
				time.Sleep(time.Duration(workerID%4) * 5 * time.Millisecond)
				now := time.Now()
				var setErr error
				bridge.do(func() {
					setErr = vault.Set(ctx, "shared.api.key", payload, now)
				})
				if setErr != nil {
					t.Errorf("worker %d Set: %v", workerID, setErr)
				}
			}(w, val)
		}

		synctest.Wait()
		close(start)
		wg.Wait()

		var (
			got    string
			ok     bool
			getErr error
		)
		bridge.do(func() {
			got, _, ok, getErr = vault.Get(ctx, "shared.api.key")
		})
		if getErr != nil {
			t.Fatalf("vault.Get: %v", getErr)
		}
		if !ok {
			t.Fatalf("vault.Get: shared.api.key missing after concurrent Set")
		}
		if _, valid := validValues[got]; !valid {
			t.Fatalf("vault.Get returned corrupted value %q not in written set", got)
		}
	})
}
