package people

import (
	"fmt"
	"testing"
)

// BenchmarkRekeyFromGhostsSettled is the startup pass over ghosts whose keys are already right.
func BenchmarkRekeyFromGhostsSettled(b *testing.B) {
	f := newFixtureTB(b)
	if _, err := f.s.DB.Exec(`CREATE TABLE ghost (bridge_id TEXT NOT NULL, id TEXT NOT NULL, identifiers jsonb NOT NULL, contact_info_set BOOLEAN NOT NULL, PRIMARY KEY (bridge_id, id))`); err != nil {
		b.Fatal(err)
	}
	for i := range 3000 {
		native := fmt.Sprintf("1613555%04d", i)
		f.ident("whatsapp", native, "", "phone:+"+native)
		if _, err := f.s.DB.Exec(`INSERT INTO ghost VALUES ('whatsapp', ?, '[]', 1)`, native); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for b.Loop() {
		if n, err := f.e.RekeyFromGhosts(f.ctx); err != nil || n != 0 {
			b.Fatalf("RekeyFromGhosts = %d, %v", n, err)
		}
	}
}

// BenchmarkKeysFromLIDMapSettled is the pass before a regrouping when every pairing in the LID map
// is already a key, and some LID identities have no pairing yet.
func BenchmarkKeysFromLIDMapSettled(b *testing.B) {
	f := newFixtureTB(b)
	if _, err := f.s.DB.Exec(`CREATE TABLE whatsmeow_lid_map (lid TEXT PRIMARY KEY, pn TEXT UNIQUE NOT NULL)`); err != nil {
		b.Fatal(err)
	}
	for i := range 5000 {
		if _, err := f.s.DB.Exec(`INSERT INTO whatsmeow_lid_map VALUES (?, ?)`, fmt.Sprintf("1000000%04d", i), fmt.Sprintf("1613555%04d", i)); err != nil {
			b.Fatal(err)
		}
	}
	for i := range 500 {
		f.ident("whatsapp", fmt.Sprintf("lid-1000000%04d", i), "", fmt.Sprintf("phone:+1613555%04d", i))
		f.ident("whatsapp", fmt.Sprintf("lid-2000000%04d", i), "")
	}
	b.ResetTimer()
	for b.Loop() {
		if n, err := f.e.KeysFromLIDMap(f.ctx); err != nil || n != 0 {
			b.Fatalf("KeysFromLIDMap = %d, %v", n, err)
		}
	}
}
