// Package tui is the Bubble Tea interface of ballast.
package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/moby/moby/client"

	"github.com/jcgay/ballast/internal/clean"
	"github.com/jcgay/ballast/internal/hostdisk"
	"github.com/jcgay/ballast/internal/usage"
)

type listsLoadedMsg struct {
	snap usage.Snapshot
	err  error
}

type dfDoneMsg struct {
	snap usage.Snapshot
	err  error
	took time.Duration
}

type tickMsg time.Time

// Source is the Docker API the loader needs; *client.Client satisfies it.
type Source interface {
	clean.Docker
	DiskUsage(context.Context, client.DiskUsageOptions) (client.DiskUsageResult, error)
}

const listsTimeout = 30 * time.Second

// loader reads Docker. The plain lists answer at once; /system/df can take
// minutes on a big host, so it runs in the background. scanning and started
// are only touched from Update (startDF and state.apply), never from a Cmd.
type loader struct {
	ctx      context.Context // cancelled on quit; df has no timeout of its own
	src      Source
	prot     usage.Protection
	dataRoot string
	scanning bool
	started  time.Time
}

func (l *loader) loadLists() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(l.ctx, listsTimeout)
		defer cancel()
		imgs, err := l.src.ImageList(ctx, client.ImageListOptions{All: false})
		if err != nil {
			return listsLoadedMsg{err: err}
		}
		ctrs, err := l.src.ContainerList(ctx, client.ContainerListOptions{All: true})
		if err != nil {
			return listsLoadedMsg{err: err}
		}
		vols, err := l.src.VolumeList(ctx, client.VolumeListOptions{})
		if err != nil {
			return listsLoadedMsg{err: err}
		}
		s := usage.FromLists(imgs.Items, ctrs.Items, vols.Items, time.Now())
		l.enrich(&s)
		return listsLoadedMsg{snap: s}
	}
}

// startDF returns nil when a df is already running.
func (l *loader) startDF() tea.Cmd {
	if l.scanning {
		return nil
	}
	l.scanning, l.started = true, time.Now()
	return func() tea.Msg {
		start := time.Now()
		du, err := l.src.DiskUsage(l.ctx, client.DiskUsageOptions{Containers: true, Images: true, Volumes: true, BuildCache: true, Verbose: true})
		if err != nil {
			return dfDoneMsg{err: err, took: time.Since(start)}
		}
		s := usage.FromDiskUsage(du, time.Now())
		l.enrich(&s)
		return dfDoneMsg{snap: s, took: time.Since(start)}
	}
}

// tick schedules the next refresh of the "scanning… 42s" counter.
func (l *loader) tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// enrich adds log sizes first so that LargeLog sees them, then protection,
// then problems.
func (l *loader) enrich(s *usage.Snapshot) {
	var sizes map[string]int64
	if l.dataRoot != "" {
		ids := make([]string, len(s.Containers))
		for i, c := range s.Containers {
			ids[i] = c.ID
		}
		sizes = hostdisk.LogSizes(l.dataRoot, ids)
	}
	for i := range s.Containers {
		if sz, ok := sizes[s.Containers[i].ID]; ok {
			s.Containers[i].LogSize = sz
		} else {
			s.Containers[i].LogSize = -1
		}
	}
	l.prot.Apply(s)
	usage.DetectProblems(s, usage.DefaultThresholds)
}

// state is what the screens render; Task 12's model embeds it.
type state struct {
	snap    usage.Snapshot
	lastErr error // last load failure, shown in the header until a load succeeds
	loader  *loader
}

func (s *state) apply(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case listsLoadedMsg:
		if m.err != nil {
			s.lastErr = m.err
		} else if s.snap.At.IsZero() || s.snap.Partial {
			s.snap, s.lastErr = m.snap, nil
		}
	case dfDoneMsg:
		s.loader.scanning = false
		if m.err != nil {
			s.lastErr = m.err
		} else {
			s.snap, s.lastErr = m.snap, nil
		}
	case tickMsg:
		if s.loader.scanning {
			return s.loader.tick()
		}
	}
	return nil
}
