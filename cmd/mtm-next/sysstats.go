package main

import (
	"time"

	tea "ofam.dev/mtm-next/ext/bubbletea"
	"ofam.dev/mtm-next/subsystems/sysstats"
	"ofam.dev/mtm-next/subsystems/values"
)

// systemStatsMsg carries one host sample from the background sampler.
type systemStatsMsg struct{ stats values.SystemStats }

// statsFeed runs the sysstats sampler on its own goroutine and hands each
// sample to the Bubble Tea loop, so the render loop never touches the OS.
// Sampling always runs (a few microseconds per sample) so turning
// chrome.showSystemStats on takes effect without a restart.
type statsFeed struct {
	samples chan values.SystemStats
	stop    chan struct{}
}

// minStatsInterval bounds chrome.systemStatsIntervalMs from below.
const minStatsInterval = 250 * time.Millisecond

func statsInterval(settings values.SettingsReader) time.Duration {
	ms := 2000
	if settings != nil {
		ms = settings.Int("chrome.systemStatsIntervalMs", ms)
	}
	return max(minStatsInterval, time.Duration(ms)*time.Millisecond)
}

func startStatsFeed(interval time.Duration) *statsFeed {
	feed := &statsFeed{samples: make(chan values.SystemStats, 1), stop: make(chan struct{})}
	sysstats.New().Run(interval, feed.stop, func(s values.SystemStats) {
		select {
		case feed.samples <- s:
		default: // the UI has not taken the last sample yet; drop this one
		}
	})
	return feed
}

// next waits for the following sample; nil when the feed is absent.
func (f *statsFeed) next() tea.Cmd {
	if f == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case s := <-f.samples:
			return systemStatsMsg{stats: s}
		case <-f.stop:
			return nil
		}
	}
}

func (f *statsFeed) close() {
	if f != nil {
		select {
		case <-f.stop:
		default:
			close(f.stop)
		}
	}
}

// receiveSystemStats carries the sample on the screen, repaints the chrome
// and waits for the next sample.
func (m model) receiveSystemStats(msg systemStatsMsg) (tea.Model, tea.Cmd) {
	m.screen = m.screen.WithSystemStats(msg.stats)
	next, cmd := m.step(values.LayoutEvent{}, "")
	return next, tea.Batch(cmd, m.stats.next())
}
