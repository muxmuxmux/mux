package gphotos

import (
	"context"
	"testing"
)

func TestMatchLocalCandidateStrength(t *testing.T) {
	strong := LocalImage{ID: "i1", URI: "content://media/images/1", Name: "Sample(1).jpg", Size: 100, Taken: 12000}
	anotherStrong := LocalImage{ID: "i2", URI: "content://media/images/2", Name: "sample.jpg", Size: 100, Taken: 9000}
	timeOnly := LocalImage{ID: "i3", URI: "content://media/images/3", Name: "sample.jpg", Size: 200, Taken: 10000}
	sizeOnly := LocalImage{ID: "i4", URI: "content://media/images/4", Name: "sample.jpg", Size: 100, Taken: 13000}

	for _, tc := range []struct {
		name      string
		images    []LocalImage
		competing bool
		want      LocalImage
	}{
		{name: "time and size outrank time alone", images: []LocalImage{timeOnly, strong}, want: strong},
		{name: "time and size outrank size alone", images: []LocalImage{strong, sizeOnly}, want: strong},
		{name: "two strong candidates", images: []LocalImage{strong, timeOnly, anotherStrong}},
		{name: "size alone versus time alone", images: []LocalImage{sizeOnly, timeOnly}},
		{name: "another Takeout row claims the strong candidate", images: []LocalImage{timeOnly, strong}, competing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newStore(t)
			_, err := st.DB.Exec(`INSERT INTO most_gphotos_photo (photo_key, title, taken_ts, size, updated_ts)
				VALUES ('sample', 'sample.jpg', 10000, 100, 1)`)
			if err != nil {
				t.Fatal(err)
			}
			if tc.competing {
				_, err = st.DB.Exec(`INSERT INTO most_gphotos_photo (photo_key, title, taken_ts, size, updated_ts)
					VALUES ('other', 'sample.jpg', 30000, 100, 1)`)
				if err != nil {
					t.Fatal(err)
				}
			}
			wantCount := 0
			if tc.want.ID != "" {
				wantCount = 1
			}
			n, err := MatchLocal(context.Background(), st, tc.images)
			if err != nil || n != wantCount {
				t.Fatalf("matched %d, want %d, error %v", n, wantCount, err)
			}
			var id, uri string
			if err := st.DB.QueryRow(`SELECT local_id, local_uri FROM most_gphotos_photo WHERE photo_key = 'sample'`).Scan(&id, &uri); err != nil {
				t.Fatal(err)
			}
			if id != tc.want.ID || uri != tc.want.URI {
				t.Errorf("saved match (%q, %q), want (%q, %q)", id, uri, tc.want.ID, tc.want.URI)
			}
		})
	}
}
