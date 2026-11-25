package gphotos

import (
	"context"
	"database/sql"
	"encoding/json"

	"most/core/store"
)

// Pictures for Google Photos people (google-photos.md "Every Google Photos name is a person"): a
// person with no picture at all gets one cut from a phone photo of them. The app finds the face on
// the device and hands back the crop, or says which photos had no usable face, so the next run
// tries others instead of the same ones again.

// soloCandidates and multiCandidates bound the photos offered per person and run.
const (
	soloCandidates  = 4
	multiCandidates = 4
	// multiMaxTagged is the most people a photo may be tagged with to be offered at all.
	multiMaxTagged = 4
)

// FaceCandidate is one phone photo of the person: Tagged is how many people are tagged in it. A
// photo with one person tagged uses its largest face; one with several only when on-device
// detection finds exactly one face in it (the others cropped out, say), never by guessing which of
// several faces is whose.
type FaceCandidate struct {
	PhotoID int64  `json:"photo_id"`
	URI     string `json:"uri"`
	Tagged  int    `json:"tagged"`
}

// FaceJob is one person to give a picture: their Google Photos identity and the photos to try, in
// order. URI is the first candidate.
type FaceJob struct {
	PersonID   int64           `json:"person_id"`
	NativeID   string          `json:"native_id"`
	URI        string          `json:"uri"`
	Candidates []FaceCandidate `json:"candidates"`
}

// FaceStats counts the people with only a Google Photos name and no picture (counts only, for the
// log): with a phone photo where they are the only person tagged, with only group photos on the
// phone, and with no photo on the phone at all; and those whose photos were all tried already.
type FaceStats struct {
	NoPicture int `json:"no_picture"`
	Solo      int `json:"solo"`
	MultiOnly int `json:"multi_only"`
	NoLocal   int `json:"no_local"`
	Exhausted int `json:"exhausted"`
}

type faceExtra struct {
	Tried []int64 `json:"face_tried"`
}

// FacesNeeded lists up to limit people with a Google Photos name and no picture, each with the
// phone photos still to try: the newest with them tagged alone first, then the newest group photos
// (at most multiMaxTagged people) that no other person's picture was cut from. Photos the app
// already tried are left out, so people with no usable face never hold back the others.
func FacesNeeded(ctx context.Context, st *store.Store, limit int) ([]FaceJob, FaceStats, error) {
	var stats FaceStats
	if limit <= 0 {
		limit = 20
	}
	claimed, err := claimedFacePhotos(ctx, st)
	if err != nil {
		return nil, stats, err
	}
	rows, err := st.DB.QueryContext(ctx, `SELECT pr.id, i.native_id,
			COALESCE(CASE WHEN json_valid(i.extra) THEN i.extra END, '{}'),
			NOT EXISTS (SELECT 1 FROM most_person_identity o JOIN most_identity oi ON oi.id = o.identity_id
				WHERE o.person_id = pr.id AND oi.network <> ?)
		FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id JOIN most_person pr ON pr.id = pi.person_id
		WHERE i.network = ? AND i.avatar = '' AND pr.avatar = '' AND pr.is_self = 0
		ORDER BY pr.id, i.id`, Network, Network)
	if err != nil {
		return nil, stats, err
	}
	type need struct {
		personID int64
		native   string
		tried    map[int64]bool
		only     bool
	}
	var needs []need
	for rows.Next() {
		var n need
		var extra string
		if err = rows.Scan(&n.personID, &n.native, &extra, &n.only); err != nil {
			rows.Close()
			return nil, stats, err
		}
		var fx faceExtra
		_ = json.Unmarshal([]byte(extra), &fx)
		n.tried = map[int64]bool{}
		for _, id := range fx.Tried {
			n.tried[id] = true
		}
		needs = append(needs, n)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, stats, err
	}
	out := []FaceJob{}
	for _, n := range needs {
		photos, err := localPhotosOf(ctx, st.DB, n.native)
		if err != nil {
			return nil, stats, err
		}
		solo, multi := 0, 0
		for _, p := range photos {
			if p.Tagged == 1 {
				solo++
			} else {
				multi++
			}
		}
		if n.only {
			stats.NoPicture++
			switch {
			case solo > 0:
				stats.Solo++
			case multi > 0:
				stats.MultiOnly++
			default:
				stats.NoLocal++
			}
		}
		job := FaceJob{PersonID: n.personID, NativeID: n.native}
		soloN, multiN := 0, 0
		for _, p := range photos {
			if n.tried[p.PhotoID] {
				continue
			}
			if p.Tagged == 1 && soloN < soloCandidates {
				job.Candidates = append(job.Candidates, p)
				soloN++
			} else if p.Tagged > 1 && p.Tagged <= multiMaxTagged && !claimed[p.PhotoID] && multiN < multiCandidates {
				job.Candidates = append(job.Candidates, p)
				multiN++
			}
		}
		if len(job.Candidates) == 0 {
			if n.only && len(photos) > 0 {
				stats.Exhausted++
			}
			continue
		}
		if len(out) < limit {
			job.URI = job.Candidates[0].URI
			out = append(out, job)
		}
	}
	return out, stats, nil
}

