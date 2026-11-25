package gphotos

import (
	"context"

	"most/core/store"
)

// Pictures for Google Photos people (google-photos.md "Every Google Photos name is a person"): a
// person with no picture at all gets one cut from a phone photo in which they are the only person
// tagged. The app finds the face on the device and hands back the crop.

// FaceJob is one person to give a picture: their Google Photos identity and the photo to crop.
type FaceJob struct {
	PersonID int64  `json:"person_id"`
	NativeID string `json:"native_id"`
	URI      string `json:"uri"`
}

// FacesNeeded lists people with a Google Photos name and no picture, each with their newest photo
// on the phone in which they are the only person tagged, leaving out the identities in skip (tried
// already in this run of the app). A photo with several people tagged is never offered: detection
// alone cannot tell whose face is whose.
func FacesNeeded(ctx context.Context, st *store.Store, limit int, skip map[string]bool) ([]FaceJob, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := st.DB.QueryContext(ctx, `SELECT pr.id, i.native_id, (SELECT p.local_uri FROM most_gphotos_photo p
			JOIN most_gphotos_tag t ON t.photo_id = p.id
			WHERE t.name_key = i.native_id AND p.local_uri <> '' AND p.local_uri NOT LIKE '%/video/%'
			AND (SELECT COUNT(*) FROM most_gphotos_tag t2 WHERE t2.photo_id = p.id) = 1
			ORDER BY p.taken_ts DESC LIMIT 1)
		FROM most_identity i JOIN most_person_identity pi ON pi.identity_id = i.id JOIN most_person pr ON pr.id = pi.person_id
		WHERE i.network = ? AND i.avatar = '' AND pr.avatar = '' AND pr.is_self = 0`, Network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FaceJob{}
	for rows.Next() {
		var j FaceJob
		var uri *string
		if err = rows.Scan(&j.PersonID, &j.NativeID, &uri); err != nil {
			return nil, err
		}
		if uri == nil || *uri == "" || skip[j.NativeID] {
			continue
		}
		j.URI = *uri
		out = append(out, j)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

// SetFace stores a face crop (an avatar URI already in the blob store) as the Google Photos
// identity's picture. It never replaces a picture the identity has.
func SetFace(ctx context.Context, st *store.Store, nativeID, avatar string) (bool, error) {
	var id int64
	var cur string
	if err := st.DB.QueryRowContext(ctx, `SELECT id, avatar FROM most_identity WHERE network = ? AND native_id = ?`, Network, nativeID).
		Scan(&id, &cur); err != nil {
		return false, err
	}
	if cur != "" {
		return false, nil
	}
	return true, st.SetIdentityAvatar(ctx, id, avatar)
}
