package graph

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"most/core/store"
)

// group makes a group chat whose members are the persons' first identities.
func (f *fixture) group(title string, members ...string) {
	f.t.Helper()
	f.conv++
	_ = f.st.UpsertAccount(f.ctx, &store.Account{ID: "whatsapp:1", Kind: "chat", Network: "whatsapp"})
	cid, _, err := f.st.EnsureConversation(f.ctx, fmt.Sprintf("grp%d", f.conv), "whatsapp:1", "group")
	if err != nil {
		f.t.Fatal(err)
	}
	_ = f.st.SetConversationTitle(f.ctx, cid, title)
	for _, a := range members {
		network, native, _ := strings.Cut(a, "/")
		id, _, _ := f.st.EnsureIdentity(f.ctx, network, native, "")
		if err = f.st.AddConversationIdentity(f.ctx, cid, id); err != nil {
			f.t.Fatal(err)
		}
	}
}

// email makes an email item addressed to identities.
func (f *fixture) email(subject string, to ...string) {
	f.t.Helper()
	f.conv++
	_ = f.st.UpsertAccount(f.ctx, &store.Account{ID: "gmail:1", Kind: "email", Network: "gmail"})
	cid, _, _ := f.st.EnsureConversation(f.ctx, fmt.Sprintf("thr%d", f.conv), "gmail:1", "email_thread")
	it := &store.Item{AccountID: "gmail:1", ConversationID: cid, Kind: "email", NativeID: fmt.Sprintf("mail%d", f.conv),
		TS: f.now.Add(-24 * time.Hour).UnixMilli(), Summary: subject, FromMe: true}
	if _, err := f.st.InsertItem(f.ctx, it, false); err != nil {
		f.t.Fatal(err)
	}
	for _, a := range to {
		network, native, _ := strings.Cut(a, "/")
		id, _, _ := f.st.EnsureIdentity(f.ctx, network, native, "")
		_ = f.st.AddItemIdentity(f.ctx, it.ID, id, "to")
	}
}

// TestConnectionsAndCircles: shared groups, an introduction email and a shared employer link
// people; two dense groups form two named circles; the person in both is a bridge; Who do I know
// at finds the employer and the group.
func TestConnectionsAndCircles(t *testing.T) {
	f := newFixture(t)
	ids := map[string]int64{}
	for _, n := range []string{"Ana", "Ben", "Cid", "Dan", "Eva", "Fay", "Gus"} {
		ids[n] = f.person(n, "engaged", "whatsapp/"+n, "email/"+strings.ToLower(n)+"@x.com", "androidcontacts/device/"+n)
	}
	f.person("Stranger", "directory", "whatsapp/S")
	f.group("Climbing", "whatsapp/Ana", "whatsapp/Ben", "whatsapp/Cid", "whatsapp/Dan", "whatsapp/S")
	f.group("Climbing trip", "whatsapp/Ana", "whatsapp/Ben", "whatsapp/Cid")
	f.group("Work", "whatsapp/Dan", "whatsapp/Eva", "whatsapp/Fay", "whatsapp/Gus")
	f.group("Work lunch", "whatsapp/Eva", "whatsapp/Fay", "whatsapp/Gus")
	f.email("Intro: Ana meet Gus", "email/ana@x.com", "email/gus@x.com")
	f.on()
	f.ingest(ContactCard{NativeID: "device/Eva", Company: "Stripe, Inc."}, ContactCard{NativeID: "device/Fay", Company: "Stripe"})
	cs, err := f.g.Connections(f.ctx, ids["Ana"], 0)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Connection{}
	for _, c := range cs {
		byName[c.Person.Name] = c
	}
	if c := byName["Ben"]; c.Line != "2 groups: Climbing, Climbing trip" {
		t.Fatalf("Ana–Ben %+v", c)
	}
	if c := byName["Gus"]; c.Line != "introduced by email · 1 email together" || len(c.Why) == 0 {
		t.Fatalf("Ana–Gus %+v", c)
	}
	if _, ok := byName["Stranger"]; ok {
		t.Fatal("directory person linked")
	}
	if c := mustConn(t, f, ids["Eva"], "Fay"); !strings.Contains(c.Line, "both at Stripe") {
		t.Fatalf("Eva–Fay %+v", c)
	}
	res, err := f.g.Circles(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Circles) != 2 {
		t.Fatalf("circles %+v", res.Circles)
	}
	names := []string{res.Circles[0].Name, res.Circles[1].Name}
	if !(contains(strings.Join(names, ","), "Climbing") && contains(strings.Join(names, ","), "Work")) {
		t.Fatalf("circle names %v", names)
	}
	bridged := false
	for _, b := range res.Bridges {
		bridged = bridged || b.Person.ID == ids["Dan"]
	}
	if !bridged {
		t.Fatalf("bridges %+v", res.Bridges)
	}
	who, _ := f.g.WhoAt(f.ctx, "stripe")
	if len(who) != 2 {
		t.Fatalf("who at stripe %+v", who)
	}
	who, _ = f.g.WhoAt(f.ctx, "climbing")
	if len(who) < 3 {
		t.Fatalf("who climbing %+v", who)
	}
}

func mustConn(t *testing.T, f *fixture, id int64, name string) Connection {
	cs, _ := f.g.Connections(f.ctx, id, 0)
	for _, c := range cs {
		if c.Person.Name == name {
			return c
		}
	}
	t.Fatalf("no connection to %s: %+v", name, cs)
	return Connection{}
}
