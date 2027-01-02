package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

var (
	errUIClosed = errors.New("窗口或消息循环已退出")
	errUIQuota  = errors.New("系统消息队列已满")
	errUIWait   = errors.New("界面未能及时接收确认请求，本批未开始")
)

// Only Go closures cross threads. The posted message carries no pointers.
// The UI also drains the queue from a timer installed before each batch.
type uiQueue struct {
	window  context.Context
	wake    func() error
	mu      sync.Mutex
	pending []func()
}

func (q *uiQueue) enqueue(fn func(), interactive bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.window.Err() != nil {
		return errUIClosed
	}
	var err error
	if len(q.pending) == 0 {
		err = q.wake()
		if errors.Is(err, errUIQuota) {
			// The window timer is the fallback. Never spin or block a producer.
			err = nil
		}
		if err != nil && interactive {
			return err
		}
	}
	// Preserve reports and completion for the timer even if posting failed.
	q.pending = append(q.pending, fn)
	return err
}

// Leave a long burst of reports for subsequent timer ticks so the UI thread
// can handle paint, tab switches and cancellation between chunks. Completion
// is queued last and keeps the batch timer alive until all reports are shown.
const uiDrainLimit = 256

func (q *uiQueue) drain() {
	q.mu.Lock()
	work := q.pending
	if len(work) > uiDrainLimit {
		work = work[:uiDrainLimit]
		q.pending = q.pending[uiDrainLimit:]
	} else {
		q.pending = nil
	}
	q.mu.Unlock()
	defer clear(work)
	for _, fn := range work {
		if q.window.Err() != nil {
			return
		}
		fn()
	}
}

const uiStartTimeout = 5 * time.Second

func (q *uiQueue) ask(ctx context.Context, fn func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan struct{})
	var claimed atomic.Bool
	err := q.enqueue(func() {
		if !claimed.CompareAndSwap(false, true) {
			return
		}
		defer close(done)
		if ctx.Err() == nil && q.window.Err() == nil {
			fn()
		}
	}, true)
	if err != nil {
		return err
	}
	timer := time.NewTimer(uiStartTimeout)
	defer timer.Stop()
	for {
		select {
		case <-q.window.Done():
			return errUIClosed
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			// Expire only an unclaimed request, never a dialog the user is reading.
			if claimed.CompareAndSwap(false, true) {
				return errUIWait
			}
		case <-done:
			if q.window.Err() != nil {
				return errUIClosed
			}
			return ctx.Err()
		}
	}
}