// localPhotosOf lists the person's photos matched on the phone (no videos): the ones with them
// tagged alone first, then by fewest people tagged, newest first.
func localPhotosOf(ctx context.Context, db *sql.DB, native string) ([]FaceCandidate, error) {
	rows, err := db.QueryContext(ctx, `SELECT p.id, p.local_uri,
			(SELECT COUNT(*) FROM most_gphotos_tag t2 WHERE t2.photo_id = p.id) AS n
		FROM most_gphotos_photo p JOIN most_gphotos_tag t ON t.photo_id = p.id
		WHERE t.name_key = ? AND p.local_uri <> '' AND p.local_uri NOT LIKE '%/video/%'
		ORDER BY n = 1 DESC, n, p.taken_ts DESC, p.id`, native)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FaceCandidate
	for rows.Next() {
		var c FaceCandidate
		if err = rows.Scan(&c.PhotoID, &c.URI, &c.Tagged); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// claimedFacePhotos are the photos some Google Photos identity's picture was cut from: a group
// photo gives at most one person a picture.
func claimedFacePhotos(ctx context.Context, st *store.Store) (map[int64]bool, error) {
	rows, err := st.DB.QueryContext(ctx, `SELECT json_extract(extra, '$.face_photo') FROM most_identity
		WHERE network = ? AND json_valid(extra) AND json_extract(extra, '$.face_photo') IS NOT NULL`, Network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// FacesTried records photos the app looked at for a person and found no usable face in, so they
// are not offered again. Bookkeeping in the identity's extras; it changes nothing shown.
func FacesTried(ctx context.Context, st *store.Store, nativeID string, photoIDs []int64) error {
	if len(photoIDs) == 0 {
		return nil
	}
	var extra string
	if err := st.DB.QueryRowContext(ctx, `SELECT COALESCE(CASE WHEN json_valid(extra) THEN extra END, '{}') FROM most_identity
		WHERE network = ? AND native_id = ?`, Network, nativeID).Scan(&extra); err != nil {
		return err
	}
	var fx faceExtra
	_ = json.Unmarshal([]byte(extra), &fx)
	seen := map[int64]bool{}
	for _, id := range fx.Tried {
		seen[id] = true
	}
	for _, id := range photoIDs {
		if !seen[id] {
			seen[id] = true
			fx.Tried = append(fx.Tried, id)
		}
	}
	b, err := json.Marshal(fx.Tried)
	if err != nil {
		return err
	}
	_, err = st.DB.ExecContext(ctx, `UPDATE most_identity SET extra = json_set(CASE WHEN json_valid(extra) THEN extra ELSE '{}' END, '$.face_tried', json(?))
		WHERE network = ? AND native_id = ?`, string(b), Network, nativeID)
	return err
}

// SetFace stores a face crop (an avatar URI already in the blob store) as the Google Photos
// identity's picture, cut from photoID (0 when unknown). It never replaces a picture the identity has.
func SetFace(ctx context.Context, st *store.Store, nativeID, avatar string, photoID int64) (bool, error) {
	var id int64
	var cur string
	if err := st.DB.QueryRowContext(ctx, `SELECT id, avatar FROM most_identity WHERE network = ? AND native_id = ?`, Network, nativeID).
		Scan(&id, &cur); err != nil {
		return false, err
	}
	if cur != "" {
		return false, nil
	}
	if photoID != 0 {
		if _, err := st.DB.ExecContext(ctx, `UPDATE most_identity SET extra = json_set(CASE WHEN json_valid(extra) THEN extra ELSE '{}' END, '$.face_photo', ?)
			WHERE id = ?`, photoID, id); err != nil {
			return false, err
		}
	}
	return true, st.SetIdentityAvatar(ctx, id, avatar)
}
