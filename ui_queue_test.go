package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestUIInteractionEnds(t *testing.T) {
	permanent := errors.New("permanent failure")
	for _, tc := range []struct {
		mode          string
		postErr, want error
	}{
		{"cancel", nil, context.Canceled},
		{"loopExit", nil, errUIClosed},
		{"invalidWindow", errUIClosed, errUIClosed},
		{"permanent", permanent, permanent},
		{"stalled", nil, errUIWait},
		{"quotaTimeout", errUIQuota, errUIWait},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				window, shutdown := context.WithCancel(context.Background())
				defer shutdown()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				calls, ran := 0, false
				q := uiQueue{window: window, wake: func() error {
					calls++
					return tc.postErr
				}}
				done := make(chan error, 1)
				go func() { done <- q.ask(ctx, func() { ran = true }) }()
				synctest.Wait()
				switch tc.mode {
				case "cancel":
					cancel()
				case "loopExit":
					shutdown()
				}
				if err := <-done; !errors.Is(err, tc.want) {
					t.Fatal(err)
				}
				q.drain()
				if ran || calls != 1 {
					t.Fatal("stale request or repeated wake", ran, calls)
				}
			})
		})
	}
}

func TestUIQuotaFallbackAndLongDialog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := uiQueue{window: context.Background(), wake: func() error { return errUIQuota }}
		done := make(chan error, 1)
		var answered bool
		go func() {
			done <- q.ask(context.Background(), func() {
				time.Sleep(2 * uiStartTimeout)
				answered = true
			})
		}()
		synctest.Wait()
		q.drain()
		if err := <-done; err != nil || !answered {
			t.Fatal(err, answered)
		}
	})
}

func TestUIReportsAndCompletionSurvivePostFailure(t *testing.T) {
	window, shutdown := context.WithCancel(t.Context())
	defer shutdown()
	failed := errors.New("post failed")
	wakes, reported := 0, 0
	q := uiQueue{window: window, wake: func() error { wakes++; return failed }}
	busy := true
	for i := range uiDrainLimit {
		err := q.enqueue(func() {
			if reported != i {
				t.Fatal("out of order", reported, i)
			}
			reported++
		}, false)
		if i == 0 && !errors.Is(err, failed) {
			t.Fatal(err)
		}
	}
	q.enqueue(func() { busy = false }, false)
	q.drain()
	if !busy || reported != uiDrainLimit || wakes != 1 {
		t.Fatal(busy, reported, wakes)
	}
	q.drain() // Next timer tick, even if the original wake failed.
	if busy || reported != uiDrainLimit || wakes != 1 {
		t.Fatal(busy, reported, wakes)
	}
	shutdown()
	if err := q.enqueue(func() { busy = true }, false); !errors.Is(err, errUIClosed) {
		t.Fatal(err)
	}
	q.drain()
	if busy || wakes != 1 {
		t.Fatal("queued work after shutdown")
	}
}

func TestUIReportsYieldToInput(t *testing.T) {
	q := uiQueue{window: t.Context(), wake: func() error { return nil }}
	seen := 0
	for i := range 2*uiDrainLimit + 1 {
		if err := q.enqueue(func() {
			if i != seen {
				t.Fatal("out of order", i, seen)
			}
			seen++
		}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []int{uiDrainLimit, 2 * uiDrainLimit, 2*uiDrainLimit + 1} {
		q.drain()
		if seen != want {
			t.Fatal(seen, want)
		}
	}
}
