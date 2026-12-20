package ai

import (
	"context"
	"iter"
	"strings"
	"sync"
)

// StreamEvent is provisional text, or the validated turn when Reply is set.
type StreamEvent struct {
	Text  string
	Reply *Reply
}

// Stream sends one turn and yields text as it arrives, then a final event
// carrying the Reply. Text the consumer hasn't read yet is coalesced. A
// failure is the last element, with a non-nil error. Breaking out of the loop
// cancels the request and waits for it to end, so OnStats and OnRetry never run
// afterwards. A KeyFunc that is slow to notice the cancellation still can.
func (c *Client) Stream(ctx context.Context, turn Turn) iter.Seq2[StreamEvent, error] {
	return func(yield func(StreamEvent, error) bool) {
		ctx, cancel := context.WithCancel(ctx)
		var mu sync.Mutex
		var unread strings.Builder
		wake := make(chan struct{}, 1)
		onText := func(delta string) {
			mu.Lock()
			unread.WriteString(delta)
			mu.Unlock()
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		var reply Reply
		var failure error
		done := make(chan struct{})
		go func() {
			defer close(done)
			reply, failure = c.run(ctx, turn, onText)
		}()
		defer func() {
			cancel()
			<-done
		}()
		flush := func() bool {
			mu.Lock()
			text := unread.String()
			unread.Reset()
			mu.Unlock()
			return text == "" || yield(StreamEvent{Text: text}, nil)
		}
		for {
			select {
			case <-wake:
				if err := ctx.Err(); err != nil {
					yield(StreamEvent{}, err)
					return
				}
				if !flush() {
					return
				}
			case <-done:
				// A cancelled turn never exposes buffered text or its result.
				switch err := ctx.Err(); {
				case err != nil:
					yield(StreamEvent{}, err)
				case !flush():
				case ctx.Err() != nil:
					yield(StreamEvent{}, ctx.Err())
				case failure != nil:
					yield(StreamEvent{}, failure)
				default:
					yield(StreamEvent{Reply: &reply}, nil)
				}
				return
			}
		}
	}
}
