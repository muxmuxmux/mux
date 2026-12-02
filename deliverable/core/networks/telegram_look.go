//go:build !no_telegram

package networks

import (
	"context"
	"fmt"
	"strings"

	telegram "go.mau.fi/mautrix-telegram/pkg/connector"
	"maunium.net/go/mautrix/bridgev2"
)

// telegramLookObserver turns a group's or channel's theme and wallpaper into a chat customization
// (chat-networks.md "Chat customizations"), or is nil when the core takes none.
func telegramLookObserver(s *Settings) telegram.ChatLookObserver {
	if s == nil || s.ChatCustomization == nil {
		return nil
	}
	publish := s.ChatCustomization
	return func(_ context.Context, login *bridgev2.UserLogin, portal *bridgev2.Portal, look telegram.ChatLook) {
		publish(telegramLookEvent(login, portal, look))
	}
}

func telegramHex(c int) string { return fmt.Sprintf("#%06X", c&0xFFFFFF) }

// telegramLookEvent: a chat without theme or wallpaper clears the stored one.
func telegramLookEvent(login *bridgev2.UserLogin, portal *bridgev2.Portal, look telegram.ChatLook) ChatCustomizationEvent {
	evt := ChatCustomizationEvent{Network: "telegram", Login: login, Portal: portal, Thread: &ChatThread{}}
	if len(look.Background) == 0 && len(look.Bubble) == 0 {
		return evt
	}
	theme := ChatTheme{Label: look.ThemeEmoticon}
	for _, c := range look.Background {
		theme.Colors = append(theme.Colors, telegramHex(c))
	}
	var bubble string
	if n := len(look.Bubble); n > 0 {
		bubble = telegramHex(look.Bubble[n-1])
	}
	// The theme's identity is what it draws, so a changed wallpaper replaces the stored one.
	theme.ID = "tg:" + look.ThemeEmoticon + ":" + strings.Join(theme.Colors, ",") + ":" + bubble
	evt.Thread.ThemeID, evt.Thread.BubbleColor = theme.ID, bubble
	evt.Theme = &theme
	return evt
}
