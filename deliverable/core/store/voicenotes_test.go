package store

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPersonVoiceNotesListsOnlyTheirOwnStoredVoiceNotes(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	const account = "whatsapp:fixture"
	if err := s.UpsertAccount(ctx, &Account{ID: account, Network: "whatsapp", Kind: "chat"}); err != nil {
		t.Fatal(err)
	}
	person := func(id int64, name string) int64 {
		t.Helper()
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person (id, display_name) VALUES (?, ?)`, id, name); err != nil {
			t.Fatal(err)
		}
		ident, _, err := s.EnsureIdentity(ctx, "whatsapp", name, "@"+name+":most.local")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (?, ?, 'auto')`, id, ident); err != nil {
			t.Fatal(err)
		}
		return ident
	}
	alice := person(1, "alice")
	bob := person(2, "bob")
	dm, _, err := s.EnsureConversation(ctx, "!dm:most.local", account, "dm")
	if err != nil {
		t.Fatal(err)
	}
	group, _, err := s.EnsureConversation(ctx, "!group:most.local", account, "group")
	if err != nil {
		t.Fatal(err)
	}
	voice := `{"msgtype":"m.audio","body":"Voice message","org.matrix.msc3245.voice":{},"info":{"duration":7000}}`
	audioFile := `{"msgtype":"m.audio","body":"song.mp3"}`
	text := `{"msgtype":"m.text","body":"hi"}`
	for _, it := range []struct {
		native  string
		conv    int64
		sender  int64
		fromMe  bool
		payload string
		blob    string
		ts      int64
	}{
		{"$alice-dm", dm, alice, false, voice, "blob1", 100},
		{"$alice-group", group, alice, false, voice, "blob2", 200},
		{"$alice-no-audio", dm, alice, false, voice, "", 300},
		{"$alice-file", dm, alice, false, audioFile, "blob3", 400},
		{"$alice-text", dm, alice, false, text, "", 500},
		{"$bob-group", group, bob, false, voice, "blob4", 600},
		{"$mine", dm, alice, true, voice, "blob5", 700},
	} {
		sender := it.sender
		item := &Item{NativeID: it.native, Kind: "message", AccountID: account, ConversationID: it.conv,
			SenderIdentityID: &sender, FromMe: it.fromMe, TS: it.ts, Payload: json.RawMessage(it.payload), BlobRef: it.blob}
		if _, err := s.InsertItem(ctx, item, false); err != nil {
			t.Fatal(err)
		}
	}
	notes, err := s.PersonVoiceNotes(ctx, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range notes {
		got = append(got, n.Item.NativeID+"/"+n.Network+"/"+n.ChatKind)
	}
	want := []string{"$alice-group/whatsapp/group", "$alice-dm/whatsapp/dm"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("voice notes = %v, want %v", got, want)
	}
	if notes, err = s.PersonVoiceNotes(ctx, 2, 0); err != nil || len(notes) != 1 || notes[0].Item.NativeID != "$bob-group" {
		t.Fatalf("bob's voice notes = %v, err = %v", notes, err)
	}
	// No voice notes is an empty JSON array, never null (the app decodes an array).
	if notes, err = s.PersonVoiceNotes(ctx, 99, 0); err != nil || len(notes) != 0 {
		t.Fatalf("unknown person = %v, err = %v", notes, err)
	}
	if b, _ := json.Marshal(notes); string(b) != "[]" {
		t.Fatalf("no voice notes marshal as %s, want []", b)
	}
}

func TestPersonVoiceNotesSpanNetworksAndMergedIdentities(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person (id, display_name) VALUES (1, 'Alice')`); err != nil {
		t.Fatal(err)
	}
	voice := json.RawMessage(`{"msgtype":"m.audio","body":"Voice message","org.matrix.msc3245.voice":{}}`)
	for i, network := range []string{"whatsapp", "telegram"} {
		account := network + ":fixture"
		if err := s.UpsertAccount(ctx, &Account{ID: account, Network: network, Kind: "chat"}); err != nil {
			t.Fatal(err)
		}
		// One person merged from an identity on each network.
		ident, _, err := s.EnsureIdentity(ctx, network, "alice", "@"+network+"_alice:most.local")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO most_person_identity (person_id, identity_id, source) VALUES (1, ?, 'manual')`, ident); err != nil {
			t.Fatal(err)
		}
		conv, _, err := s.EnsureConversation(ctx, "!"+network+":most.local", account, "dm")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.InsertItem(ctx, &Item{NativeID: "$" + network, Kind: "message", AccountID: account, ConversationID: conv,
			SenderIdentityID: &ident, TS: int64(100 + i), Payload: voice, BlobRef: network + "-blob"}, false); err != nil {
			t.Fatal(err)
		}
	}
	notes, err := s.PersonVoiceNotes(ctx, 1, 0)
	if err != nil || len(notes) != 2 || notes[0].Network != "telegram" || notes[1].Network != "whatsapp" {
		t.Fatalf("voice notes = %+v, err = %v", notes, err)
	}
}
