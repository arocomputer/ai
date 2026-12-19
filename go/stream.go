package ai

import (
	"context"
	"iter"
	"strings"
	"sync"
)

// StreamEvent is provisional text, or the validated turn when Response is set.
type StreamEvent struct {
	Text     string
	Response *Response
}

// Stream sends one turn and yields text as it arrives, then a final event
// carrying the Response. Text the consumer hasn't read yet is coalesced. A
// failure is the last element, with a non-nil error. Breaking out of the loop
// cancels the request. Turn.OnText is replaced.
func (c *Client) Stream(ctx context.Context, turn Turn) iter.Seq2[StreamEvent, error] {
	return func(yield func(StreamEvent, error) bool) {
		turn := turn
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		var mu sync.Mutex
		var unread strings.Builder
		wake := make(chan struct{}, 1)
		turn.OnText = func(delta string) {
			mu.Lock()
			unread.WriteString(delta)
			mu.Unlock()
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		type outcome struct {
			response Response
			err      error
		}
		done := make(chan outcome, 1)
		go func() {
			response, err := c.Complete(ctx, turn)
			done <- outcome{response, err}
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
			case result := <-done:
				// A cancelled turn never exposes buffered text or its result.
				switch err := ctx.Err(); {
				case err != nil:
					yield(StreamEvent{}, err)
				case !flush():
				case ctx.Err() != nil:
					yield(StreamEvent{}, ctx.Err())
				case result.err != nil:
					yield(StreamEvent{}, result.err)
				default:
					yield(StreamEvent{Response: &result.response}, nil)
				}
				return
			}
		}
	}
}
