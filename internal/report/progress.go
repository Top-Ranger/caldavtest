package report

import (
	"fmt"
	"io"
	"sync"
	"time"

	"caldavtest/internal/harness"
)

const barWidth = 30

type Bar struct {
	w        io.Writer
	mu       sync.Mutex
	totalFn  func() int
	counts   map[harness.Status]int
	start    time.Time
	animated bool
	finished bool
}

func NewBar(w io.Writer, animated bool, totalFn func() int) *Bar {
	return &Bar{
		w:        w,
		counts:   map[harness.Status]int{},
		start:    time.Now(),
		animated: animated,
		totalFn:  totalFn,
	}
}

func (b *Bar) Add(r harness.Result) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.counts[r.Status]++
	b.drawLocked()
}

func (b *Bar) Finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	b.finished = true
	b.drawLocked()
	fmt.Fprintln(b.w)
}

func (b *Bar) drawLocked() {
	done := 0
	for _, c := range b.counts {
		done += c
	}
	total := 0
	if b.totalFn != nil {
		total = b.totalFn()
	}
	pct := 0
	if total > 0 {
		pct = done * 100 / total
	}
	filled := 0
	if total > 0 {
		filled = done * barWidth / total
	}
	if filled > barWidth {
		filled = barWidth
	}
	bar := ""
	for i := 0; i < barWidth; i++ {
		if i < filled {
			bar += "#"
		} else {
			bar += "-"
		}
	}
	line := fmt.Sprintf("\r[%s] %d/%d %3d%%  pass=%d fail=%d skip=%d error=%d  elapsed=%s",
		bar, done, total, pct,
		b.counts[harness.StatusPass], b.counts[harness.StatusFail],
		b.counts[harness.StatusSkip], b.counts[harness.StatusError],
		time.Since(b.start).Round(time.Second))
	if b.animated {
		fmt.Fprint(b.w, line)
	} else {
		fmt.Fprintln(b.w, line)
	}
}
