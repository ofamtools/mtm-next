package main

import (
	"time"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
)

const defaultStoreWatchInterval = 200 * time.Millisecond

// storeRevMsg delivers an external SQLite revision advance from the background watcher.
type storeRevMsg struct {
	rev  int64
	feed *storeWatchFeed
}

// storeWatchFeed polls SyncExternalRev off the UI thread so external writers
// (daemon, CLI, peer agents) refresh the EntityCache and notify the UI loop
// without executing synchronous SQLite queries on the UI thread.
type storeWatchFeed struct {
	updates chan int64
	stop    chan struct{}
	done    chan struct{}
}

func startStoreWatchFeed(interval time.Duration, proto *subsystems.Prototype) *storeWatchFeed {
	if proto == nil || proto.Records() == nil {
		return nil
	}
	if interval <= 0 {
		interval = defaultStoreWatchInterval
	}
	feed := &storeWatchFeed{
		updates: make(chan int64, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go func() {
		defer close(feed.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-feed.stop:
				return
			case <-ticker.C:
				if changed, _, _ := proto.Records().SyncExternalRev(); changed {
					rev := proto.Records().Reader().Rev()
					select {
					case feed.updates <- rev:
					default:
						// Coalesce if UI has not consumed the prior rev yet.
						select {
						case <-feed.updates:
						default:
						}
						select {
						case feed.updates <- rev:
						default:
						}
					}
				}
			}
		}
	}()
	return feed
}

func (f *storeWatchFeed) next() tea.Cmd {
	if f == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case rev := <-f.updates:
			return storeRevMsg{rev: rev, feed: f}
		case <-f.stop:
			return nil
		}
	}
}

func (f *storeWatchFeed) close() {
	if f != nil {
		select {
		case <-f.stop:
		default:
			close(f.stop)
		}
		<-f.done
	}
}

func (m model) receiveStoreRev(msg storeRevMsg) (tea.Model, tea.Cmd) {
	if msg.feed != nil && msg.feed != m.storeWatch {
		return m, nil
	}
	next, cmd := m.step(values.StoreRevEvent{Rev: msg.rev}, "")
	return next, tea.Batch(cmd, m.storeWatch.next())
}
