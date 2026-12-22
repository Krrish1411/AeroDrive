package api

import (
	"io"
	"time"
)

type countingReader struct {
	r         io.Reader
	n         int64
	startAt   time.Time
	lastEmit  time.Time
	lastBytes int64
	onTick    func(bytesDone int64, speedBps int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		now := time.Now()
		if c.startAt.IsZero() {
			c.startAt = now
			c.lastEmit = now
		}
		if c.onTick != nil && now.Sub(c.lastEmit) >= 250*time.Millisecond {
			dt := now.Sub(c.lastEmit).Seconds()
			var bps int64
			if dt > 0 {
				bps = int64(float64(c.n-c.lastBytes) / dt)
			}
			if bps <= 0 {
				if totalDt := now.Sub(c.startAt).Seconds(); totalDt > 0 {
					bps = int64(float64(c.n) / totalDt)
				}
			}
			c.lastEmit = now
			c.lastBytes = c.n
			c.onTick(c.n, bps)
		}
	}
	return n, err
}
