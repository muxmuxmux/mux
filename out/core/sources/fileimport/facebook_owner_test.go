package fileimport

import (
	"archive/zip"
	"bytes"
	"errors"
	"testing"
)

func TestFacebookOwnerProfileScopedZIP(t *testing.T) {
	makeZIP := func(data string, paths ...string) *bytes.Reader {
		t.Helper()
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		for _, path := range paths {
			f, err := w.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return bytes.NewReader(buf.Bytes())
	}
	const synthetic = `{"profile_v2":{"profile_uri":"https://www.facebook.com/synthetic.profile",
	"name":{"first_name":"Synthetic","last_name":"Owner"},"birthday":{"year":2000,"month":2,"day":29},
	"emails":{"emails":["owner@example.com"],"previous_emails":["other@example.com"]},
	"gender":{"gender_option":"Example gender","pronoun":"omitted"},
	"previous_names":[{"name":"Earlier Example","timestamp":123}],"registration_timestamp":1704067200}}`
	got, err := ReadFacebookOwnerProfile(makeZIP(synthetic, "outer/"+facebookOwnerFile, "other/messages.json"))
	if err != nil || got == nil || got.NumericID != "" || got.Profile.Name != "Synthetic Owner" ||
		got.Profile.Email != "owner@example.com" || got.Profile.Birthday == nil || got.Profile.Birthday.Day != 29 ||
		len(got.Profile.PreviousNames) != 1 || got.Profile.Gender != "Example gender" {
		t.Fatalf("profile decode: %+v %v", got, err)
	}
	for _, bad := range []struct {
		data  string
		paths []string
	}{
		{`{"profile_v2":{}}`, []string{facebookOwnerFile}},
		{`{"profile_v2":{"profile_uri":"https://www.facebook.com/example","profile_uri":"https://www.facebook.com/other"}}`, []string{facebookOwnerFile}},
		{synthetic, []string{facebookOwnerFile, "duplicate/" + facebookOwnerFile}},
		{synthetic, []string{"../" + facebookOwnerFile}},
		{`{"profile_v2":{"profile_uri":"https://www.facebook.com.example.org/example"}}`, []string{facebookOwnerFile}},
	} {
		if _, err := ReadFacebookOwnerProfile(makeZIP(bad.data, bad.paths...)); !errors.Is(err, ErrFacebookOwnerFile) {
			t.Fatalf("unexpected profile verdict: %v", err)
		}
	}
	if got, err := ReadFacebookOwnerProfile(makeZIP(synthetic, "unrelated/profile_information.json")); err != nil || got != nil {
		t.Fatalf("unrelated section was opened: %v", err)
	}
}
