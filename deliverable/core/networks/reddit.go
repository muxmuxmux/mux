//go:build !no_reddit

package networks

import (
	"context"
	"errors"

	"go.mau.fi/mautrix-meta/pkg/messagix/useragent"
	"maunium.net/go/mautrix/bridgev2"

	"most/core/networks/reddit"
)

// RedditUserAgent is the desktop Chrome user agent of Reddit's login web view and of the
// connector's requests, so Reddit sees one browser (chat-networks.md "Reddit"). Reddit's phone site
// pushes its app instead of the chat page.
const RedditUserAgent = useragent.UserAgent

func init() {
	register(&Network{
		ID:              "reddit",
		DisplayName:     "Reddit",
		New:             newReddit,
		LoginFlows:      []string{reddit.LoginFlowIDBrowser},
		Recommended:     reddit.LoginFlowIDBrowser,
		RecommendReason: "The only method; sign in on Reddit's own page",
		AccountName:     redditAccountName,
		// Chat requests, listed only (requests.md, safety.md).
		Requests: redditRequests,
	})
}

// redditAccountName shows the Reddit username as u/name.
func redditAccountName(remoteName string) string {
	if remoteName == "" || remoteName[0] == 'u' && len(remoteName) > 1 && remoteName[1] == '/' {
		return remoteName
	}
	return "u/" + remoteName
}

func newReddit(s *Settings) (bridgev2.NetworkConnector, error) {
	return reddit.New(RedditUserAgent), nil
}

// redditRequests lists the pending chat requests the chat sync kept; it makes no request.
func redditRequests(ctx context.Context, login *bridgev2.UserLogin) ([]PolledRequest, error) {
	if login == nil {
		return nil, errors.New("Reddit is not connected")
	}
	rc, ok := login.Client.(*reddit.RedditClient)
	if !ok {
		return nil, errors.New("Reddit is not connected")
	}
	var out []PolledRequest
	for roomID, r := range rc.ChatRequests() {
		handle := r.Inviter.Localpart()
		name := r.InviterName
		if name == "" {
			name = handle
		}
		context := "Chat request"
		if r.RoomName != "" {
			context = "Chat request: " + r.RoomName
		}
		out = append(out, PolledRequest{Kind: "chat", NativeID: string(roomID), Name: name, Handle: handle,
			Context: context, URL: "https://chat.reddit.com/", TS: r.TS})
	}
	return out, nil
}
