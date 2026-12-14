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
		if err == nil && !before.Remaining {
			return
		}
		delay := 100 * time.Millisecond
		if err == nil {
			after, batchErr := c.Store.RepairSearchIndexBatch(c.ctx)
			err = batchErr
			if err == nil && !after.Remaining {
				c.publish(map[string]any{"type": "search.index.changed"})
				return
			}
		}
		if err != nil && c.ctx.Err() == nil {
			c.log.Warn().Msg("Message search index maintenance will retry")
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
