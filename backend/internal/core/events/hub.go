package events

import (
	"slices"
	"sync"
)

// SubscriberBuffer is the capacity of a subscriber's channel in batches (REQ-TECH-RPC-002): one
// Publish call (one stamping of the relay, up to BatchSize events) takes one slot, so a large commit
// never fills the channel of a stream that is being read. A subscriber whose channel is full is dropped, and its stream resets with RESOURCE_EXHAUSTED: the client
// resumes from what it has seen, and nobody else waits for it.
const SubscriberBuffer = 64

// Event is a published event.
type Event struct {
	Seq        int64
	Scopes     []string
	Type       string
	EntityID   string
	RowVersion int64
	Payload    []byte
}

// Hub fans published events out to the subscribers whose scopes match. Safe for concurrent use.
type Hub struct {
	mu   sync.Mutex
	subs map[*Subscriber]struct{}
	head int64 // the highest published_seq handed to Publish (or read at the relay's start)
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{subs: map[*Subscriber]struct{}{}} }

// Subscriber receives the events of its scopes, in published order.
type Subscriber struct {
	owner  Owner
	scopes []string
	ch     chan []Event
	// dropped is set (under the hub's lock) when the channel was closed because it was full.
	dropped bool
	// revoked is set (under the hub's lock) when Revise ended the subscriber: its session lost a
	// scope or ended.
	revoked bool
}

// Owner is whose stream a subscriber feeds: the account and the session of its principal.
type Owner struct {
	UserID    string
	SessionID string
}

// Events delivers the subscriber's events, one batch per Publish call that had any for it, in
// published order. It is closed when the subscriber was too slow.
func (s *Subscriber) Events() <-chan []Event { return s.ch }

func (s *Subscriber) wants(e Event) bool {
	for _, scope := range e.Scopes {
		if slices.Contains(s.scopes, scope) {
			return true
		}
	}
	return false
}

// Subscribe registers a subscriber and returns the head at that moment: every event published
// after it reaches the subscriber; what came before is the caller's to replay.
func (h *Hub) Subscribe(scopes []string) (*Subscriber, int64) { return h.SubscribeAs(Owner{}, scopes) }

// SubscribeAs is Subscribe for the stream of a session, which Revise can reach.
func (h *Hub) SubscribeAs(owner Owner, scopes []string) (*Subscriber, int64) {
	s := &Subscriber{owner: owner, scopes: slices.Clone(scopes), ch: make(chan []Event, SubscriberBuffer)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = struct{}{}
	return s, h.head
}

// Unsubscribe removes a subscriber; calling it again, or for a dropped one, does nothing.
func (h *Hub) Unsubscribe(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.ch)
	}
}

// Publish hands events (in published order) to the subscribers. It never blocks: a subscriber
// whose channel is full is dropped.
func (h *Hub) Publish(events []Event) {
	if len(events) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range events {
		if e.Seq > h.head {
			h.head = e.Seq
		}
	}
	for s := range h.subs {
		var batch []Event
		for _, e := range events {
			if s.wants(e) {
				batch = append(batch, e)
			}
		}
		if len(batch) == 0 {
			continue
		}
		select {
		case s.ch <- batch:
		default:
			s.dropped = true
			delete(h.subs, s)
			close(s.ch)
		}
	}
}

// Dropped reports whether the subscriber was dropped for being too slow.
func (h *Hub) Dropped(s *Subscriber) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return s.dropped
}

// Revoked reports whether Revise ended the subscriber.
func (h *Hub) Revoked(s *Subscriber) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return s.revoked
}

// Revise is AuthzFactsChanged (REALTIME-AND-TRANSPORT §3): the facts of these accounts changed, so
// the scopes of their streams are derived again. derive returns the scopes a stream's session may
// have now, or false when the session ended. A stream that lost a scope (or its session) is ended
// and reports Revoked; its client subscribes again with the scopes it has now. A stream that only
// gained scopes keeps running with them. Other people's streams are not touched. derive runs
// without the hub's lock (it may read the database); a stream that ended meanwhile is left alone.
// Revise returns how many streams it ended.
func (h *Hub) Revise(userIDs []string, derive func(Owner) ([]string, bool)) int {
	h.mu.Lock()
	var targets []*Subscriber
	for s := range h.subs {
		if s.owner.UserID != "" && slices.Contains(userIDs, s.owner.UserID) {
			targets = append(targets, s)
		}
	}
	h.mu.Unlock()

	type revision struct {
		scopes []string
		ok     bool
	}
	revisions := make([]revision, len(targets))
	for i, s := range targets {
		revisions[i].scopes, revisions[i].ok = derive(s.owner)
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	ended := 0
	for i, s := range targets {
		if _, live := h.subs[s]; !live {
			continue
		}
		r := revisions[i]
		lost := !r.ok
		for _, scope := range s.scopes {
			lost = lost || !slices.Contains(r.scopes, scope)
		}
		if lost {
			s.revoked = true
			delete(h.subs, s)
			close(s.ch)
			ended++
			continue
		}
		s.scopes = slices.Clone(r.scopes)
	}
	return ended
}

// raiseHead moves the head forward to seq (the relay's start reads it from outbox_cursor).
func (h *Hub) raiseHead(seq int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if seq > h.head {
		h.head = seq
	}
}

// Head is the highest published_seq the hub knows.
func (h *Hub) Head() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.head
}

// Count is the number of subscribers (the leak check after every test reads it).
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
