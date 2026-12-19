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

func (c *Core) repairSearchIndex() {
	for c.ctx.Err() == nil {
		before, err := c.reads.SearchIndexStatus(c.ctx)
		rawReady, rawErr := c.reads.RawPhoneSearchReady(c.ctx)
		if err == nil && rawErr == nil && !before.Remaining && rawReady {
			return
		}
		delay := 100 * time.Millisecond
		if err == nil && before.Remaining {
			before, err = c.Store.RepairSearchIndexBatch(c.ctx)
		}
		if rawErr == nil && !rawReady {
			rawReady, rawErr = c.Store.RepairRawPhoneSearchBatch(c.ctx)
		}
		if err == nil && rawErr == nil && !before.Remaining && rawReady {
			c.publish(map[string]any{"type": "search.index.changed"})
			return
		}
		if (err != nil || rawErr != nil) && c.ctx.Err() == nil {
			c.log.Warn().Msg("Search index maintenance will retry")
			delay = 30 * time.Second
		}
		select {
		case <-c.ctx.Done():
			return
		case <-c.searchIndexWake:
		case <-time.After(delay):
		}
	}
}
