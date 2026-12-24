import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;
import org.json.JSONException;
import org.json.JSONObject;

/** Read-only proof for protected replay of exact first-party direct text rows. */
public final class MuxReplayQueue {
    static final String FIELDS = "it.native_id,it.account_id,c.native_id,it.ts,it.payload,it.blob_ref,it.send_status";
    static final String RELATION = """
        FROM most_item it JOIN most_account a ON a.id=it.account_id
        JOIN most_conversation c ON c.id=it.conversation_id AND c.account_id=it.account_id
        WHERE a.network='muxchat' AND c.kind='dm' AND it.from_me=1
          AND it.kind='message' AND it.relation_type=''
          AND NOT EXISTS (SELECT 1 FROM most_request_chat r WHERE r.conversation_id=c.id)
          AND NOT EXISTS (SELECT 1 FROM most_chat_send attempt WHERE attempt.item_id=it.id)
        """;
    static final String SNAPSHOT = String.format(Locale.ROOT, """
        WITH pending AS (SELECT %s %s AND it.send_status='pending' LIMIT 65),
             totals AS (SELECT (%s) AS total)
        SELECT total,pending.* FROM totals LEFT JOIN pending ON 1
        """, FIELDS, RELATION, MuxReleaseState.UNSETTLED_SENDS);

    private static String fingerprint(Cursor rows, int offset) throws Exception {
        String[] wire = new String[6];
        for (int i = 0; i < wire.length; i++) wire[i] = rows.getString(offset + i);
        if (!wire[5].isEmpty()) throw new IllegalStateException("Unpinned direct message attachment");
        Object body;
        try {
            body = new JSONObject(wire[4]).get("body");
        } catch (JSONException invalidPayload) {
            throw new IllegalStateException("Invalid direct message payload");
        }
        if (!wire[1].matches("muxchat:[0-9a-f]{64}") ||
            !wire[0].matches(wire[1] + "/out/[0-9a-f]{32}") ||
            !wire[2].equals(wire[1] + "/dm") || rows.getLong(offset + 3) < 1 ||
            !(body instanceof String text) || text.codePoints().allMatch(c ->
                Character.isWhitespace(c) || Character.isSpaceChar(c) || c == 0x85) ||
            !StandardCharsets.UTF_8.newEncoder().canEncode(text) ||
            text.getBytes(StandardCharsets.UTF_8).length > 32768) {
            throw new IllegalStateException("Unsupported direct message in replay proof");
        }
        MessageDigest hash = MessageDigest.getInstance("SHA-256");
        for (String field : wire) {
            byte[] bytes = field.getBytes(StandardCharsets.UTF_8);
            hash.update(Integer.toString(bytes.length).getBytes(StandardCharsets.US_ASCII));
            hash.update((byte) ':');
            hash.update(bytes);
        }
        StringBuilder out = new StringBuilder();
        for (byte b : hash.digest()) {
            out.append("0123456789abcdef".charAt((b >>> 4) & 15));
            out.append("0123456789abcdef".charAt(b & 15));
        }
        return out.toString();
    }

    public static void main(String[] args) throws Exception {
        int flags = SQLiteDatabase.OPEN_READONLY | SQLiteDatabase.NO_LOCALIZED_COLLATORS;
        try (SQLiteDatabase db = SQLiteDatabase.openDatabase("files/most/most.db", null, flags)) {
            if (args.length == 0) {
                try (Cursor rows = db.rawQuery(SNAPSHOT, null)) {
                    if (!rows.moveToFirst()) throw new IllegalStateException("Missing queue counts");
                    System.out.println(rows.getLong(0));
                    do {
                        if (!rows.isNull(1)) System.out.println(fingerprint(rows, 1) + " pending");
                    } while (rows.moveToNext());
                }
                return;
            }
            Set<String> expected = new HashSet<>();
            if (args.length > 64) throw new IllegalArgumentException("Too many replay fingerprints");
            for (String value : args) {
                if (!value.matches("[0-9a-f]{64}") || !expected.add(value)) {
                    throw new IllegalArgumentException("Invalid replay fingerprints");
                }
            }
            try (Cursor rows = db.rawQuery("SELECT " + FIELDS + RELATION +
                    " AND it.send_status IN ('pending','delivered','read') AND it.blob_ref='' ORDER BY it.id DESC LIMIT 12000", null)) {
                while (!expected.isEmpty() && rows.moveToNext()) {
                    String item;
                    try { item = fingerprint(rows, 0); }
                    catch (IllegalStateException ignored) { continue; }
                    if (expected.remove(item)) System.out.println(item + " " + rows.getString(6));
                }
            }
            if (!expected.isEmpty()) throw new IllegalStateException("Expected direct message missing after update");
        }
    }
}
