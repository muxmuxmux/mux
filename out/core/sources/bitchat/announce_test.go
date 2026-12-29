package bitchat

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestALinkThatComesUpRightAfterAnAnnouncementStillHearsOne(t *testing.T) {
	me, _ := NewIdentity(nil)
	announced := map[string]chan struct{}{"bob": make(chan struct{}, 8), "carol": make(chan struct{}, 8)}
	n := NewNode(Options{Identity: me, Nickname: "alice", Events: newRecorder(), Log: zerolog.Nop(),
		Send: func(link string, frame []byte) {
			if p, err := Decode(frame); err == nil && p.Type == TypeAnnounce {
				announced[link] <- struct{}{}
			}
		}})
	n.Start()
	defer n.Stop()
	n.LinkUp("bob", 512)
	<-announced["bob"]
	// Carol's link comes up within the second in which no other announcement may go out.
	n.LinkUp("carol", 512)
	select {
	case <-announced["carol"]:
	case <-time.After(8 * time.Second):
		t.Fatal("the new link was not told who this is")
	}
}
