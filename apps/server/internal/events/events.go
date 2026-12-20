// Package events is an in-process pub/sub used to push live updates to the
// web app over Server-Sent Events.
package events

import (
	"encoding/json"
	"sync"
)

type Event struct {
	Type string `json:"type"` // job.event, job.updated, episode.updated, activity
	Data any    `json:"data"`
}

type Broker struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func NewBroker() *Broker { return &Broker{subs: map[chan []byte]struct{}{}} }

// Subscribe returns a channel of JSON-encoded events and a cancel func.
func (b *Broker) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}

// Publish fans out to subscribers; slow subscribers miss events rather than
// blocking publishers (the client refetches on reconnect).
func (b *Broker) Publish(typ string, data any) {
	if b == nil {
		return
	}
	msg, err := json.Marshal(Event{Type: typ, Data: data})
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- msg:
		default:
		}
	}
}
