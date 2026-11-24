//go:build !no_reddit

package networks

import (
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
