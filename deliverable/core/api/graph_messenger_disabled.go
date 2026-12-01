//go:build no_messenger

package api

import (
	"context"
	"errors"
)

func (c *Core) pollGraphMessenger(bool) {}

func (c *Core) loadMessengerStory(context.Context, int64, string, map[string]bool) error {
	return errors.New("Messenger Stories is unavailable in this build")
}
