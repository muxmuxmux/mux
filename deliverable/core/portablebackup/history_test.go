package portablebackup

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"most/core/store"
)

func TestHistoryProjectionCopiesOnlyReferencedLocalMedia(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "most.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.New(db).Upgrade(t.Context()); err != nil {
		t.Fatal(err)
	}
	blob := []byte("synthetic attachment")
	sum := sha256.Sum256(blob)
	hash := hex.EncodeToString(sum[:])
	blobs := t.TempDir()
	if err := os.Mkdir(filepath.Join(blobs, hash[:2]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobs, hash[:2], hash), blob, 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(blobs)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, err = db.Exec(`
		INSERT INTO most_account (id,kind,network,created_ts,updated_ts)
			VALUES ('fixture','chat','localsend',1,1);
		INSERT INTO most_conversation (id,account_id,native_id,title)
			VALUES (1,'fixture','fixture-thread','Synthetic thread');
		INSERT INTO most_item (id,account_id,conversation_id,kind,native_id,ts,summary,blob_ref,send_status)
			VALUES (1,'fixture',1,'message','fixture-1',1,'Attachment',?,'delivered'),
				(2,'fixture',1,'message','fixture-2',2,'Attachment again',?,''),
				(3,'fixture',1,'message','fixture-3',3,'Shared document','content://example/old-device',''),
				(4,'fixture',1,'message','fixture-4',4,'Queued outgoing',?,'pending'),
				(5,'fixture',1,'email','fixture-5',5,'Mail summary',?,''),
				(6,'fixture',1,'message','fixture-6',6,'','','');
		INSERT INTO most_deleted_content (item_id,body,blob_ref,mime) VALUES (6,'Explicitly retained text',?,'image/png');
	`, hash, localBlobPrefix+hash, hash, hash, hash)
	if err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	out, err := projectHistory(t.Context(), db, root, stage)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.items) != 5 || len(out.attachments) != 1 || out.unavailable != 1 {
		t.Fatalf("projection counts: %d items, %d attachments, %d unavailable", len(out.items), len(out.attachments), out.unavailable)
	}
	if out.items[0].network != "localsend" || out.items[0].attachment != hash || out.items[1].attachment != hash ||
		out.items[2].attachment != "" || out.items[3].kind != "email" || out.items[3].attachment != "" ||
		!out.items[4].retained || out.items[4].attachment != hash {
		t.Fatal("projection retained incorrect ownership, URI or media references")
	}
	data, err := os.ReadFile(filepath.Join(stage, out.attachments[0].Name))
	if err != nil || string(data) != string(blob) {
		t.Fatalf("staged attachment unavailable: %v", err)
	}
}
