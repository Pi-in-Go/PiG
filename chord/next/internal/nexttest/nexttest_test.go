// SPDX-License-Identifier: MIT

package nexttest

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"weak"
)

type spyTB struct {
	testing.TB
	errors []string
}

func (s *spyTB) Helper() {}

func (s *spyTB) Errorf(format string, args ...any) {
	s.errors = append(s.errors, fmt.Sprintf(format, args...))
}

func TestExpectCollected(t *testing.T) {
	t.Run("passes when already collectable", func(t *testing.T) {
		var ref weak.Pointer[[4]int]
		func() {
			v := new([4]int)
			ref = weak.Make(v)
		}()
		spy := &spyTB{TB: t}
		ExpectCollected(spy, ref)
		if len(spy.errors) != 0 {
			t.Fatalf("got errors %v, want none", spy.errors)
		}
	})

	t.Run("miss reports still retained when referent stays live", func(t *testing.T) {
		v := new([4]int)
		ref := weak.Make(v)
		spy := &spyTB{TB: t}
		ExpectCollected(spy, ref)
		runtime.KeepAlive(v)
		if len(spy.errors) != 1 {
			t.Fatalf("got %d errors (%v), want 1", len(spy.errors), spy.errors)
		}
		if !strings.Contains(spy.errors[0], "still retained: a real retainer") {
			t.Fatalf("error = %q, want still retained diagnostic", spy.errors[0])
		}
	})

	t.Run("miss reports collected later when referent is released after initial rounds", func(t *testing.T) {
		v := new([4]int)
		ref := weak.Make(v)
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		startGC := ms.NumGC
		done := make(chan struct{})
		go func() {
			defer close(done)
			var cur runtime.MemStats
			for {
				runtime.ReadMemStats(&cur)
				if cur.NumGC >= startGC+12 {
					break
				}
				runtime.Gosched()
			}
			v = nil
		}()
		spy := &spyTB{TB: t}
		ExpectCollected(spy, ref)
		<-done
		if len(spy.errors) != 1 {
			t.Fatalf("got %d errors (%v), want 1", len(spy.errors), spy.errors)
		}
		if !strings.Contains(spy.errors[0], "collected later: pending async work the case did not wait for") {
			t.Fatalf("error = %q, want collected later diagnostic", spy.errors[0])
		}
	})
}
