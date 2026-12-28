package api

import "time"

func (c *Core) startSearchIndexMaintenance() {
	c.wakeSearchIndexMaintenance()
	c.searchIndexWG.Add(1)
	go func() {
		defer c.searchIndexWG.Done()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-c.searchIndexWake:
				c.repairSearchIndex()
			}
		}
	}()
}

func (c *Core) wakeSearchIndexMaintenance() {
	select {
	case c.searchIndexWake <- struct{}{}:
	default:
	}
}

// searchIndexRetryDelay is the wait after the given number of failed attempts in a row: 30 seconds,
// doubling up to 30 minutes, so a failure that lasts does not wake the device twice a minute.
func searchIndexRetryDelay(failures int) time.Duration {
	const first, longest = 30 * time.Second, 30 * time.Minute
	delay := first
	for i := 1; i < failures && delay < longest; i++ {
		delay *= 2
	}
	return min(delay, longest)
}

func (c *Core) repairSearchIndex() {
	failures := 0
	for c.ctx.Err() == nil {
		before, err := c.reads.SearchIndexStatus(c.ctx)
		rawReady, rawErr := c.reads.RawPhoneSearchReady(c.ctx)
		if err == nil && rawErr == nil && !before.Remaining && rawReady {
			return
		}
		delay := 100 * time.Millisecond
		advanced := false
		if err == nil && before.Remaining {
			before, err = c.Store.RepairSearchIndexBatch(c.ctx)
			advanced = err == nil
		}
		if rawErr == nil && !rawReady {
			rawReady, rawErr = c.Store.RepairRawPhoneSearchBatch(c.ctx)
			advanced = advanced || rawErr == nil
		}
		if err == nil && rawErr == nil && !before.Remaining && rawReady {
			c.publish(map[string]any{"type": "search.index.changed"})
			return
		}
		if err != nil || rawErr != nil {
			if c.ctx.Err() == nil {
				// While one of the two repairs still advances, the other's failure keeps the first wait.
				if advanced {
					failures = 0
				}
				failures++
				c.log.Warn().Msg("Search index maintenance will retry")
				delay = searchIndexRetryDelay(failures)
			}
		} else {
			failures = 0
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.searchIndexWake:
		case <-time.After(delay):
		}
	}
}
